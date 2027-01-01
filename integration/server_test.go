//go:build integration

package integration

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const (
	downloadURL = "https://github.com/navidrome/navidrome/releases/download/v%s/navidrome_%s_%s.tar.gz"
	cacheName   = "navidrome-artist-radio-integration"
	logTail     = 60
)

// checksums pins the SHA-256 of each release archive, keyed by version and platform.
var checksums = map[string]map[string]string{
	"0.65.0": {
		"darwin_arm64": "f3a4adaa00c983876dff05eca9565a2cf603d067a80d8d5f01fe96af269c8243",
		"linux_amd64":  "27a0509daa301c42a8e2b72acbec5152ac549b53f34f882eb48354c68ee7a3e8",
		"linux_arm64":  "3f2a9348b882eff50c8317cbcf297793700e8a98a1a0d8b31473453c3db19dbb",
	},
	"0.66.0": {
		"darwin_arm64": "9b33af9570ada5767eb4f020f6bb1fec7bbda3c0c4970cc568463de0b558b304",
		"linux_amd64":  "97e01f314a3539e3a9d6d5872180a41a51aa1de027aa9ba336fb7bedd0a9d916",
		"linux_arm64":  "d22225d6ecc7d2783cb00c827d8d4a302b71602beb8df1209b2339ad3f18905e",
	},
}

// running holds the servers started here, so that an interrupt can stop them.
var running sync.Map

func TestMain(m *testing.M) {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-signals
		running.Range(func(p, _ any) bool {
			_ = p.(*os.Process).Kill()
			return true
		})
		os.Exit(1)
	}()
	os.Exit(m.Run())
}

// archive returns the release archive for this platform, downloading it into the user cache
// directory if needed. The checksum is verified on every run.
func archive(version string) ([]byte, error) {
	platform := runtime.GOOS + "_" + runtime.GOARCH
	want, ok := checksums[version][platform]
	if !ok {
		return nil, fmt.Errorf("no pinned Navidrome %s build for %s", version, platform)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(cache, cacheName, want+".tar.gz")
	matches := func(b []byte) bool {
		sum := sha256.Sum256(b)
		return hex.EncodeToString(sum[:]) == want
	}
	if b, err := os.ReadFile(path); err == nil && matches(b) {
		return b, nil
	}

	client := &http.Client{Timeout: 5 * time.Minute}
	res, err := client.Get(fmt.Sprintf(downloadURL, version, version, platform))
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("downloading Navidrome %s: %s", version, res.Status)
	}
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if !matches(b) {
		return nil, fmt.Errorf("checksum mismatch for Navidrome %s %s", version, platform)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	// Write beside the final name and rename, so a broken run leaves no half file.
	tmp, err := os.CreateTemp(filepath.Dir(path), "download-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return nil, err
	}
	return b, os.Rename(tmp.Name(), path)
}

// extractBinary writes the navidrome executable from a release archive into dir.
func extractBinary(archive []byte, dir string) (string, error) {
	zr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return "", err
	}
	tr := tar.NewReader(zr)
	for {
		header, err := tr.Next()
		if err != nil {
			return "", fmt.Errorf("no navidrome executable in the archive: %w", err)
		}
		if header.Name != "navidrome" || header.Typeflag != tar.TypeReg {
			continue
		}
		path := filepath.Join(dir, "navidrome")
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
		if err != nil {
			return "", err
		}
		_, err = io.Copy(f, tr)
		return path, errors.Join(err, f.Close())
	}
}

// server is one running Navidrome with its own data, music and plugins folders.
type server struct {
	url     string
	music   string
	logPath string
}

