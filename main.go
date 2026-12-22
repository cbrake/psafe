// Command psafe reads Password Safe (.psafe3) databases from the terminal,
// as a command line tool or an interactive picker.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

var version = "dev"

const usage = `psafe: use Password Safe (.psafe3) databases from the terminal

Usage:
  psafe [flags] [query]              open the picker, optionally pre-filtered
  psafe [flags] FILE [query]         open the picker on FILE
  psafe ls [flags] [query]           list entries as Group/Title and username
  psafe show [flags] <query>         show an entry (password and notes hidden
                                     unless -r)
  psafe get [flags] <query> [field]  print one field, password by default
  psafe cp [flags] <query> [field]   copy one field to the clipboard
  psafe groups [flags]               list groups
  psafe gen [-l 20] [-S] [-c]        generate a password
  psafe lock [flags]                 forget the cached master password
  psafe update [--check]             install the latest release from GitHub
  psafe version

A query is a Group/Title path, a title, or search terms that match one
entry. Fields: password, username, url, email, notes, title, group,
autotype, runcommand (short forms: p, u, l, e, n).

Flags (accepted before or after the command):
  -f, --file FILE        database; default $PSAFE_DB, then the file
                         Password Safe last opened
  --password-stdin       read the master password from stdin
  -t, --timeout SECS     clear the clipboard after SECS (default 30, 0 = never)
  --cache TIME           keep the master password for TIME after the last
                         use (default 15m, or $PSAFE_CACHE; "off" disables)
  --no-cache             do not use or store a cached master password

After you type the master password, psafe keeps it in the kernel keyring
(memory only, readable only by your user) and forgets it 15 minutes after
the last use; every use restarts the 15 minutes. psafe lock forgets it now.
The master password can also come from $PSAFE_PASSWORD_CMD, for example
  PSAFE_PASSWORD_CMD='secret-tool lookup service psafe'
or from stdin with --password-stdin; neither is cached.

Picker search: "work/em/gm" searches for gm in Work's group starting with
"em"; "work/" lists Work; a leading "/" starts from the top even when a
group is pinned.

Picker keys:
  type to search     up/down, ctrl+p/ctrl+n  move
  ctrl+b/ctrl+f, page up/down  move a page
  right/left  open/close a group (when not searching)
  enter    copy password (the picker stays open); on a group, open or close it
  ctrl+t   put the group at the top of the tree (esc moves back up)
  ctrl+e   expand all, or collapse all when already expanded: the selected
           group, else the top group, else everything
  ctrl+y   copy password                  ctrl+u  copy username
  ctrl+l   copy URL                       ctrl+o  open URL in the browser
  ctrl+r   show or hide password, notes   esc     clear search, go up, or quit
  ctrl+x   edit the selected entry        ctrl+a  add an entry (ctrl+s saves)
  mouse    wheel moves, click selects or opens a group, double click copies
           right click opens a menu of actions for the row

The picker closes itself after the cache time with no key pressed.
`

type options struct {
	file          string
	passwordStdin bool
	timeout       int
	reveal        bool
	json          bool
	noNewline     bool
	length        int
	noSymbols     bool
	copy          bool
	cache         string
	noCache       bool
}

func (o *options) register(fs *flag.FlagSet, cmd string) {
	fs.StringVar(&o.file, "f", o.file, "")
	fs.StringVar(&o.file, "file", o.file, "")
	fs.BoolVar(&o.passwordStdin, "password-stdin", o.passwordStdin, "")
	fs.IntVar(&o.timeout, "t", o.timeout, "")
	fs.IntVar(&o.timeout, "timeout", o.timeout, "")
	fs.StringVar(&o.cache, "cache", o.cache, "")
	fs.BoolVar(&o.noCache, "no-cache", o.noCache, "")
	switch cmd {
	case "show":
		fs.BoolVar(&o.reveal, "r", false, "")
		fs.BoolVar(&o.reveal, "reveal", false, "")
		fs.BoolVar(&o.json, "json", false, "")
	case "ls":
		fs.BoolVar(&o.json, "json", false, "")
	case "get":
		fs.BoolVar(&o.noNewline, "n", false, "")
	case "gen":
		fs.IntVar(&o.length, "l", 20, "")
		fs.IntVar(&o.length, "length", 20, "")
		fs.BoolVar(&o.noSymbols, "S", false, "")
		fs.BoolVar(&o.noSymbols, "no-symbols", false, "")
		fs.BoolVar(&o.copy, "c", false, "")
		fs.BoolVar(&o.copy, "copy", false, "")
	}
}

