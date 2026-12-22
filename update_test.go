package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAssetName(t *testing.T) {
	for _, c := range []struct{ goos, arch, arm, want string }{
		{"linux", "amd64", "", "psafe-v0.1.0-linux-x86_64"},
		{"linux", "arm64", "", "psafe-v0.1.0-linux-arm64"},
		{"linux", "arm", "7", "psafe-v0.1.0-linux-arm7"},
		{"linux", "riscv64", "", "psafe-v0.1.0-linux-riscv64"},
	} {
		if got := assetName("v0.1.0", c.goos, c.arch, c.arm); got != c.want {
			t.Errorf("%s/%s: got %s, want %s", c.goos, c.arch, got, c.want)
		}
	}
}

func TestDevelopment(t *testing.T) {
	for v, want := range map[string]bool{"dev": true, "": true, "v0.1.0": false, "v0.1.0-3-gabc1234": true} {
		if development(v) != want {
			t.Errorf("development(%q) != %v", v, want)
		}
	}
}

// fakeReleases serves a release with one binary and its checksum.
func fakeReleases(t *testing.T, tag string, bin []byte, badSum bool) {
	t.Helper()
	asset := assetName(tag, runtime.GOOS, runtime.GOARCH, goARM())
	sum := sha256.Sum256(bin)
	if badSum {
		sum[0] ^= 1
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			fmt.Fprintf(w, `{"tag_name":%q}`, tag)
		case "/download/" + tag + "/checksums.txt":
			fmt.Fprintf(w, "%s  %s\n%s  other\n", hex.EncodeToString(sum[:]), asset, strings.Repeat("0", 64))
		case "/download/" + tag + "/" + asset:
			_, _ = w.Write(bin)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	oldL, oldD := updateLatestURL, updateDownloadURL
	updateLatestURL, updateDownloadURL = srv.URL+"/latest", srv.URL+"/download"
	t.Cleanup(func() { updateLatestURL, updateDownloadURL = oldL, oldD })
}

func TestDownloadAndInstall(t *testing.T) {
	bin := []byte("#!/bin/sh\necho new\n")
	fakeReleases(t, "v9.9.9", bin, false)
	exe := filepath.Join(t.TempDir(), "psafe")
	mustWrite(t, exe, []byte("old"))
	_ = os.Chmod(exe, 0o755)
	asset := assetName("v9.9.9", runtime.GOOS, runtime.GOARCH, goARM())
	if err := downloadAndInstall("v9.9.9", asset, exe); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(exe)
	if string(got) != string(bin) {
		t.Errorf("installed %q", got)
	}
	if st, _ := os.Stat(exe); st.Mode().Perm() != 0o755 {
		t.Errorf("mode %v", st.Mode())
	}
	if tag, err := latestRelease(); err != nil || tag != "v9.9.9" {
		t.Errorf("latest: %q %v", tag, err)
	}
}

func TestDownloadRejectsBadChecksum(t *testing.T) {
	fakeReleases(t, "v9.9.9", []byte("new"), true)
	exe := filepath.Join(t.TempDir(), "psafe")
	mustWrite(t, exe, []byte("old"))
	_ = os.Chmod(exe, 0o755)
	err := downloadAndInstall("v9.9.9", assetName("v9.9.9", runtime.GOOS, runtime.GOARCH, goARM()), exe)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("got %v", err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "old" {
		t.Error("executable replaced despite a bad checksum")
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), ".psafe-update-*"))
	if len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}
