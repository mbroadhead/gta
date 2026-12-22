package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

// Result is what the picker hands over when it closes. []byte: JSON strings would corrupt names that are not UTF-8.
type Result struct {
	Effect, Text, Line, Command, Confirm, Root []byte
	Values                                     map[string][]byte
}

// What a key does in the query line when the current row has no use for it. Without this, one feature binding ctrl-u
// would break it in every other list.
var editing = map[string]string{
	"ctrl-a": "beginning-of-line", "ctrl-b": "backward-char", "ctrl-e": "end-of-line", "ctrl-h": "backward-delete-char",
	"ctrl-j": "down", "ctrl-k": "up", "ctrl-n": "down", "ctrl-p": "up", "ctrl-u": "unix-line-discard",
	"ctrl-w": "unix-word-rubout", "ctrl-y": "yank", "del": "delete-char", "alt-b": "backward-word", "alt-d": "kill-word",
}

const reload = `reload:"$GTA_SELF" _list`

// show makes fzf display the open list; it prints fzf actions, as do all the callbacks below.
func show(all Features, s State) {
	s.save()
	search := "enable-search"
	if all[s.top().Feature].Live {
		search = "disable-search"
	}
	fmt.Printf("change-prompt(%s)+change-query()+%s+%s", s.prompt(all), search, reload)
}

func onChange(all Features) {
	s, query := loadState(), os.Getenv("FZF_QUERY")
	t := s.top()
	if f := all[t.Feature]; f != nil && f.Live {
		fmt.Print(reload)
		return
	}
	// a prefix counts only as the first thing typed in a file list, so it never gets in the way of a query
	if query == "" || t.Feature != "start" && t.Feature != "files" {
		return
	}
	for _, f := range all {
		if f.Prefix == query {
			show(all, s.push(Frame{f.Name, t.Root}))
			return
		}
	}
}

func onBack(all Features) {
	s := loadState()
	if len(s.Stack) > 1 {
		s.Stack = s.Stack[:len(s.Stack)-1]
	}
	show(all, State{Stack: s.Stack})
}

func onLoad(all Features) {
	h := header(all)
	for _, n := range []string{"failed", "notes"} {
		if b, err := os.ReadFile(stateDir + "/" + n); err == nil {
			os.Remove(stateDir + "/" + n)
			h = "! " + strings.ReplaceAll(string(b), "\n", "\n! ") + "\n" + h
		}
	}
	fmt.Printf("change-header:%s", h)
}

func onKey(all Features, key, row string) {
	s := loadState()
	switch key {
	case "ctrl-s":
		if f := all[s.top().Feature]; len(f.Also) > 0 {
			s.Alt = (s.Alt + 1) % (len(f.Also) + 1)
			s.save()
			fmt.Printf("change-prompt(%s)+%s", s.prompt(all), reload)
		}
		return
	case "ctrl-f", "ctrl-d":
		only := map[string]string{"ctrl-f": "file", "ctrl-d": "dir"}[key]
		if s.Only == only {
			only = ""
		}
		s.Only = only
		s.save()
		fmt.Printf("change-prompt(%s)+%s", s.prompt(all), reload)
		return
	}
	name, root, item := splitRow(row)
	f := all[name]
	if f == nil {
		fmt.Print(editing[key])
		return
	}
	v, kind := f.values(root, item)
	a, ok := f.Keys[key]
	if !ok {
		a, ok = kinds[kind][key]
	}
	switch {
	case !ok:
		fmt.Print(editing[key])
	case a.Go != "":
		to := all[expand(a.Go, v)]
		if kind == "dir" {
			root = v["file"]
		}
		if to != nil && !strings.Contains(root, "\t") { // a tab would split the row's columns
			show(all, s.push(Frame{to.Name, root}))
		}
	case a.Stay:
		writeAtomic("row", []byte(row)) // not on the command line, where fzf would parse it
		fmt.Printf(`execute("$GTA_SELF" _run %s)+%s`, key, reload)
	default:
		r := Result{Line: []byte(v["line"]), Root: []byte(root), Values: map[string][]byte{}}
		r.Command, r.Confirm = []byte(a.Run), []byte(expand(a.Confirm, v))
		for n, x := range v {
			r.Values[n] = []byte(x)
		}
		effect, text := a.effect(v, kind)
		r.Effect, r.Text = []byte(effect), []byte(text)
		b, _ := json.Marshal(r)
		writeAtomic("result", b)
		fmt.Print("accept")
	}
}

