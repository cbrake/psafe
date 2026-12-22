package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"
)

// Where releases are published: the download URL serves the assets built by
// .goreleaser.yml. These are variables so tests can point at a local server.
var (
	updateLatestURL   = "https://api.github.com/repos/cbrake/psafe/releases/latest"
	updateDownloadURL = "https://github.com/cbrake/psafe/releases/download"
)

// updateChecksums is the checksum file published with every release, named
// in the checksum section of .goreleaser.yml.
const updateChecksums = "checksums.txt"

var errNotFound = errors.New("not found")

var updateHTTP = &http.Client{Timeout: 5 * time.Minute}

// runUpdate replaces the running executable with the latest release
// published on GitHub. With check set, it reports what is available and
// installs nothing.
func runUpdate(check bool) error {
	tag, err := latestRelease()
	if err != nil {
		return fmt.Errorf("checking for updates: %w", err)
	}
	switch {
	case development(version):
		fmt.Printf("Running a development build (%s); the latest release is %s.\n", version, tag)
	case strings.TrimPrefix(version, "v") == strings.TrimPrefix(tag, "v"):
		fmt.Printf("psafe %s is the latest release.\n", tag)
		return nil
	default:
		fmt.Printf("Updating psafe from %s to %s.\n", version, tag)
	}
	if check {
		return nil
	}
	execPath, err := executablePath()
	if err != nil {
		return err
	}
	if err := downloadAndInstall(tag, assetName(tag, runtime.GOOS, runtime.GOARCH, goARM()), execPath); err != nil {
		return err
	}
	fmt.Printf("Installed psafe %s at %s.\n", tag, execPath)
	return nil
}

// development reports whether the running binary was built from a working
// tree rather than from a release. Releases are stamped with their tag;
// builds stamped with git describe add a commit count and hash after it.
func development(v string) bool {
	return v == "" || v == "dev" || strings.Contains(v, "-g")
}

// latestRelease returns the tag of the newest release, leaving out drafts
// and pre-releases.
func latestRelease() (string, error) {
	resp, err := httpGet(updateLatestURL)
	if errors.Is(err, errNotFound) {
		return "", errors.New("no release has been published yet")
	}
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var rel struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return "", fmt.Errorf("reading the release information: %w", err)
	}
	if rel.TagName == "" {
		return "", errors.New("no release found")
	}
	return rel.TagName, nil
}

// assetName returns the release asset for a platform, matching the archive
// name_template in .goreleaser.yml.
func assetName(tag, goos, goarch, goarm string) string {
	switch goarch {
	case "amd64":
		goarch = "x86_64"
	case "arm":
		goarch += goarm
	}
	return fmt.Sprintf("psafe-%s-%s-%s", tag, goos, goarch)
}

// goARM returns the ARM version the running binary was built for, from its
// build information.
func goARM() string {
	if runtime.GOARCH != "arm" {
		return ""
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "GOARM" {
				v, _, _ := strings.Cut(s.Value, ",")
				return v
			}
		}
	}
	return "7"
}

// executablePath returns the running executable with symlinks resolved, so
// an update replaces the binary rather than a link to it.
func executablePath() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("finding the running executable: %w", err)
	}
	p, err = filepath.EvalSymlinks(p)
	if err != nil {
		return "", fmt.Errorf("resolving %s: %w", p, err)
	}
	return p, nil
}

// downloadAndInstall fetches a release asset, checks it against the
// published checksum, and renames it over execPath.
func downloadAndInstall(tag, asset, execPath string) error {
	sum, err := releaseChecksum(tag, asset)
	if err != nil {
		return err
	}
	u := fmt.Sprintf("%s/%s/%s", updateDownloadURL, tag, asset)
	fmt.Println("Downloading", u)
	resp, err := httpGet(u)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// The download goes next to the executable, so the rename stays on one
	// filesystem.
	tmp, err := os.CreateTemp(filepath.Dir(execPath), ".psafe-update-*")
	if err != nil {
		return fmt.Errorf("cannot write next to %s: %w", execPath, err)
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, h), resp.Body); err != nil {
		tmp.Close()
		return fmt.Errorf("downloading %s: %w", asset, err)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != sum {
		return fmt.Errorf("checksum mismatch for %s: expected %s, downloaded %s", asset, sum, got)
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), execPath); err != nil {
		return fmt.Errorf("installing %s: %w", execPath, err)
	}
	return nil
}

// releaseChecksum returns the SHA-256 sum published for a release asset.
func releaseChecksum(tag, asset string) (string, error) {
	resp, err := httpGet(fmt.Sprintf("%s/%s/%s", updateDownloadURL, tag, updateChecksums))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	return parseChecksums(resp.Body, asset)
}

// parseChecksums finds an asset's sum in a checksums file, which has one
// "<sum>  <asset>" line per asset.
func parseChecksums(r io.Reader, asset string) (string, error) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && f[1] == asset {
			return f[0], nil
		}
	}
	if err := sc.Err(); err != nil {
		return "", fmt.Errorf("reading %s: %w", updateChecksums, err)
	}
	return "", fmt.Errorf("no release build for this machine (%s)", asset)
}

func httpGet(url string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "psafe/"+version)
	resp, err := updateHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching %s: %w", url, err)
	}
	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		return nil, fmt.Errorf("fetching %s: %w", url, errNotFound)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("fetching %s: %s", url, resp.Status)
	}
	return resp, nil
}
