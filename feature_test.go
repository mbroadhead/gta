package main

import (
	"os"
	"strings"
	"testing"
)

func TestBuiltinsAreValid(t *testing.T) {
	t.Setenv("GTA_FEATURES", t.TempDir())
	all, errs := loadFeatures()
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	for kind, keys := range kinds {
		for k, a := range keys {
			if a.Go != "" && all[a.Go] == nil {
				t.Errorf("kind %s, %s goes to %q, which does not exist", kind, k, a.Go)
			}
		}
	}
}

func TestMistakesAreReported(t *testing.T) {
	for source, want := range map[string]string{
		`lst = "x"`:                                                                   `unknown key "lst"`,
		`about = "x"`:                                                                 "needs either list or include",
		"list = \"x\"\ninclude = [\"files\"]":                                         "needs either list or include",
		"list = \"x\"\nkind = \"fil\"":                                                `unknown kind "fil"`,
		"list = \"x\"\nmatch = \"(\"":                                                 "match: error parsing regexp",
		"list = \"x\"\nmatch = \"(?<PATH>.)\"":                                        "must be lower case",
		"list = \"x\"\nshow = \"$nmae\"":                                              "show uses $nmae, which nothing sets",
		"list = \"x\"\n[keys]\nctrl-m = { insert = \"x\" }":                           "the same key as enter",
		"list = \"x\"\n[keys]\nshift-enter = { insert = \"x\" }":                      "unknown key name",
		"list = \"x\"\n[keys]\nenter = { insert = \"x\", run = \"y\" }":               "exactly one action, has 2",
		"list = \"x\"\n[keys]\nenter = { insert = \"x\", stay = true }":               "only work with run",
		"list = \"x\"\n[keys]\nctrl-x = { run = \"x\", confirm = \"Delete $nmae?\" }": "uses $nmae",
	} {
		if _, errs := parseFeature("x", source); len(errs) == 0 || !strings.Contains(errs[0].Error(), want) {
			t.Errorf("%s\n got %v\nwant %s", source, errs, want)
		}
	}
}

func TestBrokenFileKeepsTheBuiltin(t *testing.T) {
	d := t.TempDir()
	t.Setenv("GTA_FEATURES", d)
	os.WriteFile(d+"/grep.toml", []byte(`list = `), 0o600)
	os.WriteFile(d+"/mine.toml", []byte("list = \"x\"\nprefix = \"#\""), 0o600)
	all, errs := loadFeatures()
	if all["grep"] == nil || !all["grep"].Live {
		t.Error("a broken grep.toml removed the built-in")
	}
	if len(errs) != 2 || !strings.Contains(errs[1].Error(), `prefix "#" is used by both grep and mine`) {
		t.Error(errs)
	}
}

func TestEffect(t *testing.T) {
	v := map[string]string{"item": "a b", "file": "/x/a b", "at": "a b:3", "number": "7"}
	for _, c := range []struct {
		name, insert, quote string
		a                   Action
		kind, effect, text  string
	}{
		{"open", "", "1", Action{Open: "$file"}, "file", "open", "/x/a b"},
		{"open into a prompt", "1", "", Action{Open: "$file"}, "file", "insert", "a b:3"},
		{"a value on a command line", "", "1", Action{Insert: "$at"}, "file", "insert", "'a b:3'"},
		{"a value elsewhere", "", "", Action{Insert: "$at"}, "file", "insert", "a b:3"},
		{"prose", "", "1", Action{Insert: "PR #$number"}, "text", "insert", "PR #7"},
		{"a command", "", "1", Action{Insert: "$item"}, "command", "insert", "a b"},
		{"a whole line", "", "1", Action{Line: "$item"}, "command", "line", "a b"},
		{"a word of a line", "", "1", Action{Line: "ssh $item"}, "text", "line", "ssh 'a b'"},
	} {
		t.Setenv("GTA_INSERT", c.insert)
		t.Setenv("GTA_QUOTE", c.quote)
		if effect, text := c.a.effect(v, c.kind); effect != c.effect || text != c.text {
			t.Errorf("%s: %s %q, want %s %q", c.name, effect, text, c.effect, c.text)
		}
	}
}

func TestHistoryFile(t *testing.T) {
	d := t.TempDir()
	t.Setenv("HISTFILE", d+"/h")
	os.WriteFile(d+"/h", []byte(": 1:0;git status\nls\ngit status\necho caf\xc3\x83\x89\n"), 0o600)
	if err := writeHistory(d + "/out"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(d + "/out"); string(b) != "echo café\ngit status\nls\n" {
		t.Errorf("%q", b)
	}
}
