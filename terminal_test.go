package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// These tests run the real program with the real fzf, each in its own tmux server, home and folder.

var gta string

func TestMain(m *testing.M) {
	d, _ := os.MkdirTemp("", "gta-test")
	gta = d + "/gta"
	if b, err := exec.Command("go", "build", "-o", gta, ".").CombinedOutput(); err != nil {
		fmt.Println(string(b))
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(d)
	os.Exit(code)
}

type term struct {
	*testing.T
	dir, here, server string
	env               []string
}

// newTerm makes a home with: the repo "here" (current folder), the repo "my src/api", and stubs for ghq, zoxide and nvim.
func newTerm(t *testing.T) *term {
	t.Parallel()
	for _, p := range []string{"tmux", "fzf", "rg", "git"} {
		if !have(p) {
			t.Skip(p + " not installed")
		}
	}
	d, _ := filepath.EvalSymlinks(t.TempDir())
	x := &term{T: t, dir: d, here: d + "/here", server: "gta-" + filepath.Base(filepath.Dir(d)) + filepath.Base(d)}
	x.write("here/README.md", "hello\n")
	x.write("here/app/cart.txt", "one\ntwo needle\n")
	x.write("my src/api/hooks.txt", "a\nb\nretry here\n")
	x.write("bin/ghq", "#!/bin/sh\nls -d '"+d+"/my src'/*\n")
	x.write("bin/zoxide", "#!/bin/sh\necho '"+d+"/my src/api'\n")
	x.write("bin/nvim", "#!/bin/sh\n")
	x.write("hist", "git status\necho one\n")
	x.repo("here")
	x.repo("my src/api")
	os.Symlink(gta, d+"/bin/gta")
	x.env = []string{"HOME=" + d, "GTA_HIST=" + d + "/hist", "GTA_FEATURES=" + d + "/features",
		"PATH=" + d + "/bin:" + os.Getenv("PATH"), "GTA_COPY=cat >" + d + "/clip", "LANG=en_US.UTF-8", "XDG_CONFIG_HOME=" + d}
	t.Cleanup(func() { x.tmux("kill-server") })
	return x
}

func (x *term) write(name, text string) {
	p := filepath.Join(x.dir, name)
	os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, []byte(text), 0o700); err != nil {
		x.Fatal(err)
	}
}

func (x *term) read(name string) string { b, _ := os.ReadFile(x.dir + "/" + name); return string(b) }

func (x *term) repo(name string) {
	for _, a := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"},
		{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "x", "--allow-empty"},
		{"update-ref", "refs/remotes/origin/main", "HEAD"},
		{"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main"}} {
		c := exec.Command("git", a...)
		c.Dir = x.dir + "/" + name
		if b, err := c.CombinedOutput(); err != nil {
			x.Fatal(string(b))
		}
	}
}

func (x *term) tmux(a ...string) string {
	c := exec.Command("tmux", append([]string{"-u", "-L", x.server, "-f", "/dev/null"}, a...)...)
	c.Env = append(append(os.Environ(), x.env...), "TMUX=") // a popup gets the server's environment
	b, _ := c.CombinedOutput()
	return string(b)
}

