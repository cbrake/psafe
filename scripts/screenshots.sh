#!/bin/sh
# Regenerate the README screenshots in screenshots/ from demo.psafe3.
#
# Each shot runs psafe in a real foot window on Hyprland, drives it through
# tmux, and captures the window with grim. Needs foot, tmux, hyprctl, grim
# and python3. A window opens on the current workspace for each shot.
set -eu

cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
# A private tmux server with its own config keeps the user's tmux sessions
# and settings (mouse mode, status line) out of the shots.
conf=$tmp/tmux.conf
cat >"$conf" <<'CONF'
set -g mouse off
set -g status off
set -g default-terminal "tmux-256color"
set -as terminal-features ",foot*:RGB"
set -sg escape-time 0
CONF
t="tmux -L psafe-shots -f $conf"
font=${FONT:-JetBrainsMonoNerdFont:size=11}
trap '$t kill-server 2>/dev/null || true; rm -rf "$tmp"' EXIT

go build -o "$tmp/psafe" .
mkdir -p screenshots

# client address|geometry prints the screenshot window's address, or its
# position and size for grim, if the window is open.
client() {
	hyprctl clients -j | python3 -c '
import json, sys
for c in json.load(sys.stdin):
    if c["class"] == "psafe.shot":
        x, y = c["at"]
        w, h = c["size"]
        print(c["address"] if sys.argv[1] == "address" else f"{x},{y} {w}x{h}")' "$1"
}

# shot NAME WIDTH HEIGHT KEYS...: open the picker in a window of WIDTH x HEIGHT
# logical pixels, send each key (a "-l text" pair types text), and save the
# window as screenshots/NAME.png.
shot() {
	name=$1 width=$2 height=$3
	shift 3
	$t kill-server 2>/dev/null || true
	# Wait for the previous server to exit, or new-session can reach it.
	while $t ls >/dev/null 2>&1; do sleep 0.1; done
	$t new-session -d -s s \
		"env PSAFE_PASSWORD_CMD='echo demo' $tmp/psafe --no-cache demo.psafe3; sleep 600"
	setsid -f foot --app-id=psafe.shot -f "$font" $t attach -t s >/dev/null 2>&1
	i=0
	while [ -z "$(client address)" ]; do
		i=$((i + 1))
		if [ $i -gt 50 ]; then
			echo "the foot window did not open" >&2
			exit 1
		fi
		sleep 0.2
	done
	w="address:$(client address)"
	hyprctl dispatch "hl.dsp.window.float({ action = 'enable', window = '$w' })" >/dev/null
	hyprctl dispatch "hl.dsp.window.resize({ x = $width, y = $height, window = '$w' })" >/dev/null
	hyprctl dispatch "hl.dsp.window.center({ window = '$w' })" >/dev/null
	hyprctl dispatch "hl.dsp.window.pin({ action = 'enable', window = '$w' })" >/dev/null
	sleep 1
	while [ $# -gt 0 ]; do
		if [ "$1" = -l ]; then
			$t send-keys -t s -l "$2"
			shift 2
		else
			$t send-keys -t s "$1"
			shift
		fi
		sleep 0.2
	done
	sleep 0.5
	# grim captures a screen region, not a window, so the window must be the
	# topmost thing there. It is pinned to every workspace; focus and raise
	# it right before the capture, and retry if another window takes focus.
	i=0
	while :; do
		hyprctl dispatch "hl.dsp.focus({ window = '$w' })" >/dev/null
		hyprctl dispatch "hl.dsp.window.bring_to_top()" >/dev/null
		sleep 0.3
		active=$(hyprctl activewindow -j | python3 -c 'import json, sys; print(json.load(sys.stdin).get("class", ""))')
		[ "$active" = psafe.shot ] && break
		i=$((i + 1))
		if [ $i -ge 5 ]; then
			echo "the screenshot window is not focused (active: $active); not capturing" >&2
			exit 1
		fi
	done
	grim -g "$(client geometry)" "screenshots/$name.png"
	hyprctl dispatch "hl.dsp.window.close({ window = '$w' })" >/dev/null
	while [ -n "$(client address)" ]; do sleep 0.2; done
	echo "screenshots/$name.png"
}

shot tree 840 560 Right Down Down Down Right Down Down Right Down
shot search 840 560 -l git Down
shot edit 840 360 -l gitea C-x