var oneValue = regexp.MustCompile(`^\$\w+$`)
var plainWord = regexp.MustCompile(`^[\pL\pN@%+=:,./_-]+$`)

func quote(s string) string {
	if plainWord.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func quoted(v map[string]string) map[string]string {
	q := map[string]string{}
	for n, x := range v {
		q[n] = quote(x)
	}
	return q
}

// effect turns an action into what the front end does. GTA_INSERT: the pick goes into a prompt, which cannot open a
// file or change folder, so the path is inserted. GTA_QUOTE: it goes onto a shell command line.
func (a Action) effect(v map[string]string, kind string) (effect, text string) {
	insertOnly, onShell := os.Getenv("GTA_INSERT") != "", os.Getenv("GTA_QUOTE") != ""
	switch {
	case a.Run != "":
		return "run", ""
	case a.Copy != "":
		return "copy", expand(a.Copy, v)
	case (a.Open != "" || a.Cd != "") && insertOnly:
		return "insert", v["at"]
	case a.Open != "":
		return "open", expand(a.Open, v)
	case a.Cd != "":
		return "cd", expand(a.Cd, v)
	case a.Line != "":
		if effect = "line"; insertOnly {
			effect = "insert"
		}
		// "$item" is a whole command; in "ssh $item" the value is one word of it
		if oneValue.MatchString(a.Line) {
			return effect, expand(a.Line, v)
		}
		return effect, expand(a.Line, quoted(v))
	}
	// a value on its own is a word for the command line; "PR #$number" is prose, and a command is already shell
	if onShell && kind != "command" && oneValue.MatchString(a.Insert) {
		v = quoted(v)
	}
	return "insert", expand(a.Insert, v)
}

// onRun is a run action with stay: fzf waits for it, then reloads the list.
func onRun(all Features, key string) {
	b, _ := os.ReadFile(stateDir + "/row")
	name, root, item := splitRow(string(b))
	f := all[name]
	if f == nil {
		return
	}
	v, _ := f.values(root, item)
	a := f.Keys[key]
	if err := runOnTerminal(a.Run, expand(a.Confirm, v), root, v); err != nil {
		writeAtomic("failed", []byte(fmt.Sprintf("%s: %s failed: %v", name, key, err)))
	}
}

// runOnTerminal gives the command the real terminal, since our own stdin and stdout may be a widget's pipes.
func runOnTerminal(command, confirm, root string, v map[string]string) error {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer tty.Close()
	if confirm != "" {
		fmt.Fprintf(tty, "%s [y/N] ", confirm)
		answer, _ := bufio.NewReader(tty).ReadString('\n')
		if !strings.EqualFold(strings.TrimSpace(answer), "y") {
			return nil
		}
	}
	c := shell(command, root, v)
	c.Stdin, c.Stdout, c.Stderr = tty, tty, tty
	return c.Run()
}

var kindPreview = map[string]string{
	"dir":     `ls -la -- "$file"`,
	"text":    `printf '%s\n' "$item"`,
	"command": `printf '%s\n' "$item"`,
	"file": `
if [ -n "$line" ]; then bat --color=always -H "$line" -r "$((line > 15 ? line - 15 : 1)):" -- "$file"
elif command -v bat >/dev/null; then bat --color=always -- "$file"
else cat -- "$file"
fi`,
}

func preview(all Features, row string) {
	name, root, item := splitRow(row)
	f := all[name]
	if f == nil {
		return
	}
	v, kind := f.values(root, item)
	command := f.Preview
	if command == "" {
		command = kindPreview[kind]
	}
	c := shell(command, root, v)
	c.Stdout, c.Stderr = os.Stdout, os.Stdout
	c.Run()
}

func copyText(text string) error {
	c := exec.Command("/bin/sh", "-c", os.Getenv("GTA_COPY"))
	if os.Getenv("GTA_COPY") == "" {
		c = nil
		for _, tool := range [][]string{{"pbcopy"}, {"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "-b"}} {
			if tool[0] == "wl-copy" && os.Getenv("WAYLAND_DISPLAY") == "" {
				continue
			}
			if _, err := exec.LookPath(tool[0]); err == nil {
				c = exec.Command(tool[0], tool[1:]...)
				break
			}
		}
		if c == nil {
			return errors.New("no clipboard tool found (install wl-copy, xclip or xsel, or set GTA_COPY)")
		}
	}
	c.Stdin = strings.NewReader(text)
	return c.Run()
}
