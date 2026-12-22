package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

// A row on fzf's side is "shown \t feature \t root \t item"; fzf displays and searches only the first column.
// Carrying feature and root in the row means a key always acts on what the row was listed as.
func joinRow(show, feature, root, item string) string {
	return strings.ReplaceAll(show, "\t", " ") + "\t" + feature + "\t" + root + "\t" + item
}

func splitRow(row string) (feature, root, item string) {
	p := strings.SplitN(row, "\t", 4)
	if len(p) < 4 {
		return "", "", ""
	}
	return p[1], p[2], p[3]
}

var colour = regexp.MustCompile("\x1b\\[[0-9;:]*m")

// Control characters could press keys in the terminal that a pick is typed into.
func hasControl(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r < 32 && r != '\t' || r >= 127 && r < 160 })
}

type headWriter struct{ bytes.Buffer } // keeps the start of stderr and discards the rest

func (h *headWriter) Write(p []byte) (int, error) {
	if room := 4096 - h.Len(); room > 0 {
		h.Buffer.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

type running struct {
	f      *Feature
	cmd    *exec.Cmd
	out    io.ReadCloser
	stderr headWriter
}

// list prints the rows of the open list. Problems go to a file that the load event shows in the header, so that an
// error is never a row that can be picked.
func list(all Features) {
	s := loadState()
	t := s.top()
	f := all[t.Feature]
	os.Remove(stateDir + "/notes")
	query := os.Getenv("FZF_QUERY")
	if f == nil || f.Live && query == "" {
		return
	}
	parts := []*Feature{f}
	if len(f.Include) > 0 {
		parts = nil
		for _, n := range f.Include {
			if g := all[n]; g != nil {
				parts = append(parts, g)
			}
		}
	}
	merged := len(f.Include) > 0

	var notes []string
	env := map[string]string{"query": query, "root": t.Root, "only": s.Only, "top": repoTop(t.Root)}
	var started []*running
	for _, g := range parts {
		if m := g.missing(); m != "" {
			if !merged {
				notes = append(notes, g.Name+" needs "+m+", which is not installed")
			}
			continue
		}
		command := g.List
		if s.Alt > 0 && !merged {
			command = g.Also[s.Alt-1].List
		}
		r := &running{f: g, cmd: shell(command, t.Root, env)}
		r.cmd.Stderr = &r.stderr
		r.out, _ = r.cmd.StdoutPipe()
		if err := r.cmd.Start(); err != nil {
			notes = append(notes, g.Name+": "+err.Error())
			continue
		}
		started = append(started, r)
	}

	w := bufio.NewWriterSize(os.Stdout, 1<<16)
	seen := map[string]bool{}
	cwd, _ := os.Getwd()
	hidden := 0
	// shortcut: parts start together but print in order, so one that hangs holds back those after it; add a timeout
	// if that happens in practice
	for _, r := range started {
		rows := 0
		in := bufio.NewReaderSize(r.out, 1<<16)
		for {
			item, readErr := in.ReadString('\n')
			item = strings.TrimSuffix(item, "\n")
			if strings.IndexByte(item, 0x1b) >= 0 {
				item = colour.ReplaceAllString(item, "")
			}
			if hasControl(item) {
				hidden++
			} else if item != "" {
				if row, ok := r.f.row(item, t.Root, cwd, s.Only, merged, seen); ok {
					rows++
					w.WriteString(row)
					w.WriteByte('\n')
				}
			}
			if readErr != nil {
				break
			}
			if in.Buffered() == 0 && w.Flush() != nil {
				return // fzf closed the list
			}
		}
		if err := r.cmd.Wait(); err != nil && r.stderr.Len() > 0 {
			first, _, _ := strings.Cut(strings.TrimSpace(r.stderr.String()), "\n")
			if rows > 0 {
				first = "incomplete: " + first
			}
			notes = append(notes, r.f.Name+": "+first)
		}
	}
	if hidden > 0 {
		notes = append(notes, fmt.Sprintf("%d hidden: control characters in the name", hidden))
	}
	if len(notes) > 0 {
		writeAtomic("notes", []byte(strings.Join(notes, "\n")))
	}
	w.Flush()
}

// row formats one line of a list, or reports false if it is filtered out or, in a merged list, a repeat.
func (f *Feature) row(item, root, cwd, only string, merged bool, seen map[string]bool) (string, bool) {
	show := item
	if merged || only != "" || f.Show != "" {
		v, kind := f.values(root, item)
		if only != "" && (kind == "file" || kind == "dir") && kind != only {
			return "", false
		}
		if merged {
			key := v["file"]
			if key == "" {
				key = f.Name + "\t" + item
			}
			if seen[key] {
				return "", false
			}
			seen[key] = true
			// a recent file under this folder looks the same as in the file list
			if rel, ok := strings.CutPrefix(item, cwd+"/"); ok && kind == "file" && f.match == nil {
				item, show = rel, rel
			}
		}
		if f.Show != "" {
			show = expand(f.Show, v)
		}
	}
	return joinRow(show, f.Name, root, item), true
}

// repoTop is the relative path to the top of the current repo, for lists that search all of it.
func repoTop(root string) string {
	c := exec.Command("git", "rev-parse", "--show-cdup")
	c.Dir = root
	b, _ := c.Output()
	if top := strings.TrimSpace(string(b)); top != "" {
		return top
	}
	return "."
}
