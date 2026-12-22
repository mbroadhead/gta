// gta is a Sublime-style "goto anything" picker on fzf whose every list is a small TOML file (see features/).
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"

	_ "embed"
)

const version = "0.0.0-dev"

//go:embed shell/gta.zsh
var zshInit string

//go:embed tmux/gta.tmux
var tmuxInit string

const usage = `usage: gta                  open the picker and print the pick: effect, text, line
       gta --tmux [PANE]    type the pick into a tmux pane
       gta init zsh|tmux    print the setup for a front end
       gta features         list the features
       gta show FEATURE     print a feature's TOML
       gta check            check your feature files
       gta --version`

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "gta:", err)
		os.Exit(1)
	}
}

func main() {
	args := append(os.Args[1:], "", "")
	switch args[0] {
	case "--version":
		fmt.Println("gta", version)
		return
	case "init":
		text := map[string]string{"zsh": zshInit, "tmux": tmuxInit}[args[1]]
		if text == "" {
			must(errors.New("init needs zsh or tmux"))
		}
		fmt.Print(text)
		return
	}
	all, errs := loadFeatures()
	switch args[0] {
	case "_list":
		list(all)
	case "_change":
		onChange(all)
	case "_back":
		onBack(all)
	case "_load":
		onLoad(all)
	case "_key":
		onKey(all, args[1], args[2])
	case "_run":
		onRun(all, args[1])
	case "_preview":
		preview(all, args[1])
	case "check":
		for _, e := range errs {
			fmt.Println(e)
		}
		if len(errs) > 0 {
			os.Exit(1)
		}
		fmt.Printf("%d features, no problems. Yours go in %s\n", len(all), userDir())
	case "features":
		for _, n := range slices.Sorted(maps.Keys(all)) {
			fmt.Printf("%-14s %-3s %s\n", n, all[n].Prefix, all[n].About)
		}
	case "show":
		f := all[args[1]]
		if f == nil {
			must(fmt.Errorf("no feature named %q", args[1]))
		}
		fmt.Print(f.source)
	case "":
		os.Exit(pick(all, errs, ""))
	case "--tmux":
		pane := args[1]
		if pane == "" { // tmux 3.8 leaves #{pane_id} in a popup command unexpanded
			pane = tmux("display", "-p", "#{pane_id}")
		}
		must(os.Chdir(tmux("display", "-p", "-t", pane, "#{pane_current_path}")))
		os.Setenv("GTA_INSERT", "1")
		os.Exit(pick(all, errs, pane))
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
}

func tmux(args ...string) string {
	b, err := exec.Command("tmux", args...).Output()
	must(err)
	return strings.TrimSuffix(string(b), "\n")
}

func header(all Features) string {
	var h []string
	for _, n := range slices.Sorted(maps.Keys(all)) {
		if p := all[n].Prefix; p != "" {
			h = append(h, p+n)
		}
	}
	return strings.Join(h, "  ") + "\n^F files  ^D dirs  Tab/^B dir's files/branches  ^Y copy  ^O insert"
}

// pick runs fzf and carries out the choice. With a pane, the text is typed there instead of printed.
func pick(all Features, errs []error, pane string) int {
	must(checkFzf())
	var err error
	stateDir, err = os.MkdirTemp("", "gta")
	must(err)
	defer os.RemoveAll(stateDir)
	self, err := os.Executable()
	must(err)
	os.Setenv("GTA_STATE", stateDir)
	os.Setenv("GTA_SELF", self)
	if os.Getenv("GTA_HIST") == "" {
		must(writeHistory(stateDir + "/history"))
		os.Setenv("GTA_HIST", stateDir+"/history")
	}
	newState().save()
	if len(errs) > 0 {
		var broken []string
		for _, e := range errs {
			broken = append(broken, e.Error())
		}
		writeAtomic("failed", []byte(strings.Join(broken, "\n")))
	}

	keys := map[string]bool{"ctrl-f": true, "ctrl-d": true, "ctrl-s": true}
	for _, k := range kinds {
		maps.Copy(keys, boolKeys(k))
	}
	for _, f := range all {
		maps.Copy(keys, boolKeys(f.Keys))
	}
	height := "60%"
	if os.Getenv("GTA_INSERT") != "" {
		height = "100%"
	}
	call := func(event, action string) string { return "--bind=" + event + `:transform:"$GTA_SELF" ` + action }
	args := []string{
		"--with-shell=/bin/sh -c", "--delimiter=\t", "--with-nth=1", "--tiebreak=index", "--reverse", "--height=" + height,
		"--prompt=> ", "--header=" + header(all), `--preview="$GTA_SELF" _preview {}`,
		call("load", "_load"), call("change", "_change"), call("backward-eof", "_back"),
	}
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		args = append(args, call(k, "_key "+k+" {}"))
	}
	fzf := exec.Command("fzf", args...)
	fzf.Stderr = os.Stderr
	// fzf runs this for the first list if stdin is a terminal; start:reload would make fzf before 0.54 load twice
	fzf.Env = append(os.Environ(), `FZF_DEFAULT_COMMAND="$GTA_SELF" _list`)
	tty, err := os.Open("/dev/tty")
	must(err)
	defer tty.Close()
	fzf.Stdin = tty
	runErr := fzf.Run()
	b, err := os.ReadFile(stateDir + "/result")
	if err != nil {
		if code := exitCode(runErr); code != 0 && code != 1 && code != 130 { // 1: no match, 130: Esc
			return code
		}
		return 0
	}
	var r Result
	must(json.Unmarshal(b, &r))
	return finish(r, pane)
}

