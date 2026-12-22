# psafe

Read [Password Safe](https://pwsafe.org/) (`.psafe3`) databases from the terminal, as a command line tool or a fast interactive picker.

psafe is read-only for now: it never writes to the database, so Password Safe and PasswdSafe on Android keep working on the same file.

## Install

```bash
go build -o ~/.local/bin/psafe .
```

## Picker

Run `psafe` with no command, optionally with a search: `psafe github`.

With an empty search, the picker shows the database as a tree of groups, the way Password Safe does: nested groups such as `Work.Email` appear as `Email` inside `Work`, with the number of entries in each. Groups start closed.

Typing searches the database, groups first. Matching is fuzzy and never looks at passwords or notes.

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
| `ctrl+u` / `ctrl+l` | Copy the username / URL |
| `ctrl+o` | Open the URL in the browser |
| `ctrl+r` | Show or hide the password and notes |
| `↑`/`↓`, `ctrl+p`/`ctrl+n`, `page up`/`page down`, `ctrl+b`/`ctrl+f` | Move |
| `esc` | Clear the search, then move up from a top group, then quit |

While searching, `→` and `←` move within the search text instead.

The picker uses the terminal's colors, so it follows the Omarchy theme. To open it in a floating window from a key binding, launch it in a terminal with the `TUI.float` app ID, which Omarchy floats: `xdg-terminal-exec --app-id=TUI.float -e psafe`.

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
- psafe declines to open a file that asks for more than 50 million key-stretching iterations.

## Clipboard

psafe copies with `wl-copy --sensitive` on Wayland, which asks clipboard history tools to skip the entry, and falls back to `xclip` or `xsel` on X11. A small detached process clears the clipboard after the timeout, so quitting psafe right after a copy is fine.

## Development

```bash
go test ./...
go build -o psafe .
```

`testdata/` holds test databases from gopwsafe: `simple.dat` (password `password`) and `three.dat` (password `three3#;`).

## References

- [gopwsafe](https://github.com/tkuhlman/gopwsafe): the Go library psafe uses to read the database. It also writes databases and has a web app (PWA) front end; psafe does not use those parts yet.
- [Password Safe format V3](https://github.com/pwsafe/pwsafe/blob/master/docs/formatV3.txt): the `.psafe3` format psafe reads.
- [Password Safe format V4](https://github.com/pwsafe/pwsafe/blob/master/docs/formatV4.txt): the newer format. psafe does not support it yet.
