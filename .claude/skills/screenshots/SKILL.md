---
name: screenshots
description: Capture the README screenshots of the real psafe picker (tree, search and edit form) from demo.psafe3 in a floating foot window on Hyprland. Use when asked to take, update, or refresh screenshots after UI changes.
---

# Capturing psafe screenshots

Screenshots come from the real app in a real terminal, so they show the
terminal's own colors and font.

## Steps

1. Run the script from the repo root. It builds psafe, then opens a floating
   window for each shot, pinned to every workspace and focused while it is
   captured:

   ```
   sh scripts/screenshots.sh
   ```

   It writes `screenshots/tree.png`, `search.png` and `edit.png`, the images
   the README shows. `FONT` (default `JetBrainsMonoNerdFont:size=11`) can be
   set in the environment.

2. Look at each PNG with the Read tool before using it. Check that nothing is
   cut off, the list has no large empty area, and the `[psafe]` header shows.
   `grim` captures a screen region, so a shot that shows anything other than
   psafe is part of the user's desktop: restore it with
   `git checkout screenshots/` right away and do not use or describe it.

## To capture a different view

Each `shot` line at the end of the script gives the file name, the window
size in logical pixels, and the keys to send (tmux send-keys names; `-l text`
types text). The database opens with the password `demo`, given through
`PSAFE_PASSWORD_CMD`, and `--no-cache` keeps it out of the keyring.

To check a key sequence before capturing, run psafe in a detached tmux session
and read the screen as text:

```
tmux -L psafe-try new-session -d -x 100 -y 30 "PSAFE_PASSWORD_CMD='echo demo' ./psafe --no-cache demo.psafe3"
tmux -L psafe-try send-keys Right Down
tmux -L psafe-try capture-pane -p
tmux -L psafe-try kill-server
```

## Requirements and notes

- Hyprland with `hyprctl`, `foot`, `grim`, `tmux`, `python3`, and
  JetBrainsMono Nerd Font. Ghostty is not installed on this machine.
- tmux runs on a private socket (`-L psafe-shots`) with a config the script
  writes, so the user's tmux sessions and settings (mouse mode, status line)
  never reach the shots. Never run a bare `tmux kill-server`.
- The script waits for the previous tmux server to exit before starting the
  next shot; otherwise `new-session` can reach the exiting server and fail
  with "server exited unexpectedly".
- The user may be working on the desktop while it runs. The script focuses
  and raises the window right before each capture, retries if another window
  takes focus, and stops rather than capture another window.
- Hyprland here is configured in Lua: dispatchers are `hl.dsp.*` expressions,
  e.g. `hyprctl dispatch "hl.dsp.window.float({ action = 'enable', window = 'address:0x...' })"`.
  Start apps with `setsid -f`, not `hyprctl dispatch exec`.
- Monitors run at scale 1.5, so a window of W x H logical pixels gives a PNG
  of 1.5 W x 1.5 H.
