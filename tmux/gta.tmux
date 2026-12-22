# gta for tmux: Ctrl-\ in a pane whose command matches @gta-match opens the picker in a popup
# and types the pick into that pane. Every other pane gets Ctrl-\ as usual (the zsh widget handles it there).
# Load with: run-shell "gta init tmux | tmux source-file -"   (gta on the server's PATH)
#
# The default matches Claude Code, which tmux sees as its version number (e.g. 2.1.353). To also match other
# prompt apps, set it before sourcing, e.g.: set -g @gta-match '^(aider|[0-9]+[.][0-9]+[.][0-9]+)$'
#
# The fallback sends the raw byte (0x1c): a quoted `C-\` is re-parsed by if-shell, where the trailing backslash is
# a syntax error. No #{...} in the popup command (tmux 3.8 leaves it unexpanded; -d is expanded), so
# gta asks tmux for the pane itself.
%if "#{==:#{@gta-match},}"
set -g @gta-match '^[0-9]+[.][0-9]+[.][0-9]+$'
%endif
bind-key -n 'C-\' if-shell -F '#{m/r:#{@gta-match},#{pane_current_command}}' \
  'display-popup -E -h 80% -w 90% "gta --tmux"' \
  'send-keys -H 1c'
