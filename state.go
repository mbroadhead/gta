package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// fzf calls this program back for every event, so what is on screen lives in a file in a private temp folder.
type State struct {
	Stack []Frame // the lists opened so far; Backspace on an empty query closes the last one
	Only  string  // "file" or "dir": show only those rows
	Alt   int     // which of the feature's lists: 0 is list, then also
}

// Frame is an open list: a feature, and the folder it works in ("" for the current one).
type Frame struct{ Feature, Root string }

var stateDir = os.Getenv("GTA_STATE")

func newState() State { return State{Stack: []Frame{{Feature: "start"}}} }

func loadState() State {
	var s State
	b, _ := os.ReadFile(stateDir + "/state")
	if json.Unmarshal(b, &s) != nil || len(s.Stack) == 0 {
		return newState()
	}
	return s
}

func (s State) save() {
	b, _ := json.Marshal(s)
	writeAtomic("state", b) // other callbacks may read it at any moment
}

func writeAtomic(name string, b []byte) {
	tmp, err := os.CreateTemp(stateDir, name)
	must(err)
	_, err = tmp.Write(b)
	must(err)
	must(tmp.Close())
	must(os.Rename(tmp.Name(), stateDir+"/"+name))
}

func (s State) top() Frame { return s.Stack[len(s.Stack)-1] }

func (s State) push(f Frame) State { return State{Stack: append(s.Stack, f)} }

// fzf parses the prompt as part of its action language, so a folder named "x)+execute(...)" would run a command:
// keep only characters that mean nothing there.
var notLabel = regexp.MustCompile(`[^\pL\pN._-]`)

func (s State) prompt(all Features) string {
	t, f := s.top(), all[s.top().Feature]
	var p []string
	if t.Root != "" {
		p = append(p, notLabel.ReplaceAllString(filepath.Base(t.Root), "_"))
	}
	if f.Prefix != "" {
		p = append(p, strings.Map(promptPrefix, f.Prefix))
	} else if t.Feature != "start" && t.Feature != "files" {
		p = append(p, notLabel.ReplaceAllString(t.Feature, "_"))
	}
	if s.Alt > 0 {
		p = append(p, notLabel.ReplaceAllString(f.Also[s.Alt-1].Name, "_"))
	}
	if s.Only != "" {
		p = append(p, s.Only+"s")
	}
	return strings.Join(p, " ") + "> "
}

func promptPrefix(r rune) rune {
	if r == ')' || r == '(' || r == '+' || r < ' ' {
		return '_'
	}
	return r
}
