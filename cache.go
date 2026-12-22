package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// The master password is cached in the Linux kernel keyring, in your user
// keyring, under "psafe:<database path>". The kernel keeps it in memory
// only (never on disk or in swap) and deletes it when its timeout expires;
// each use of psafe restarts the timeout. Only processes running as you can
// read it. `psafe lock` deletes it at once.

const defaultCache = 15 * time.Minute

// Key permissions (linux/keyctl.h): full access for possessors, and view,
// read, search and set-attribute for the owning user, so every terminal of
// the same user can use the cached password.
const (
	keyPosAll     = 0x3f000000
	keyUsrView    = 0x00010000
	keyUsrRead    = 0x00020000
	keyUsrSearch  = 0x00080000
	keyUsrSetattr = 0x00200000
)

// cacheTimeout returns how long to cache the password, from the --cache
// flag or $PSAFE_CACHE ("15m", "1h", "0" or "off" to disable).
func cacheTimeout(flag string) (time.Duration, error) {
	v := flag
	if v == "" {
		v = os.Getenv("PSAFE_CACHE")
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "":
		return defaultCache, nil
	case "0", "off", "no", "false":
		return 0, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("invalid cache time %q (use e.g. 15m, 1h, or off)", v)
	}
	return d, nil
}

func cacheKeyName(dbPath string) string {
	p, err := filepath.Abs(dbPath)
	if err == nil {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			p = r
		}
	}
	return "psafe:" + p
}

func cacheFind(dbPath string) (int, bool) {
	id, err := unix.KeyctlSearch(unix.KEY_SPEC_USER_KEYRING, "user", cacheKeyName(dbPath), 0)
	return id, err == nil
}

// cacheGet returns the cached password for a database, restarting its
// timeout.
func cacheGet(dbPath string, timeout time.Duration) (string, bool) {
	id, ok := cacheFind(dbPath)
	if !ok {
		return "", false
	}
	n, err := unix.KeyctlBuffer(unix.KEYCTL_READ, id, nil, 0)
	if err != nil || n <= 0 {
		return "", false
	}
	buf := make([]byte, n)
	// The key can change between the two reads; a larger size than the
	// buffer means it did.
	if n, err = unix.KeyctlBuffer(unix.KEYCTL_READ, id, buf, 0); err != nil || n > len(buf) {
		return "", false
	}
	pw := string(buf[:n])
	clear(buf)
	cacheTouchID(id, timeout)
	return pw, true
}

// cachePut stores the password with the given timeout and reports whether
// it is cached. Without a keyring, psafe just prompts every time. The
// timeout is set before the permissions are widened, and a key that cannot
// be given a timeout is deleted, so the password is never cached without
// an expiry.
func cachePut(dbPath, pw string, timeout time.Duration) bool {
	if timeout <= 0 {
		return false
	}
	id, err := unix.AddKey("user", cacheKeyName(dbPath), []byte(pw), unix.KEY_SPEC_USER_KEYRING)
	if err != nil {
		return false
	}
	if !cacheTouchID(id, timeout) {
		return false
	}
	// If this fails the key keeps the kernel's narrower default
	// permissions, which only costs an extra prompt in other sessions.
	_ = unix.KeyctlSetperm(id, keyPosAll|keyUsrView|keyUsrRead|keyUsrSearch|keyUsrSetattr)
	return true
}

// cacheTouch restarts the timeout of a database's cached password.
func cacheTouch(dbPath string, timeout time.Duration) {
	if id, ok := cacheFind(dbPath); ok && timeout > 0 {
		cacheTouchID(id, timeout)
	}
}

// cacheTouchID restarts the timeout of a key. If the timeout cannot be set
// the key is deleted, so it never outlives its expiry.
func cacheTouchID(id int, timeout time.Duration) bool {
	secs := max(int(timeout.Seconds()), 1)
	if _, err := unix.KeyctlInt(unix.KEYCTL_SET_TIMEOUT, id, secs, 0, 0); err != nil {
		cacheDropID(id)
		return false
	}
	return true
}

// cacheDrop deletes the cached password for a database, if there is one.
func cacheDrop(dbPath string) bool {
	id, ok := cacheFind(dbPath)
	if !ok {
		return false
	}
	cacheDropID(id)
	return true
}

func cacheDropID(id int) {
	if _, err := unix.KeyctlInt(unix.KEYCTL_INVALIDATE, id, 0, 0, 0); err != nil {
		_, _ = unix.KeyctlInt(unix.KEYCTL_REVOKE, id, 0, 0, 0)
	}
}
