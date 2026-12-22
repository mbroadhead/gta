package main

import (
	"embed"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

//go:embed features/*.toml
var builtin embed.FS

// Action is what a key does. Exactly one of the first seven fields is set. Run is a shell command that gets the row's
// values as environment variables; the others are text in which we expand $name ourselves, so no shell parses them.
type Action struct {
	Open, Cd, Insert, Copy, Line, Run, Go string

	Confirm string // ask this before Run
	Stay    bool   // return to the list, refreshed, after Run
}

func (a Action) texts() []string {
	return []string{a.Open, a.Cd, a.Insert, a.Copy, a.Line, a.Run, a.Go}
}

type Alt struct{ Name, List string }

type Feature struct {
	Name                                            string `toml:"-"` // the file name
	About, Prefix, List, Kind, Match, Show, Preview string
	Live                                            bool
	Needs, Include                                  []string
	Also                                            []Alt
	Keys                                            map[string]Action

	source string
	match  *regexp.Regexp
}

type Features map[string]*Feature

// kinds supply the keys a feature does not define itself.
var kinds = map[string]map[string]Action{
	"file":    {"enter": {Open: "$file"}, "ctrl-o": {Insert: "$at"}, "ctrl-y": {Copy: "$at"}, "alt-d": {Cd: "$dir"}},
	"dir":     {"enter": {Cd: "$file"}, "ctrl-o": {Insert: "$at"}, "ctrl-y": {Copy: "$at"}, "alt-d": {Cd: "$file"}, "tab": {Go: "files"}, "ctrl-b": {Go: "branches"}},
	"text":    {"enter": {Insert: "$item"}, "ctrl-o": {Insert: "$item"}, "ctrl-y": {Copy: "$item"}},
	"command": {"enter": {Line: "$item"}, "ctrl-o": {Insert: "$item"}, "ctrl-y": {Copy: "$item"}},
}

var reserved = map[string]string{
	"ctrl-f": "files only", "ctrl-d": "folders only", "ctrl-s": "next list", "ctrl-c": "quit", "esc": "quit",
	"ctrl-m": "the same key as enter", "ctrl-i": "the same key as tab",
}
var keyName = regexp.MustCompile(`^(enter|tab|shift-tab|del|insert|f([1-9]|1[0-2])|ctrl-[a-z]|alt-[a-z0-9]|alt-enter)$`)
var rowValues = []string{"item", "root", "file", "dir", "line", "at"}

func userDir() string {
	if d := os.Getenv("GTA_FEATURES"); d != "" {
		return d
	}
	c := os.Getenv("XDG_CONFIG_HOME")
	if c == "" {
		c = os.Getenv("HOME") + "/.config"
	}
	return c + "/gta/features"
}

// loadFeatures reads the built-ins, then the user's files. A user's file replaces the built-in of the same name; a
// broken one is reported and skipped, so the built-in stays and the picker still opens.
func loadFeatures() (Features, []error) {
	fsys, _ := fs.Sub(builtin, "features")
	all, errs := Features{}, []error{}
	for _, dir := range []fs.FS{fsys, os.DirFS(userDir())} {
		names, _ := fs.Glob(dir, "*.toml")
		for _, n := range names {
			b, err := fs.ReadFile(dir, n)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			f, es := parseFeature(strings.TrimSuffix(n, ".toml"), string(b))
			if errs = append(errs, es...); len(es) == 0 {
				all[f.Name] = f
			}
		}
	}
	return all, append(errs, all.checkLinks()...)
}

func parseFeature(name, source string) (*Feature, []error) {
	f := &Feature{Name: name, source: source}
	var errs []error
	bad := func(format string, a ...any) { errs = append(errs, fmt.Errorf(name+".toml: "+format, a...)) }
	md, err := toml.Decode(source, f)
	if err != nil {
		bad("%v", err)
		return f, errs
	}
	for _, k := range md.Undecoded() {
		bad("unknown key %q (a typo, or it needs a newer gta)", k)
	}
	if (f.List == "") == (len(f.Include) == 0) {
		bad("needs either list or include")
	}
	if f.Kind == "" {
		f.Kind = "text"
	}
	if f.Kind != "path" && kinds[f.Kind] == nil {
		bad("unknown kind %q", f.Kind)
	}
	known := slices.Clone(rowValues)
	if f.Match != "" {
		if f.match, err = regexp.Compile(f.Match); err != nil {
			bad("match: %v", err)
			return f, errs
		}
		for _, g := range f.match.SubexpNames() {
			// upper case could replace PATH or HOME in the commands' environment
			if g != strings.ToLower(g) {
				bad("match: group %q must be lower case", g)
			}
			known = append(known, g)
		}
	}
	expandable := func(where, text string) {
		os.Expand(text, func(v string) string {
			if !slices.Contains(known, v) {
				bad("%s uses $%s, which nothing sets", where, v)
			}
			return ""
		})
	}
	expandable("show", f.Show)
	for _, k := range slices.Sorted(maps.Keys(f.Keys)) {
		a := f.Keys[k]
		if why := reserved[k]; why != "" {
			bad("key %s is reserved (%s)", k, why)
		} else if !keyName.MatchString(k) {
			bad("unknown key name %q", k)
		}
		n := 0
		for _, t := range a.texts() {
			if t != "" {
				n++
			}
		}
		if n != 1 {
			bad("keys.%s needs exactly one action, has %d", k, n)
		}
		if a.Run == "" && (a.Stay || a.Confirm != "") {
			bad("keys.%s: stay and confirm only work with run", k)
		}
		a.Run = "" // shell, not our expansion
		expandable("keys."+k, strings.Join(append(a.texts(), a.Confirm), " "))
	}
	return f, errs
}

// checkLinks reports what only shows once all files are read.
func (all Features) checkLinks() (errs []error) {
	prefixes := map[string]string{}
	for _, n := range slices.Sorted(maps.Keys(all)) {
		f := all[n]
		if f.Prefix != "" {
			if o := prefixes[f.Prefix]; o != "" {
				errs = append(errs, fmt.Errorf("prefix %q is used by both %s and %s", f.Prefix, o, n))
			}
			prefixes[f.Prefix] = n
		}
		for _, i := range f.Include {
			if all[i] == nil {
				errs = append(errs, fmt.Errorf("%s.toml: includes unknown feature %q", n, i))
			} else if len(all[i].Include) > 0 {
				errs = append(errs, fmt.Errorf("%s.toml: includes %q, which itself includes others", n, i))
			}
		}
		for _, k := range slices.Sorted(maps.Keys(f.Keys)) {
			if g := f.Keys[k].Go; g != "" && !strings.Contains(g, "$") && all[g] == nil {
				errs = append(errs, fmt.Errorf("%s.toml: keys.%s goes to unknown feature %q", n, k, g))
			}
		}
	}
	return errs
}

func (f *Feature) missing() string {
	for _, n := range f.Needs {
		if !have(n) {
			return n
		}
	}
	return ""
}

// Debian and Ubuntu install fd and bat under other names.
var debianNames = map[string]string{"fd": "fdfind", "bat": "batcat"}

func have(program string) bool {
	_, err := exec.LookPath(program)
	if alt := debianNames[program]; err != nil && alt != "" {
		_, err = exec.LookPath(alt)
	}
	return err == nil
}

// shell runs a feature's command. Values reach it only as environment variables, never as part of the command text.
func shell(command, dir string, values map[string]string) *exec.Cmd {
	for name, alt := range debianNames {
		if _, err := exec.LookPath(name); err != nil && have(name) {
			command = name + `() { ` + alt + ` "$@"; }` + "\n" + command
		}
	}
	c := exec.Command("/bin/sh", "-c", command)
	c.Dir = dir
	c.Env = os.Environ()
	for k, v := range values {
		c.Env = append(c.Env, k+"="+v)
	}
	return c
}

// values are what a row offers to commands and actions. Every name is always set, if only to "", so that nothing falls
// through to a variable of the same name in the user's environment.
func (f *Feature) values(root, item string) (v map[string]string, kind string) {
	v = map[string]string{}
	for _, n := range rowValues {
		v[n] = ""
	}
	if f.match != nil {
		m := f.match.FindStringSubmatch(item)
		for i, n := range f.match.SubexpNames() {
			if n != "" {
				v[n] = ""
				if m != nil {
					v[n] = m[i]
				}
			}
		}
	}
	v["item"], v["root"] = item, root
	kind = f.Kind
	if kind == "path" {
		kind = "file"
		if strings.HasSuffix(item, "/") {
			kind = "dir"
		}
	}
	if kind != "file" && kind != "dir" {
		return v, kind
	}
	at := v["file"]
	if at == "" {
		at = item
	}
	path := at
	if !filepath.IsAbs(path) {
		base := root
		if base == "" {
			base, _ = os.Getwd()
		}
		path = filepath.Join(base, path)
	}
	if root != "" {
		at = path
	}
	if v["line"] != "" {
		at += ":" + v["line"]
	}
	v["file"], v["dir"], v["at"] = filepath.Clean(path), filepath.Dir(filepath.Clean(path)), at
	return v, kind
}

func expand(text string, v map[string]string) string {
	return os.Expand(text, func(n string) string { return v[n] })
}
