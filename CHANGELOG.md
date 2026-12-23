# Changelog

Each release's section here becomes its notes on GitHub. Before tagging, rename `[Unreleased]` to the version, such as `[0.1.0] - 2026-12-22`.

## [Unreleased]

## [0.1.2] - 2026-12-23

- **One click opens a group:** clicking a closed group selects and opens it.

## [0.1.1] - 2026-12-23

- **[psafe] at the top left:** the picker and the edit form show the name in the logo's color.
- **Enter opens one level:** opening a group shows the groups inside it closed, so a large group stays easy to scan.

## [0.1.0] - 2026-12-22

- **Search and copy from the terminal:** a picker shows the database as a tree of groups, with fuzzy search, group paths such as `work/em/gm`, and one-key copying of the password, username or URL. The clipboard is cleared after 30 seconds.
- **Command line:** `ls`, `show`, `get`, `cp`, `groups` and `gen` work in scripts and shells.
- **Edit and add entries:** change passwords, notes and other fields, or add entries, in the picker. Saving keeps every other field as it was, does not save while Password Safe has the database open, and backs up the previous file.
- **Master password kept for 15 minutes:** the password stays in the kernel keyring, in memory only, until 15 minutes after the last use.
- **Mouse support:** click, scroll, double-click to copy, and right-click for a menu of actions.
- **Open any database by name:** `psafe other.psafe3` opens it in the picker.
- **Updates from GitHub:** `psafe update` installs the latest release.
