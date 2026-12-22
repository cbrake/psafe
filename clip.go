package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const clearCmd = "__clear-clipboard"

// copyToClipboard puts text on the clipboard, marked sensitive so clipboard
// history tools skip it, and starts a detached process that clears it after
// timeout if it still holds the same text. The clearing outlives psafe, so
// quitting right after a copy is safe.
func copyToClipboard(text string, timeout time.Duration) error {
	if err := clipSet(text); err != nil {
		return err
	}
	if timeout <= 0 {
		return nil
	}
	self, err := os.Executable()
	if err != nil {
		return nil
	}
	// The hash of the text goes to the clearer through a pipe, not its
	// arguments or environment, which other processes can read.
	r, w, err := os.Pipe()
	if err != nil {
		return nil
	}
	sum := sha256.Sum256([]byte(text))
	_, _ = w.WriteString(hex.EncodeToString(sum[:]))
	w.Close()
	cmd := exec.Command(self, clearCmd, strconv.Itoa(int(timeout.Seconds())))
	cmd.Stdin = r
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err == nil {
		_ = cmd.Process.Release()
	}
	r.Close()
	return nil
}

// runClipboardClearer is the detached process started by copyToClipboard.
func runClipboardClearer(args []string) {
	secs := 30
	if len(args) > 0 {
		if n, err := strconv.Atoi(args[0]); err == nil {
			secs = n
		}
	}
	in, _ := io.ReadAll(io.LimitReader(os.Stdin, 2*sha256.Size))
	want := string(in)
	if len(want) != 2*sha256.Size {
		return
	}
	time.Sleep(time.Duration(secs) * time.Second)
	cur, err := clipGet()
	if err != nil {
		return
	}
	sum := sha256.Sum256([]byte(cur))
	if hex.EncodeToString(sum[:]) == want {
		_ = clipClear()
	}
}

func wayland() bool { return os.Getenv("WAYLAND_DISPLAY") != "" }

func clipSet(text string) error {
	var cmd *exec.Cmd
	switch {
	case wayland():
		// --sensitive asks clipboard history tools to skip the entry.
		args := []string{}
		if wlCopySupportsSensitive() {
			args = append(args, "--sensitive")
		}
		cmd = exec.Command("wl-copy", args...)
	case have("xclip"):
		cmd = exec.Command("xclip", "-selection", "clipboard")
	case have("xsel"):
		cmd = exec.Command("xsel", "--clipboard", "--input")
	default:
		return errors.New("no clipboard tool found (wl-copy, xclip or xsel)")
	}
	// The tool forks a process that keeps serving the clipboard. Its output
	// must not be a pipe back to psafe, or the copy is lost when psafe stops
	// reading.
	cmd.Stdin = strings.NewReader(text)
	cmd.Stdout, cmd.Stderr = nil, nil
	return cmd.Run()
}

func wlCopySupportsSensitive() bool {
	out, _ := exec.Command("wl-copy", "--help").CombinedOutput()
	return strings.Contains(string(out), "--sensitive")
}

func clipGet() (string, error) {
	var out []byte
	var err error
	switch {
	case wayland():
		out, err = exec.Command("wl-paste", "--no-newline").Output()
	case have("xclip"):
		out, err = exec.Command("xclip", "-selection", "clipboard", "-o").Output()
	default:
		out, err = exec.Command("xsel", "--clipboard", "--output").Output()
	}
	return string(out), err
}

func clipClear() error {
	switch {
	case wayland():
		return exec.Command("wl-copy", "--clear").Run()
	case have("xclip"):
		cmd := exec.Command("xclip", "-selection", "clipboard")
		cmd.Stdin = strings.NewReader("")
		return cmd.Run()
	default:
		return exec.Command("xsel", "--clipboard", "--delete").Run()
	}
}

func have(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// webURL returns the http or https URL an entry's URL field names. Other
// schemes are refused: the field comes from the database, and xdg-open
// would hand a file:// or application URL to whatever program handles it.
func webURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("entry has no URL")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("URL is not an http or https address")
	}
	return u.String(), nil
}

// openURL opens a web URL in the default browser, detached from the
// terminal.
func openURL(raw string) error {
	url, err := webURL(raw)
	if err != nil {
		return err
	}
	cmd := exec.Command("xdg-open", url)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
