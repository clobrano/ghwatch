# Records docs/demo.gif with VHS (https://github.com/charmbracelet/vhs).
# Run from the repository root:
#
#   vhs docs/demo/demo.tape
#
# It builds ghwatch and the demo daemon (docs/demo/main.go) into a scratch
# directory and plays a scripted story, so it needs no GitHub access and
# does not touch your watchlist or a running daemon.
#
# The alert bell and the comment mark are Nerd Fonts glyphs (codicons):
# set FontFamily to a Nerd Font you have installed, or they show as boxes.

Output docs/demo.gif

Require go

Set Shell "bash"
Set FontFamily "JetBrainsMono Nerd Font"
Set FontSize 15
Set Width 1100
Set Height 640
Set Padding 12
Set Theme "Catppuccin Frappe"
Set TypingSpeed 80ms
Set CursorBlink false

Hide
Type "export PS1='$ ' D=$(mktemp -d)" Enter
Type "export XDG_CONFIG_HOME=$D/c XDG_STATE_HOME=$D/s XDG_RUNTIME_DIR=$D/r BROWSER=true PATH=$D:$PATH" Enter
# An empty config.toml: ghwatch would otherwise write its commented
# default on the first run, and say so on the terminal.
Type "mkdir -p $D/c/ghwatch && touch $D/c/ghwatch/config.toml" Enter
Type "go build -o $D/ghwatch ./cmd/ghwatch && go build -o $D/demo ./docs/demo && echo build-$((1+1))-ok" Enter
Wait+Screen /build-2-ok/
# The story clock starts with the demo daemon: keep the next steps quick.
Type "(demo >/dev/null 2>&1 &); sleep 0.5; clear" Enter
Sleep 700ms
Show

# Story time in brackets: the scripted events happen at 5s (a new
# comment), 13s (a job fails), 16s, 25s and 34s (the merge queue).

# The PR list, grouped by status; a reviewer comments on #123 [5s] and
# the list marks and counts it. [~1s]
Type "ghwatch" Sleep 400ms Enter
Sleep 5.5s

# Open #123 on its comments. Expand the thread: the code it is about,
# then the comments; j/k move a line, J/K jump to the next comment, down
# to the new one. [~6s]
Enter Sleep 1.2s
Type "k" Sleep 400ms
Type "e" Sleep 1.4s
Type "j" Sleep 300ms
Type "j" Sleep 300ms
Type "J" Sleep 700ms
Type "J" Sleep 1.2s

# The checks: e2e-aws-ovn fails and moves to the Failed group. [~12s]
Type "v" Sleep 3.5s
# Alerts on for the PR.
Type "n" Sleep 2s

# l l: past infra#58 to #131, now in the Queued group; enter opens the
# queue page.
Type "l" Sleep 300ms
Type "l" Sleep 2.2s
Enter Sleep 2s

# Notification settings.
Type "N" Sleep 2.5s
Escape Sleep 3s

# Keys, then the legend. [~29s]
Type "?" Sleep 2.5s
Tab Sleep 3s
Type "x" Sleep 1s

# Back to the list: #131 has merged [34s] and moved to Merged; infra#58 shows
# your review is requested (?), and that you commented.
Escape Sleep 3s

# s sorts the list, inside each group: by title, infra#58 ("Add …") comes
# before #123, and #140 ("Document …") before #131.
Type "s" Sleep 1.2s
Type "j" Sleep 400ms
Type "j" Sleep 600ms
Enter Sleep 3.5s

# The GIF ends on the sorted list: quit out of sight.
Hide
Type "q" Sleep 500ms
Type "pkill -f $D/demo; rm -rf $D" Enter