// parse parses flags that may appear anywhere among the arguments.
func (o *options) parse(cmd string, args []string) ([]string, error) {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	o.register(fs, cmd)
	var rest []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return rest, nil
		}
		if args[0] == "--" {
			return append(rest, args[1:]...), nil
		}
		rest = append(rest, args[0])
		args = args[1:]
	}
}

var commands = map[string]bool{"ls": true, "list": true, "show": true, "get": true, "cp": true, "copy": true, "groups": true, "gen": true, "lock": true, "update": true, "version": true, "help": true, "tui": true}

// harden keeps the decrypted database out of core dumps and stops other
// processes of the same user from attaching to psafe or reading its memory.
func harden() {
	_ = unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0)
	_ = unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{})
}

func main() {
	harden()
	args := os.Args[1:]
	if len(args) > 0 && args[0] == clearCmd {
		runClipboardClearer(args[1:])
		return
	}
	if err := run(args); err != nil {
		fmt.Fprintln(os.Stderr, "psafe:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cmd := "tui"
	takesValue := map[string]bool{"--cache": true, "-cache": true, "-f": true, "--file": true, "-file": true, "-t": true, "--timeout": true, "-timeout": true, "-l": true, "--length": true, "-length": true}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if strings.HasPrefix(a, "-") {
			if takesValue[a] {
				i++
			}
			continue
		}
		if commands[a] {
			cmd = a
			args = append(args[:i:i], args[i+1:]...)
		}
		break
	}
	switch cmd {
	case "help":
		fmt.Print(usage)
		return nil
	case "version":
		fmt.Println("psafe", version)
		return nil
	case "update":
		check := false
		for _, a := range args {
			switch a {
			case "--check", "-check", "-n":
				check = true
			default:
				return fmt.Errorf("update: unknown argument %q (see psafe help)", a)
			}
		}
		return runUpdate(check)
	}

	o := &options{timeout: 30}
	rest, err := o.parse(cmd, args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Print(usage)
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w (see psafe help)", err)
	}
	// "psafe FILE [query]" opens FILE, as -f does.
	if cmd == "tui" && o.file == "" && len(rest) > 0 && isDatabase(rest[0]) {
		o.file, rest = rest[0], rest[1:]
	}
	timeout := time.Duration(o.timeout) * time.Second

	if cmd == "gen" {
		pw, err := generatePassword(o.length, !o.noSymbols)
		if err != nil {
			return err
		}
		if o.copy {
			if err := copyToClipboard(pw, timeout); err != nil {
				return err
			}
			fmt.Fprintln(os.Stderr, "Copied a new password to the clipboard.")
			return nil
		}
		fmt.Println(pw)
		return nil
	}

	if cmd == "lock" {
		path, err := dbPath(o)
		if err != nil {
			return err
		}
		if cacheDrop(path) {
			fmt.Fprintln(os.Stderr, "Forgot the cached master password.")
		} else {
			fmt.Fprintln(os.Stderr, "No cached master password.")
		}
		return nil
	}

	db, err := load(o)
	if err != nil {
		return err
	}

	switch cmd {
	case "tui":
		idle := db.CacheFor
		if idle <= 0 {
			if idle, err = cacheTimeout(o.cache); err != nil || idle <= 0 {
				idle = defaultCache
			}
		}
		return runTUI(db, strings.Join(rest, " "), timeout, idle)
	case "ls", "list":
		return cmdList(db, strings.Join(rest, " "), o.json)
	case "groups":
		return cmdGroups(db)
	}

	if len(rest) == 0 {
		return fmt.Errorf("%s needs a query (see psafe help)", cmd)
	}
	// The last argument names a field when it is one; otherwise every
	// argument is part of the query, so multi-word queries need no quotes.
	query, field := strings.Join(rest, " "), "password"
	if last := rest[len(rest)-1]; cmd != "show" && len(rest) > 1 && isField(last) {
		field = canonicalField(last)
		query = strings.Join(rest[:len(rest)-1], " ")
	}
	e, err := db.Resolve(query)
	if err != nil {
		return err
	}

	switch cmd {
	case "show":
		return cmdShow(e, o.reveal, o.json)
	case "get":
		v, err := e.Field(field)
		if err != nil {
			return err
		}
		fmt.Print(v)
		if !o.noNewline && !strings.HasSuffix(v, "\n") {
			fmt.Println()
		}
		return nil
	default: // cp, copy
		v, err := e.Field(field)
		if err != nil {
			return err
		}
		if v == "" {
			return fmt.Errorf("%s has no %s", printable(e.Path()), field)
		}
		if err := copyToClipboard(v, timeout); err != nil {
			return err
		}
		msg := fmt.Sprintf("Copied %s of %s", field, printable(e.Path()))
		if timeout > 0 {
			msg += fmt.Sprintf("; clearing in %ds", o.timeout)
		}
		fmt.Fprintln(os.Stderr, msg+".")
		return nil
	}
}

func dbPath(o *options) (string, error) {
	if o.file != "" {
		return o.file, nil
	}
	return defaultDBPath()
}

// load opens the database: with a password from stdin, the kernel keyring
// cache, $PSAFE_PASSWORD_CMD, or a prompt, in that order. A typed password
// is cached after it opens the database.
func load(o *options) (*DB, error) {
	path, err := dbPath(o)
	if err != nil {
		return nil, err
	}
	cache, err := cacheTimeout(o.cache)
	if err != nil {
		return nil, err
	}
	if o.noCache || o.passwordStdin {
		cache = 0
	}
	if cache > 0 {
		if pw, ok := cacheGet(path, cache); ok {
			db, err := openDB(path, pw)
			if err == nil {
				db.CacheFor = cache
				return db, nil
			}
			// The password changed, or the file was replaced.
			cacheDrop(path)
		}
	}
	prompted := !o.passwordStdin && os.Getenv("PSAFE_PASSWORD_CMD") == ""
	pw, err := readPassword(path, o.passwordStdin)
	if err != nil {
		return nil, err
	}
	db, err := openDB(path, pw)
	if err != nil {
		return nil, err
	}
	if prompted && cachePut(path, pw, cache) {
		db.CacheFor = cache
	}
	return db, nil
}

func cmdList(db *DB, query string, asJSON bool) error {
	entries := db.Filter(query)
	if asJSON {
		type item struct {
			Path, Group, Title, Username, URL string
		}
		out := make([]item, len(entries))
		for i, e := range entries {
			out[i] = item{e.Path(), e.Rec.Group, e.Rec.Title, e.Rec.Username, e.Rec.URL}
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		return enc.Encode(out)
	}
	w := 0
	for _, e := range entries {
		w = max(w, len(e.Path()))
	}
	w = min(w, 60)
	for _, e := range entries {
		if e.Rec.Username == "" {
			fmt.Println(printable(e.Path()))
			continue
		}
		fmt.Printf("%-*s  %s\n", w, printable(e.Path()), printable(e.Rec.Username))
	}
	return nil
}

func cmdGroups(db *DB) error {
	seen := map[string]bool{}
	for _, e := range db.Entries {
		if g := e.Rec.Group; g != "" && !seen[g] {
			seen[g] = true
			fmt.Println(printable(g))
		}
	}
	return nil
}

// cmdShow prints an entry. The password and the notes, which often hold
// recovery codes and other secrets, are hidden unless reveal is set.
func cmdShow(e Entry, reveal, asJSON bool) error {
	const hidden = "********"
	secret := func(f string) bool { return !reveal && (f == "password" || f == "notes") }
	if asJSON {
		m := map[string]string{"path": e.Path()}
		for _, f := range fields {
			v, _ := e.Field(f)
			if v != "" && secret(f) {
				v = hidden
			}
			if v != "" {
				m[f] = v
			}
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		return enc.Encode(m)
	}
	fmt.Println(printable(e.Path()))
	for _, f := range fields {
		if f == "title" || f == "group" {
			continue
		}
		v, _ := e.Field(f)
		if v == "" {
			continue
		}
		if secret(f) {
			v = hidden
		} else if f == "notes" {
			fmt.Println("  notes:")
			for _, l := range strings.Split(strings.TrimRight(v, "\n"), "\n") {
				fmt.Println("    " + printable(l))
			}
			continue
		}
		fmt.Printf("  %-9s %s\n", f+":", printable(v))
	}
	if !e.Rec.ModTime.IsZero() {
		fmt.Printf("  %-9s %s\n", "modified:", e.Rec.ModTime.Format("2006-01-02"))
	}
	return nil
}

// isDatabase reports whether arg names a file that is a Password Safe V3
// database.
func isDatabase(arg string) bool {
	st, err := os.Stat(arg)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(arg)
	if err != nil {
		return false
	}
	defer f.Close()
	var tag [4]byte
	_, err = io.ReadFull(f, tag[:])
	return err == nil && string(tag[:]) == "PWS3"
}
