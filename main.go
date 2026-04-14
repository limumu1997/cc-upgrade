package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"
)

const bucket = "https://storage.googleapis.com/claude-code-dist-86c565f3-f756-42ad-8dfa-d59b1c096819/claude-code-releases"

var versionRe = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[^\s]+)?$`)

type manifest struct {
	Platforms map[string]struct {
		Checksum string `json:"checksum"`
	} `json:"platforms"`
}

type installer struct {
	client       *http.Client
	channel      string
	versionsDir  string
	linkPath     string
	platformName string
}

func main() {
	var (
		channelFlag = flag.String("channel", "stable", "latest | stable | VERSION")
		baseDirFlag = flag.String("base-dir", filepath.Join(userHomeDir(), ".local", "share", "claude"), "base directory for Claude installations")
		binDirFlag  = flag.String("bin-dir", filepath.Join(userHomeDir(), ".local", "bin"), "directory for the claude symlink")
		timeoutFlag = flag.Duration("timeout", 60*time.Second, "HTTP timeout")
	)
	flag.Parse()

	channel := strings.TrimSpace(*channelFlag)
	if err := validateChannel(channel); err != nil {
		fatal(err)
	}

	versionsDir := filepath.Join(*baseDirFlag, "versions")
	linkPath := filepath.Join(*binDirFlag, "claude")

	inst := &installer{
		client:       &http.Client{Timeout: *timeoutFlag},
		channel:      channel,
		versionsDir:  versionsDir,
		linkPath:     linkPath,
		platformName: detectPlatform(),
	}

	if err := inst.run(); err != nil {
		fatal(err)
	}
}

func (i *installer) run() error {
	if err := os.MkdirAll(i.versionsDir, 0o755); err != nil {
		return fmt.Errorf("create versions dir: %w", err)
	}

	version, err := i.resolveVersion(i.channel)
	if err != nil {
		return err
	}

	manifestURL := fmt.Sprintf("%s/%s/manifest.json", bucket, version)
	mf, err := i.fetchManifest(manifestURL)
	if err != nil {
		return err
	}

	entry, ok := mf.Platforms[i.platformName]
	if !ok || entry.Checksum == "" {
		return fmt.Errorf("platform %q not found in manifest", i.platformName)
	}

	targetPath := filepath.Join(i.versionsDir, version)
	if err := i.downloadAndVerify(version, entry.Checksum, targetPath); err != nil {
		return err
	}

	if err := ensureMode(targetPath, 0o755); err != nil {
		return fmt.Errorf("chmod %s: %w", targetPath, err)
	}

	if err := replaceSymlink(targetPath, i.linkPath); err != nil {
		return fmt.Errorf("update symlink: %w", err)
	}

	fmt.Printf("Installed Claude %s\n", version)
	fmt.Printf("Binary: %s\n", targetPath)
	fmt.Printf("Link:   %s -> %s\n", i.linkPath, targetPath)
	fmt.Printf("URL:    %s/%s/%s/claude\n", bucket, version, i.platformName)
	return nil
}

func validateChannel(v string) error {
	switch v {
	case "latest", "stable":
		return nil
	default:
		if versionRe.MatchString(v) {
			return nil
		}
		return fmt.Errorf("invalid -channel %q, expected latest | stable | VERSION", v)
	}
}

func (i *installer) resolveVersion(channel string) (string, error) {
	switch channel {
	case "latest", "stable":
		url := fmt.Sprintf("%s/%s", bucket, channel)
		body, err := i.fetchText(url)
		if err != nil {
			return "", fmt.Errorf("resolve %s version from %s: %w", channel, url, err)
		}
		version := strings.TrimSpace(body)
		if !versionRe.MatchString(version) {
			return "", fmt.Errorf("invalid version %q returned by %s", version, url)
		}
		return version, nil
	default:
		return channel, nil
	}
}

func (i *installer) fetchManifest(url string) (*manifest, error) {
	body, err := i.fetchBytes(url)
	if err != nil {
		return nil, fmt.Errorf("download manifest %s: %w", url, err)
	}
	var mf manifest
	if err := json.Unmarshal(body, &mf); err != nil {
		return nil, fmt.Errorf("parse manifest %s: %w", url, err)
	}
	return &mf, nil
}

func (i *installer) downloadAndVerify(version, wantChecksum, targetPath string) error {
	url := fmt.Sprintf("%s/%s/%s/claude", bucket, version, i.platformName)
	tmpPath := targetPath + ".tmp"

	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return fmt.Errorf("create target dir: %w", err)
	}

	// If existing file already matches checksum, reuse it.
	if ok, err := fileMatchesSHA256(targetPath, wantChecksum); err == nil && ok {
		return nil
	}

	resp, err := i.client.Get(url)
	if err != nil {
		return fmt.Errorf("download binary %s: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download binary %s: unexpected HTTP %d", url, resp.StatusCode)
	}

	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return fmt.Errorf("create temp file %s: %w", tmpPath, err)
	}

	h := sha256.New()
	mw := io.MultiWriter(f, h)
	_, copyErr := io.Copy(mw, resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write temp file %s: %w", tmpPath, copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp file %s: %w", tmpPath, closeErr)
	}

	gotChecksum := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(gotChecksum, wantChecksum) {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("checksum mismatch for %s: got %s want %s", url, gotChecksum, wantChecksum)
	}

	if err := os.Rename(tmpPath, targetPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("move %s to %s: %w", tmpPath, targetPath, err)
	}
	return nil
}

func (i *installer) fetchText(url string) (string, error) {
	b, err := i.fetchBytes(url)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (i *installer) fetchBytes(url string) ([]byte, error) {
	resp, err := i.client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func detectPlatform() string {
	goos := runtime.GOOS
	goarch := runtime.GOARCH

	var osPart string
	switch goos {
	case "linux":
		osPart = "linux"
	case "darwin":
		osPart = "darwin"
	default:
		fatal(fmt.Errorf("unsupported OS: %s", goos))
	}

	var archPart string
	switch goarch {
	case "amd64":
		archPart = "x64"
	case "arm64":
		archPart = "arm64"
	default:
		fatal(fmt.Errorf("unsupported arch: %s", goarch))
	}

	platform := osPart + "-" + archPart
	if goos == "linux" && isMusl() {
		platform += "-musl"
	}
	return platform
}

func isMusl() bool {
	candidates := []string{
		"/lib/libc.musl-x86_64.so.1",
		"/lib/libc.musl-aarch64.so.1",
		"/usr/lib/libc.musl-x86_64.so.1",
		"/usr/lib/libc.musl-aarch64.so.1",
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}

	// Best-effort libc probe.
	_, err := os.Stat("/etc/alpine-release")
	return err == nil
}

func fileMatchesSHA256(path, want string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false, err
	}
	got := hex.EncodeToString(h.Sum(nil))
	return strings.EqualFold(got, want), nil
}

func ensureMode(path string, mode os.FileMode) error {
	return os.Chmod(path, mode)
}

func replaceSymlink(target, link string) error {
	if existing, err := os.Readlink(link); err == nil && existing == target {
		return nil
	}

	tmpLink := link + ".tmp"
	_ = os.Remove(tmpLink)
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return err
	}
	if err := os.Symlink(target, tmpLink); err != nil {
		return err
	}
	if err := os.Rename(tmpLink, link); err == nil {
		return nil
	}

	// Some filesystems do not replace symlinks atomically with rename.
	_ = os.Remove(link)
	if err := os.Rename(tmpLink, link); err != nil {
		_ = os.Remove(tmpLink)
		return err
	}
	return nil
}

func userHomeDir() string {
	h, err := os.UserHomeDir()
	if err != nil || h == "" {
		fatal(fmt.Errorf("resolve home dir: %w", err))
	}
	return h
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "Error:", err)
	os.Exit(1)
}

// Keep syscall imported on Linux-only builds where some environments strip it from transitive usage.
var _ = syscall.Getpid
