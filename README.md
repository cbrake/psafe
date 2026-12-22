# psafe

![psafe logo](logo.svg)

Use [Password Safe](https://pwsafe.org/) (`.psafe3`) databases from the terminal, as a command line tool or a fast interactive picker that can also edit and add entries.

psafe reads and writes the same file as Password Safe and PasswdSafe on Android. When it saves, it changes only the fields you edited and keeps every other field as it was, including field types psafe does not know.

![The psafe picker showing the demo database as a tree of groups, with the selected entry's details below](screenshots/tree.png)

## Why a password file

With Password Safe, you own your passwords. They live in one encrypted file on your own devices, so they are not part of a centralized platform that attackers target because it holds millions of vaults. To use the same passwords on every device, sync the file with any tool you already trust, such as Syncthing, Dropbox or pCloud.

## Install

Download the binary for your machine from the [releases](https://github.com/cbrake/psafe/releases) (`x86_64` for most PCs), make it executable, and put it on your `PATH`, for example as `~/.local/bin/psafe`. Or build it from source:

```bash
go build -o ~/.local/bin/psafe .
```

`psafe update` installs the latest release over the running binary, after checking it against the release's published checksums. `psafe update --check` only reports whether a newer release exists. psafe runs on Linux.

## Try it

`demo.psafe3` is a sample database to explore psafe with. Its master password is `demo`, and every entry in it is made up.

```bash
psafe demo.psafe3
```

## Picker

Run `psafe` with no command, optionally with a search: `psafe github`. To open a database other than the default, name it first: `psafe ~/Dropbox/other.psafe3`, or `psafe other.psafe3 github` to search it.

With an empty search, the picker shows the database as a tree of groups, the way Password Safe does: nested groups such as `Work.Email` appear as `Email` inside `Work`, with the number of entries in each. Groups start closed.

Typing searches the database, groups first. Matching is fuzzy and never looks at passwords or notes.

![Searching for git: the matching entries stay inside their groups](screenshots/search.png)

- **Groups** whose name matches are listed closed, and the cursor starts on the best one, so `enter` opens it and `ctrl+t` puts it at the top. The count above the list shows how many groups matched.
- **Entries** match on their title, username, URL and email. Words can also name the group, so `work git` finds `github` in `Work`, but an entry never matches on its group name alone: searching `work` finds the Work group, not each entry in it.
- Results stay in the tree, inside their groups, so each match shows where it lives. Without a matching group, the cursor starts on the best entry.
- Shortening the search with backspace, or clearing it with `esc`, puts the cursor back where it was the last time the search read the same, when that row is still shown.

A search can start with a group path, like a directory path in a shell:

| Search | Finds |
| --- | --- |
| `work/` | everything in Work |
| `work/em/gm` | `gm` in the group under Work whose name starts with `em` |
| `/home/bank` | `bank` in Home, starting from the top even when a group is pinned |
| `/custom` | the top-level group Customer, and nothing deeper |

Each part before the last `/` picks the groups at that level whose names start with it, ignoring letter case, with a fuzzy match as a fallback. The part after the last `/` names the groups and entries directly at that level whose names start with it (or, when none do, contain it), the way a shell completes a path. When a part matches several groups, all of them are searched. The groups the path reaches show above the list, or "no group matches" when a part finds none. Without a leading `/`, the path starts from the pinned group. To search for a slash itself, type `\/`.

`ctrl+t` puts the group under the cursor (or the selected entry's group) at the top of the tree: only that group is shown, its path appears above the list, and searches stay inside it. `esc` moves back up one group at a time.

| Key | Action |
| --- | --- |
| `→` / `←` | Open / close a group; `←` on an entry moves to its group |
| `enter` | Copy the password; the picker stays open. On a group, open or close it |
| `ctrl+t` | Put the group at the top of the tree |
| `ctrl+e` | Expand all, or collapse all when everything is already open: the selected group and every group inside it; on an entry, the group at the top, or the whole tree |
| `ctrl+y` | Copy the password |
| `ctrl+u` / `ctrl+l` | Copy the username / URL |
| `ctrl+o` | Open the URL in the browser |
| `ctrl+r` | Show or hide the password and notes |
| `ctrl+x` or `F2` / `ctrl+a` | Edit the selected entry / add an entry (see [Editing](#editing)) |
| `↑`/`↓`, `ctrl+p`/`ctrl+n`, `page up`/`page down`, `ctrl+b`/`ctrl+f` | Move |
| `esc` | Clear the search, then move up from a top group, then quit |

While searching, `→` and `←` move within the search text instead.

The picker uses the terminal's colors, so it follows the Omarchy theme. To open it in a floating window from a key binding, launch it in a terminal with the `TUI.float` app ID, which Omarchy floats: `xdg-terminal-exec --app-id=TUI.float -e psafe`.

## Mouse

In the picker, the wheel moves the selection and a click selects a row. Clicking a group's `▸`/`▾` marker, or clicking a group that is already selected, opens or closes it. A double click on an entry copies its password, like `enter`.

A right click opens a menu of the actions for that row, each with its key: copy the password, username or URL, open the URL, show the password, edit, add an entry in the same group, or put the group at the top. On a group, it opens or closes it, expands everything, puts it at the top, or adds an entry in it. Pick an item with a click, or with `↑`/`↓` and `enter`; `esc` or a click elsewhere closes the menu.

In the edit form, a click moves to the field clicked.

While psafe uses the mouse, hold `shift` to select text with the terminal as usual.

Workspace tools such as herdr and tmux may keep right clicks for their own pane menu. In herdr, choose **Send right-clicks to pane** in that menu, or run `herdr pane input --current --right-click pane`; setting `right_click_passthrough_modifier = "alt"` in its config sends alt+right clicks to every pane. Every menu item also has a key.

## Editing

In the picker, `ctrl+x` (or `F2`) edits the selected entry and `ctrl+a` adds a new one, placed in the group under the cursor. The form has the title, group, username, password, URL, email and notes.

![The edit form for an entry](screenshots/edit.png)

| Key | Action |
| --- | --- |
| `tab` / `shift+tab`, `↓` / `↑`, `enter` | Next / previous field (`enter` starts a new line in the notes) |
| `ctrl+g` | Generate a 20-character password |
| `ctrl+r` | Show or hide the password |
| `ctrl+s` | Save: the file is written at once |
| `esc` | Cancel; with unsaved changes, press it twice |

Groups nest with dots, as in Password Safe: `Work.Email` is Email inside Work.

psafe writes the database each time you press `ctrl+s`; there is no other save step, and nothing is written when you cancel. If a save fails, the form stays open with the reason, and the file is unchanged.

Saving is careful:

- psafe refuses to save while Password Safe has the database open (its `.plk` lock file), and takes the same lock while it writes.
- It refuses when the file changed since psafe opened it, for example from another computer through Dropbox; quit and open it again.
- It decrypts the file it is about to write and checks it holds exactly the intended content.
- It copies the current file to `~/.local/state/psafe/backups/` (the newest 20 are kept), then writes the new file next to the database and renames it into place, so the database is never half written.
- Changing a password records the time, and adds the old password to the entry's password history when the entry keeps one.
- Entries that are protected in Password Safe, and aliases and shortcuts, are not edited; change them in Password Safe.
- No two entries can share the same group, title and username, the same rule Password Safe follows.

## Command line

```bash
psafe ls [query]               # list entries: Group/Title and username (--json)
psafe show <query>             # show an entry; -r shows the password and notes (--json)
psafe get <query> [field]      # print a field, the password by default (-n: no newline)
psafe cp <query> [field]       # copy a field to the clipboard
psafe groups                   # list groups
psafe gen [-l 20] [-S] [-c]    # generate a password; -S no symbols, -c copy it
psafe lock                     # forget the cached master password
```

A query is a `Group/Title` path, a title, or search terms that match exactly one entry. Here each term must appear as written, in any letter case, in the group, title, username, URL or email; the looser fuzzy matching is kept for the picker, where the result is on screen before anything is copied. When several entries match, psafe lists them and exits with an error. Fields are `password`, `username`, `url`, `email`, `notes`, `title`, `group`, `autotype` and `runcommand`, with the short forms `p`, `u`, `l`, `e` and `n`. Multi-word queries need no quotes: `psafe cp work github u`.

Flags can go anywhere on the line:

- `-f FILE`: the database. Without it, psafe uses `$PSAFE_DB`, then the file Password Safe last opened (`currentfile` in `~/.config/pwsafe/pwsafe.cfg`).
- `-t SECS`: clear the clipboard after this many seconds (default 30, `0` never). The clipboard is cleared only if it still holds the copied text.
- `--cache TIME`, `--no-cache`: see [Master password](#master-password).
- `--password-stdin`: read the master password from stdin.

## Master password

psafe prompts for the master password the first time, then keeps it for 15 minutes after the last use: every command, and every copy in the picker, restarts the 15 minutes. `psafe lock` forgets it at once.

The password is kept in the Linux kernel keyring, in your user keyring under `psafe:<database path>`. The kernel holds it in memory only, never on disk or in swap, deletes it when the time runs out (even if psafe has crashed), and loses it on reboot. Only processes running as you can read it, which matters while it is cached: a program running as you could read it during that time. That program could already read your keystrokes, so the cache mostly adds the 15-minute window.

- `--cache 1h` or `PSAFE_CACHE=1h` changes the time; `--cache off` or `PSAFE_CACHE=off` turns caching off.
- `--no-cache` skips the cache for one command.
- If the cached password no longer opens the database, psafe forgets it and prompts again.

The password can also come from a command, for example the GNOME keyring, or from stdin with `--password-stdin`; neither is cached:

```bash
secret-tool store --label="psafe master password" service psafe
export PSAFE_PASSWORD_CMD='secret-tool lookup service psafe'
```

## Security

- The picker closes itself after the cache time (15 minutes by default) with no key pressed, so an unattended terminal does not keep the database open.
- Passwords and notes stay hidden until you ask for them: `ctrl+r` in the picker, `-r` with `psafe show`.
- Text from the database is shown with control characters replaced, so an entry cannot send escape sequences to the terminal. `psafe get` and `--json` return fields unchanged, for scripts.
- `ctrl+o` opens only `http` and `https` URLs.
- psafe turns off core dumps for itself and does not let other processes attach to it, which keeps the decrypted database out of crash dumps.
- Each save first copies the database to `~/.local/state/psafe/backups/`, keeping the newest 20. The backups are encrypted with the same master password, so remove them if you change it.
- psafe declines to open a file that asks for more than 50 million key-stretching iterations.

## Clipboard

psafe copies with `wl-copy --sensitive` on Wayland, which asks clipboard history tools to skip the entry, and falls back to `xclip` or `xsel` on X11. A small detached process clears the clipboard after the timeout, so quitting psafe right after a copy is fine.

## Development

```bash
go test ./...
go build -o psafe .
```

CI runs `go vet`, the tests with the race detector, `govulncheck` and `golangci-lint` on every push.

To release, rename the `[Unreleased]` section of `CHANGELOG.md` to the version, commit, and push a tag such as `v0.1.0`. The release workflow builds the binaries with GoReleaser and publishes them with that section as the release notes.

`testdata/` holds test databases from gopwsafe: `simple.dat` (password `password`) and `three.dat` (password `three3#;`). The tests write databases and check them with gopwsafe as an independent reader.

`scripts/screenshots.sh` regenerates the screenshots in `screenshots/` from `demo.psafe3`, in a real Ghostty window on Hyprland. It needs ghostty, tmux, grim and Python 3.

## References

- [gopwsafe](https://github.com/tkuhlman/gopwsafe): a Go library for the V3 format, which psafe's tests use to check the files psafe writes. psafe reads and writes the format itself (`psafe3.go`), so that saving keeps every field, including ones gopwsafe does not know. gopwsafe also has a web app (PWA) front end.
- [Password Safe format V3](https://github.com/pwsafe/pwsafe/blob/master/docs/formatV3.txt): the `.psafe3` format psafe reads and writes.
- [Password Safe format V4](https://github.com/pwsafe/pwsafe/blob/master/docs/formatV4.txt): the newer format. psafe does not support it yet.

## License

MIT; see [LICENSE](LICENSE). The test databases in `testdata/` come from [gopwsafe](https://github.com/tkuhlman/gopwsafe), under its ISC license ([testdata/LICENSE.gopwsafe](testdata/LICENSE.gopwsafe)).