func finish(r Result, pane string) int {
	effect, text := string(r.Effect), string(r.Text)
	switch {
	case effect == "run":
		v := map[string]string{}
		for n, x := range r.Values {
			v[n] = string(x)
		}
		err := runOnTerminal(string(r.Command), string(r.Confirm), string(r.Root), v)
		if err != nil && exitCode(err) < 0 {
			must(err)
		}
		return exitCode(err)
	case effect == "copy":
		must(copyText(text))
		if pane != "" {
			tmux("display", "copied: "+strings.ReplaceAll(text, "#", "##"))
			return 0
		}
	case pane != "":
		tmux("send-keys", "-t", pane, "-l", "--", text+" ")
		return 0
	}
	fmt.Printf("%s\n%s\n%s\n", effect, text, r.Line)
	return 0
}

func boolKeys(m map[string]Action) map[string]bool {
	o := map[string]bool{}
	for k := range m {
		o[k] = true
	}
	return o
}

// exitCode is 0 for no error and -1 for one that is not an exit status.
func exitCode(err error) int {
	var e *exec.ExitError
	if err == nil {
		return 0
	} else if errors.As(err, &e) {
		return e.ExitCode()
	}
	return -1
}

func checkFzf() error {
	b, err := exec.Command("fzf", "--version").Output()
	if err != nil {
		return errors.New("fzf not found")
	}
	m := regexp.MustCompile(`^(\d+)\.(\d+)`).FindStringSubmatch(string(b))
	if m == nil {
		return nil // a development build
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	if major == 0 && minor < 51 {
		return errors.New("needs fzf 0.51 or newer")
	}
	return nil
}

// writeHistory is for front ends other than the zsh widget, which passes the shell's own history: the history file,
// newest first, without repeats.
func writeHistory(to string) error {
	from := os.Getenv("HISTFILE")
	if from == "" {
		from = os.Getenv("HOME") + "/.zsh_history"
	}
	b, err := os.ReadFile(from)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	extended := regexp.MustCompile(`^: \d+:\d+;`)
	seen := map[string]bool{}
	var out []string
	for _, l := range slices.Backward(strings.Split(unmetafy(b), "\n")) {
		if l = extended.ReplaceAllString(l, ""); l != "" && !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	return os.WriteFile(to, []byte(strings.Join(out, "\n")+"\n"), 0o600)
}

// zsh stores bytes above 0x82 in its history file as 0x83 followed by the byte xor 32
func unmetafy(b []byte) string {
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		if b[i] == 0x83 && i+1 < len(b) {
			i++
			out = append(out, b[i]^32)
		} else {
			out = append(out, b[i])
		}
	}
	return string(out)
}
