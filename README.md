# gta

One key opens a picker over files, folders, repos, branches, pull requests, history and code. Every list is a small TOML file, so adding your own means adding a file.

This is in development: the file format can still change.

## Install

Needs Go 1.25 to build and fzf 0.51 or newer to run. Avoid fzf 0.55 to 0.56.0: a bug fixed in 0.56.1 can leave a list incomplete after a filter key. The built-in lists use git, fd and rg, and optionally zoxide, ghq, gh, nvim and bat.

```sh
go install .                      # from a clone
```

zsh, in `.zshrc`:

```sh
eval "$(command gta init zsh)"    # "command": Oh My Zsh's git plugin has an alias named gta
```

tmux, to use it in Claude Code's prompt:

```tmux
run-shell "gta init tmux | tmux source-file -"
```

The popup uses the tmux server's `PATH`. If it closes at once, `gta` is not on that `PATH`.

nvim 0.11 or newer, for Claude Code's Ctrl-G prompt file: put this repo on the runtime path and call `require("gta").setup()`.

## Use

Ctrl-\ opens it. Type to search recent folders, recent files and the files here, or type a prefix first:

| Prefix | List | Prefix | List |
|---|---|---|---|
| `#` | text in files | `>` | ghq repos |
| `@` | functions, classes, types | `%` | branches |
| `~` | your home folder | `&` | pull requests |
| `/` | the whole disk | `!` | shell history |
| `?` | every feature | | |

| Key | Does |
|---|---|
| Enter | open the file, go to the folder, or insert the text |
| Tab, Ctrl-B | on a folder: its files, its branches |
| Backspace on an empty query | back one list |
| Ctrl-O, Ctrl-Y | insert, copy |
| Alt-D | go to the file's folder |
| Ctrl-F, Ctrl-D | only files, only folders |
| Ctrl-S | the feature's next list |

## Add a list

Put a file in `~/.config/gta/features/`. Its name is the feature's name. This is `docker.toml`:

```toml
about = "containers"
prefix = "="
needs = ["docker"]
list = "docker ps --format '{{.Names}}\t{{.Image}}'"
match = '^(?<name>\S+)'
preview = 'docker logs --tail 50 "$name"'
also = [{ name = "all", list = "docker ps -a --format '{{.Names}}\t{{.Image}}'" }]

[keys]
enter = { line = "docker exec -it $name sh" }
ctrl-x = { run = 'docker rm -f "$name"', confirm = "Remove $name?", stay = true }
```

`gta check` finds mistakes in your files. `gta show grep` prints a built-in to start from; a file with a built-in's name replaces it. A broken file is reported in the picker and skipped.

| Field | Meaning |
|---|---|
| `list` | shell command that prints one row per line |
| `include` | instead of `list`: names of features to merge |
| `about`, `prefix` | the description, and what to type to open it |
| `kind` | `text` (default), `command`, `file`, `dir`, or `path` (a folder if it ends in `/`); sets the default keys |
| `match` | regular expression whose lower-case named groups become values |
| `show` | what to display instead of the row |
| `preview` | shell command for the preview |
| `live` | run `list` again with `$query` on each keystroke |
| `also` | more lists for Ctrl-S |
| `needs` | programs that must be installed |

A key has one action: `open`, `cd`, `insert`, `copy`, `line` (put on the command line), `run` (shell command) or `go` (open another feature, in the row's folder). `run` can add `confirm = "..."` to ask first and `stay = true` to return to the list.

Actions and `show` can use `$item` (the row), `$file`, `$dir`, `$line`, `$at` (path and line), `$root`, and your `match` groups. Shell commands get the same values as environment variables: write `"$name"` in double quotes, and no file or branch name can run as a command. `list` gets `$query`, `$root`, `$only` (`file` or `dir`) and `$top` (the top of the repo).

A feature file runs commands on your machine. Read one before you install it.

## Test

`go test .` checks the format and drives the real picker in private tmux servers.