// run starts a command in a fresh terminal.
func (x *term) run(command string) {
	x.tmux("kill-server")
	os.Remove(x.dir + "/out")
	a := []string{"new", "-d", "-s", "t", "-x", "200", "-y", "40", "-c", x.here, "env"}
	a = append(append(a, x.env...), "/bin/sh", "-c", command)
	var msg string
	for range 40 { // the old server may still be exiting, and takes the new session with it
		if msg = x.tmux(a...); msg == "" {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	x.Fatal(msg)
}

func (x *term) open() { x.run("gta >../out; echo CLOSED $?; sleep 60"); x.see("cart.txt") }

func (x *term) screen() string { return x.tmux("capture-pane", "-p", "-t", "t") }

func (x *term) until(what string, ok func(string) bool) {
	x.Helper()
	for range 200 {
		if ok(x.screen()) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	x.Fatalf("%s:\n%s", what, x.screen())
}

func (x *term) see(want string) {
	x.Helper()
	x.until("never saw "+want, func(s string) bool { return strings.Contains(s, want) })
}

// list waits for the prompt line and the number of rows shown.
func (x *term) list(prompt, count string) {
	x.Helper()
	x.until("no "+prompt+" with "+count, func(s string) bool {
		l := strings.SplitN(s, "\n", 3)
		return len(l) > 2 && strings.HasPrefix(l[0], prompt) && strings.HasPrefix(strings.TrimSpace(l[1]), count+" ")
	})
}

func (x *term) keys(k ...string) { x.tmux(append([]string{"send-keys", "-t", "t"}, k...)...) }
func (x *term) text(s string)    { x.tmux("send-keys", "-t", "t", "-l", "--", s) }

func (x *term) result(want string) {
	x.Helper()
	x.see("CLOSED")
	if got := strings.TrimRight(x.read("out"), "\n"); got != want {
		x.Errorf("got %q, want %q", got, want)
	}
}

func TestStartListMixesKinds(t *testing.T) {
	x := newTerm(t)
	api := x.dir + "/my src/api"
	x.open()
	x.list("> ", "3/3")
	x.keys("Enter")
	x.result("cd\n" + api)
	x.open()
	x.text("app/c") // "/" is a prefix, but not inside a query
	x.list("> app/c", "1/3")
	x.keys("Enter")
	x.result("open\n" + x.here + "/app/cart.txt")
	x.open()
	x.keys("C-f")
	x.list("files> ", "2/2")
	x.keys("C-f")
	x.list("> ", "3/3")
	x.keys("C-d")
	x.list("dirs> ", "2/2") // the recent folder and app/
}

func TestChainAndBack(t *testing.T) {
	x := newTerm(t)
	x.open()
	x.text(">")
	x.list(">> ", "1/1")
	x.keys("Tab")
	x.list("api> ", "1/1")
	x.text("#")
	x.list("api #> ", "0/0")
	x.text("retry")
	x.list("api #> retry", "1/1")
	x.keys("C-o")
	x.result("insert\n" + x.dir + "/my src/api/hooks.txt:3\n3")

	x.open()
	x.text(">")
	x.list(">> ", "1/1")
	x.keys("C-b")
	x.list("api %> ", "2/2") // main and origin/main, not origin/HEAD
	x.keys("BSpace")
	x.list(">> ", "1/1")
	x.keys("BSpace")
	x.list("> ", "3/3")
}

func TestOtherBuiltins(t *testing.T) {
	x := newTerm(t)
	x.open()
	x.text("!")
	x.list("!> ", "2/2")
	x.keys("Enter")
	x.result("line\ngit status")
	x.open()
	x.text("#")
	x.list("#> ", "0/0")
	x.text("needle")
	x.list("#> needle", "1/1")
	x.keys("C-y")
	x.result("copy\n./app/cart.txt:2\n2")
	if c := x.read("clip"); c != "./app/cart.txt:2" {
		t.Errorf("clipboard: %q", c)
	}
	x.open()
	x.text("?")
	x.see("every feature")
	x.text("branches")
	x.list("?> branches", "1/13")
	x.keys("Enter")
	x.list("%> ", "2/2")
}

func TestPullRequests(t *testing.T) {
	x := newTerm(t)
	x.write("bin/gh", "#!/bin/sh\necho '#12  Fix it (again)  (@me)  https://github.com/o/r/pull/12'\n")
	x.open()
	x.text("&")
	x.list("&> ", "1/1")
	x.keys("C-o")
	x.result("insert\n[PR #12](https://github.com/o/r/pull/12)")
}

func TestHostileNamesStayData(t *testing.T) {
	x := newTerm(t)
	os.RemoveAll(x.dir + "/my src/api")
	x.write("my src/x)+execute-silent(touch PWNED)+change-prompt(y/zz'; touch PWNED; $(touch PWNED).txt", "")
	x.write("bin/zoxide", "#!/bin/sh\n")
	x.write("features/jobs.toml", "prefix = \"=\"\nlist = \"\"\"printf '%s\\\\n' \\\"it's; touch PWNED; #\\\" \"\"\"\n"+
		"[keys]\nenter = { run = 'echo \"ran $item\"' }\n")
	x.open()
	x.text(">")
	x.list(">> ", "1/1")
	x.keys("Tab")
	x.list("x__execute-silent_touch_PWNED__change-prompt_y> ", "1/1")
	// the folder's own row also counted 1/1, and its preview names the file too
	x.until("no row for the file", regexp.MustCompile(`(?m)^\S? *zz'`).MatchString)
	x.keys("C-o")
	x.see("CLOSED")
	if o := x.read("out"); !strings.Contains(o, "/zz'; touch PWNED; $(touch PWNED).txt") {
		t.Errorf("%q", o)
	}
	x.open()
	x.text("=")
	x.list("=> ", "1/1")
	x.keys("Enter")
	x.see("ran it's; touch PWNED; #")
	if m, _ := filepath.Glob(x.dir + "/*/PWNED"); len(m) > 0 {
		t.Error("a name ran as a command")
	}
}

func TestAwkwardNames(t *testing.T) {
	x := newTerm(t)
	x.write("here/café \"x\".txt", "")
	x.write("here/evil\rname.txt", "")
	x.open()
	x.see("1 hidden: control characters")
	x.text("caf")
	x.list("> caf", "1/4")
	x.keys("C-o")
	x.result("insert\ncafé \"x\".txt")
}

func TestProblemsAreShown(t *testing.T) {
	x := newTerm(t)
	x.write("features/one.toml", "prefix = \"1\"\nlist = \"echo no daemon >&2; exit 1\"\n")
	x.write("features/two.toml", "prefix = \"2\"\nlist = \"echo first; echo lost it >&2; exit 1\"\n")
	x.write("features/three.toml", "prefix = \"3\"\nneeds = [\"nosuchtool\"]\nlist = \"nosuchtool\"\n")
	x.write("features/four.toml", "prefix = \"4\"\nlist = '''printf '\\033[31mred\\033[0m\\n' '''\n")
	x.write("features/five.toml", "lst = 1\n")
	x.open()
	x.see("! five.toml: unknown key \"lst\"")
	x.text("1")
	x.list("1> ", "0/0")
	x.see("! one: no daemon")
	for prefix, want := range map[string]string{"2": "! two: incomplete: lost it", "3": "! three needs nosuchtool", "4": "red"} {
		x.keys("BSpace")
		x.list("> ", "3/3")
		x.text(prefix)
		x.see(want)
	}
}

func TestActionsOnTheTerminal(t *testing.T) {
	x := newTerm(t)
	x.write("jobs", "alpha\nbeta\n")
	x.write("features/jobs.toml", `
prefix = "1"
list = "cat ../jobs"
also = [{ name = "all", list = "echo old; cat ../jobs" }]
[keys]
enter = { run = "[ -t 0 ] && [ -t 1 ] && echo on-a-terminal; exit 7" }
ctrl-x = { run = 'grep -vxF -- "$item" ../jobs >../j; mv ../j ../jobs', confirm = "Delete $item?", stay = true }
ctrl-t = { run = "exit 4", stay = true }
ctrl-u = { insert = "u" }
`)
	x.open()
	x.text("car")
	x.keys("C-u") // bound by jobs, but here it still edits the query
	x.list("> ", "3/3")
	x.text("1")
	x.list("1> ", "2/2")
	x.keys("C-s")
	x.list("1 all> ", "3/3")
	x.keys("C-s")
	x.list("1> ", "2/2")
	x.keys("C-x")
	x.see("Delete alpha? [y/N]")
	x.keys("n", "Enter")
	x.list("1> ", "2/2")
	x.keys("C-x")
	x.see("Delete alpha? [y/N]")
	x.keys("y", "Enter")
	x.list("1> ", "1/1")
	x.keys("C-t")
	x.see("! jobs: ctrl-t failed: exit status 4")
	x.keys("Enter")
	x.see("on-a-terminal")
	x.see("CLOSED 7")
}

func TestZshWidget(t *testing.T) {
	x := newTerm(t)
	if !have("zsh") {
		t.Skip("zsh not installed")
	}
	x.write(".zshenv", "skip_global_compinit=1\n") // Ubuntu's /etc/zsh/zshrc can stop to ask a question
	x.write(".zshrc", "alias gta='echo ALIAS'\nPS1='%1~ %% '\nEDITOR='echo EDIT'\neval \"$(command gta init zsh)\"\n")
	x.env = append(x.env, "ZDOTDIR="+x.dir, "GTA_HIST=")
	open := func(line string) {
		x.run("zsh -i")
		x.see("here %")
		x.text(line)
		x.keys("C-\\")
		x.see("cart.txt")
	}
	open("ls ")
	x.keys("C-o") // the recent folder, which has a space
	x.see("ls '" + x.dir + "/my src/api'")
	open("")
	x.keys("Enter")
	x.see("api %")
	open("")
	x.text("cart")
	x.see("1/3")
	x.keys("Enter")
	x.see("EDIT " + x.here + "/app/cart.txt")
}

func TestTmuxFrontEnd(t *testing.T) {
	x := newTerm(t)
	x.run("exec cat")
	x.tmux("set", "-g", "@gta-match", "^cat$")
	x.write("gta.tmux", tmuxInit)
	x.tmux("source-file", x.dir+"/gta.tmux")
	// a popup needs an attached client, so attach from a second server
	y := &term{T: t, dir: x.dir, here: x.here, server: x.server + "o", env: append(x.env, "TMUX=")}
	t.Cleanup(func() { y.tmux("kill-server") })
	y.run("exec tmux -u -L " + x.server + " attach -t t")
	x.until("not attached", func(string) bool { return strings.TrimSpace(x.tmux("list-clients")) != "" })
	y.keys("C-\\")
	y.see("cart.txt")
	y.text("cart")
	y.see("1/3")
	y.keys("Enter")
	x.see("app/cart.txt")
}

func TestNvimFrontEnd(t *testing.T) {
	x := newTerm(t)
	nvim, err := exec.LookPath("nvim")
	if err != nil {
		t.Skip("nvim not installed")
	}
	repo, _ := os.Getwd()
	x.write("init.lua", "vim.opt.rtp:prepend('"+repo+"')\nrequire('gta').setup()\n")
	x.run(nvim + " -n -i NONE -u ../init.lua ../claude-prompt-1.md")
	x.see("claude-prompt-1.md")
	x.keys("i")
	x.text("look at ")
	x.see("look at")
	x.keys("C-\\")
	x.see("cart.txt")
	x.text("cart")
	x.see("1/3")
	x.keys("Enter")
	x.see("look at app/cart.txt")
}