// startServer runs Navidrome on a free loopback port with the library already on disk and the
// packaged plugins in its plugins folder. It is stopped when the test ends.
func startServer(t *testing.T, binary, agents string, songs []track) *server {
	t.Helper()
	dir := t.TempDir()
	s := &server{music: filepath.Join(dir, "music"), logPath: filepath.Join(dir, "server.log")}
	plugins := filepath.Join(dir, "plugins")
	for _, d := range []string{s.music, plugins, filepath.Join(dir, "data"), filepath.Join(dir, "cache")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeLibrary(t, s.music, songs)
	for name, source := range map[string]string{
		"artist-radio.ndp": filepath.Join("..", "artist-radio.ndp"),
		"fakeagent.ndp":    filepath.Join("fakeagent", "fakeagent.ndp"),
	} {
		b, err := os.ReadFile(source)
		if err != nil {
			t.Fatalf("plugin package missing, run \"make integration\": %v", err)
		}
		if err := os.WriteFile(filepath.Join(plugins, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	s.url = fmt.Sprintf("http://127.0.0.1:%d", port)

	logFile, err := os.Create(s.logPath)
	if err != nil {
		t.Fatal(err)
	}
	// Stop the server shortly before the test binary would time out, so it is never orphaned.
	ctx, cancel := context.WithCancel(context.Background())
	if deadline, ok := t.Deadline(); ok {
		ctx, cancel = context.WithDeadline(context.Background(), deadline.Add(-5*time.Second))
	}
	cmd := exec.CommandContext(ctx, binary)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = logFile, logFile
	// Only these variables reach the server, so no local settings leak in. The dead proxy
	// blocks any request to the outside world that the options below do not turn off.
	cmd.Env = []string{
		"HOME=" + dir,
		"TMPDIR=" + dir,
		"HTTP_PROXY=http://127.0.0.1:1",
		"HTTPS_PROXY=http://127.0.0.1:1",
		"NO_PROXY=127.0.0.1,localhost",
		"ND_ADDRESS=127.0.0.1",
		fmt.Sprintf("ND_PORT=%d", port),
		"ND_MUSICFOLDER=" + s.music,
		"ND_DATAFOLDER=" + filepath.Join(dir, "data"),
		"ND_CACHEFOLDER=" + filepath.Join(dir, "cache"),
		"ND_PLUGINS_ENABLED=true",
		"ND_PLUGINS_FOLDER=" + plugins,
		"ND_AGENTS=" + agents,
		"ND_LOGLEVEL=debug", // the plugin logs what it built at this level
		"ND_AUTHREQUESTLIMIT=0",
		"ND_ENABLEINSIGHTSCOLLECTOR=false",
		"ND_ENABLEGRAVATAR=false",
		"ND_LASTFM_ENABLED=false",
		"ND_DEEZER_ENABLED=false",
		"ND_LISTENBRAINZ_ENABLED=false",
		"ND_SCANNER_SCHEDULE=0",
	}
	if err := cmd.Start(); err != nil {
		cancel()
		logFile.Close()
		t.Fatal(err)
	}
	running.Store(cmd.Process, true)
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	t.Cleanup(func() {
		if t.Failed() { // before stopping, so that shutdown messages do not crowd out the tail
			t.Logf("last %d lines of the server log:\n%s", logTail, s.tail(logTail))
		}
		_ = cmd.Process.Signal(os.Interrupt)
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-exited
		}
		running.Delete(cmd.Process)
		cancel()
		logFile.Close()
	})

	poll(t, "server to answer", func() (bool, error) {
		select {
		case <-exited:
			t.Fatalf("Navidrome exited during start:\n%s", s.tail(logTail))
		default:
		}
		res, err := http.Get(s.url + "/ping")
		if err != nil {
			return false, err
		}
		res.Body.Close()
		return res.StatusCode == http.StatusOK, nil
	})
	return s
}

func (s *server) log() string {
	b, _ := os.ReadFile(s.logPath)
	return string(b)
}

// logged counts the log lines that contain text.
func (s *server) logged(text string) int {
	return strings.Count(s.log(), text)
}

func (s *server) tail(n int) string {
	lines := strings.Split(strings.TrimRight(s.log(), "\n"), "\n")
	return strings.Join(lines[max(len(lines)-n, 0):], "\n")
}

// poll calls ready until it reports success, and fails the test after a minute.
func poll(t *testing.T, what string, ready func() (bool, error)) {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for {
		ok, err := ready()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for the %s: %v", what, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
