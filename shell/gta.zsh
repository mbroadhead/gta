# gta zle widget: Ctrl-\ opens the picker (set GTA_KEY before this to change it). In .zshrc: eval "$(command gta init zsh)"
# "command gta": Oh My Zsh's git plugin has an alias named gta.
_gta() {
  local hist out; local -a o
  # this shell's history, including commands not yet written to $HISTFILE
  hist=$(mktemp); fc -rln 1 | awk '!s[$0]++' >$hist
  out=$(GTA_HIST=$hist GTA_QUOTE=1 command gta)
  rm -f $hist
  zle reset-prompt
  o=("${(@f)out}")  # effect, text, line
  case $o[1] in
    insert) LBUFFER+="$o[2] " ;;
    line) BUFFER=$o[2]; CURSOR=$#BUFFER ;;  # not run: Enter does that
    copy) zle -M "copied: $o[2]" ;;
    cd) BUFFER="cd ${(q)o[2]}"; zle accept-line ;;
    open) BUFFER="${EDITOR:-vi} ${o[3]:+"+$o[3] "}${(q)o[2]}"; zle accept-line ;;
  esac
}
zle -N _gta
bindkey -M emacs "${GTA_KEY:-^\\}" _gta; bindkey -M viins "${GTA_KEY:-^\\}" _gta; bindkey -M vicmd "${GTA_KEY:-^\\}" _gta
