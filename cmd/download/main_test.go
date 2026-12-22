package main

import (
	"bytes"
	"context"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testArchive = ".cache/downloads/fixture/source.tar.gz"
	releaseURL  = "https://example.invalid/source.tar.gz"
	branchPath  = "/archive/refs/heads/"
	branchURL   = "https://example.invalid" + branchPath + "main.tar.gz"
	source      = "complete source"
	request     = "request\n"
	fakeCurl    = `#!/bin/sh
set -eu
while [ "$1" != --output ]; do
  if [ "$1" = --max-time ]; then printf '%s\n' "$2" > max-time; shift; fi
  shift
done
shift
result=${DOWNLOAD_TEST_RESULT:-success}
if [ "$result" = empty-first ] && [ ! -f requests ]; then result=empty; fi
echo request >> requests
printf partial > "$1"
if [ "${DOWNLOAD_TEST_HOLD:-}" = 1 ]; then
  : > started
  read -r release < proceed
fi
case "$result" in
  failure) exit 22 ;;
  empty) : > "$1" ;;
  *) printf '%s' "${DOWNLOAD_TEST_CONTENT:-complete source}" > "$1" ;;
esac
printf 200
`
	fakeTimeout = `#!/bin/sh
set -eu
echo request >> requests
printf '%s\n' "$3" > max-time
shift 4
while [ "$1" != -O ]; do shift; done
printf 'complete source' > "$2"
printf '  HTTP/1.1 200 OK\n' >&2
`
)

type downloadFixture struct {
	t    *testing.T
	root string
}

func (f downloadFixture) write(path, data string, mode os.FileMode) {
	f.t.Helper()
	path = filepath.Join(f.root, path)
	require.NoError(f.t, os.MkdirAll(filepath.Dir(path), 0755))
	require.NoError(f.t, os.WriteFile(path, []byte(data), mode))
}

func (f downloadFixture) contents(path, want string) {
	f.t.Helper()
	got, err := os.ReadFile(filepath.Join(f.root, path))
	require.NoError(f.t, err)
	require.Equal(f.t, want, string(got), "%s", path)
}

func (f downloadFixture) absent(path string) {
	f.t.Helper()
	_, err := os.Stat(filepath.Join(f.root, path))
	require.ErrorIs(f.t, err, os.ErrNotExist, "expected %s to be absent", path)
}

func (f downloadFixture) partials() []string {
	f.t.Helper()
	matches, err := filepath.Glob(filepath.Join(f.root, filepath.Dir(testArchive), "*.tmp.*"))
	require.NoError(f.t, err)
	return matches
}

func (f downloadFixture) archive(want string) {
	f.t.Helper()
	f.contents(testArchive, want)
	require.Empty(f.t, f.partials(), "partial files")
	f.absent(".tmp")
}

func (f downloadFixture) published(want, requests string) {
	f.t.Helper()
	f.archive(want)
	f.contents("requests", requests)
}

func (f downloadFixture) metadata(url string) {
	f.t.Helper()
	f.write("metadata.json", fmt.Sprintf(`{"fixture":{"env":{"VERSION":"1"},"downloads":[{"url":%q,"name":"source.tar.gz"}]}}`, url), 0600)
}

func newDownloadFixture(t *testing.T, url string) downloadFixture {
	t.Helper()
	f := downloadFixture{t, t.TempDir()}
	f.metadata(url)
	f.write("curl", fakeCurl, 0700)
	return f
}

type downloadProcess struct {
	*exec.Cmd
	log string
}

func (f downloadFixture) command(target []string, env ...string) *downloadProcess {
	f.t.Helper()
	executable, err := os.Executable()
	require.NoError(f.t, err)
	ctx, cancel := context.WithTimeout(f.t.Context(), 15*time.Second)
	f.t.Cleanup(cancel)
	args := append([]string{"-test.run=^TestDownloadProcess$", "--"}, target...)
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Dir, cmd.SysProcAttr = f.root, &syscall.SysProcAttr{Setpgid: true}
	cmd.Env = append(os.Environ(), "DOWNLOAD_TEST_PROCESS=1", "METADATA_PATH_OVERRIDE="+filepath.Join(f.root, "metadata.json"), "PATH="+f.root, "DOWNLOAD_RETRIES=1")
	cmd.Env = append(cmd.Env, env...)
	return &downloadProcess{Cmd: cmd}
}

func (f downloadFixture) execute(p *downloadProcess, fails bool, diagnostics ...string) {
	f.t.Helper()
	output, err := p.CombinedOutput()
	if fails {
		require.Error(f.t, err, "download unexpectedly succeeded\n%s", output)
	} else {
		require.NoError(f.t, err, "download failed\n%s", output)
	}
	for text := range slices.Values(diagnostics) {
		require.Contains(f.t, string(output), text, "download output")
	}
}

func (f downloadFixture) run(fails bool, env ...string) {
	f.t.Helper()
	f.execute(f.command([]string{"fixture"}, env...), fails)
}

func (f downloadFixture) wait(p *downloadProcess, signal syscall.Signal) {
	f.t.Helper()
	if signal != 0 {
		require.NoError(f.t, p.Process.Signal(signal))
	}
	err := p.Wait()
	state := p.ProcessState
	switch {
	case signal == 0 && err == nil:
		return
	case signal == syscall.SIGTERM && state.ExitCode() == 1:
		return
	case signal == syscall.SIGKILL && state != nil:
		if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signal() == signal {
			return
		}
	}
	output, readErr := os.ReadFile(p.log)
	require.NoError(f.t, readErr)
	f.t.Fatalf("download exit after signal %v: %v (%v)\n%s", signal, err, state, output)
}

func (f downloadFixture) start(p *downloadProcess, description string, ready func() bool) {
	f.t.Helper()
	// The parent must be reapable even while an orphaned transport still writes.
	log, err := os.CreateTemp(f.root, "download-log-*")
	require.NoError(f.t, err)
	p.log = log.Name()
	p.Stdout, p.Stderr = log, log
	f.t.Cleanup(func() { assert.NoError(f.t, log.Close()) })
	require.NoError(f.t, p.Start())
	f.t.Cleanup(func() {
		if err := syscall.Kill(-p.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			f.t.Error(err)
		}
		if p.ProcessState == nil {
			_ = p.Wait()
		}
	})
	require.Eventually(f.t, ready, 10*time.Second, 10*time.Millisecond, "timed out waiting for %s", description)
}

func (f downloadFixture) hold() *downloadProcess {
	f.t.Helper()
	path := filepath.Join(f.root, "proceed")
	require.NoError(f.t, syscall.Mkfifo(path, 0600))
	gate, err := os.OpenFile(path, os.O_RDWR|syscall.O_NONBLOCK, 0)
	require.NoError(f.t, err)
	f.t.Cleanup(func() { assert.NoError(f.t, gate.Close()) })
	p := f.command([]string{"fixture"}, "DOWNLOAD_TEST_HOLD=1")
	f.start(p, "transport to start", func() bool {
		_, err := os.Stat(filepath.Join(f.root, "started"))
		return err == nil
	})
	return p
}

func (f downloadFixture) contend(p *downloadProcess) {
	f.t.Helper()
	partials := f.partials()
	if len(partials) != 1 {
		f.t.Fatalf("expected one active partial file, got %v", partials)
	}
	partial := partials[0]
	original, err := os.Stat(partial)
	require.NoError(f.t, err)
	lock, err := os.OpenFile(filepath.Join(f.root, testArchive+".lock"), os.O_RDWR, 0)
	require.NoError(f.t, err)
	defer func() { assert.NoError(f.t, lock.Close()) }()
	var readErr error
	f.start(p, "replacement to reach download", func() bool {
		output, err := os.ReadFile(p.log)
		readErr = err
		return err != nil || bytes.Contains(output, []byte("Downloading "))
	})
	require.NoError(f.t, readErr)
	// Observe at least one full production lock-poll interval.
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for deadline := time.Now().Add(1100 * time.Millisecond); time.Now().Before(deadline); <-tick.C {
		err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		require.ErrorIs(f.t, err, syscall.EWOULDBLOCK, "active transport lost exclusive ownership")
		f.contents("requests", request)
		info, err := os.Stat(partial)
		require.NoError(f.t, err, "active partial removed")
		require.True(f.t, os.SameFile(original, info), "active partial replaced")
		f.contents(filepath.Join(filepath.Dir(testArchive), filepath.Base(partial)), "partial")
	}
}

func TestDownloadProcess(t *testing.T) {
	if os.Getenv("DOWNLOAD_TEST_PROCESS") == "1" {
		os.Args = append([]string{"download"}, flag.Args()...)
		main()
		os.Exit(0)
	}
}

func TestTargetDownloadsAreIndependent(t *testing.T) {
	t.Parallel()
	f := newDownloadFixture(t, releaseURL)
	f.write("metadata.json", `{"fixture":{"env":{"VERSION":"1"},"downloads":[{"url":"https://example.invalid/first.tar.gz","name":"source.tar.gz"}]},"other":{"env":{"VERSION":"1"},"downloads":[{"url":"https://example.invalid/second.tar.gz","name":"source.tar.gz"}]}}`, 0600)
	f.write(".cache/downloads/source.tar.gz", "legacy archive", 0600)
	first := f.hold()
	f.execute(f.command([]string{"other"}, "DOWNLOAD_TEST_CONTENT=other source"), false)
	f.write("proceed", "go\n", 0600)
	f.wait(first, 0)
	for target := range slices.Values([]string{"fixture", "other"}) {
		f.execute(f.command([]string{target}, "DOWNLOAD_TEST_CONTENT=unexpected replacement"), false)
	}
	f.published(source, request+request)
	f.contents(".cache/downloads/other/source.tar.gz", "other source")
	f.contents(".cache/downloads/source.tar.gz", "legacy archive")
}

func TestDownloadRerun(t *testing.T) {
	t.Parallel()
	checkRefresh(t, "refreshed source", false)
}

func TestConcurrentDownloads(t *testing.T) {
	t.Parallel()
	checkRefresh(t, "second source", true)
}

func checkRefresh(t *testing.T, replacement string, concurrent bool) {
	t.Helper()
	change := "DOWNLOAD_TEST_CONTENT=" + replacement
	for tc := range slices.Values([]struct{ url, archive, requests string }{
		{releaseURL, source, request},
		{branchURL, replacement, request + request},
	}) {
		t.Run(fmt.Sprintf("branch=%t", tc.url == branchURL), func(t *testing.T) {
			t.Parallel()
			f := newDownloadFixture(t, tc.url)
			if concurrent {
				f.race(change, 0)
			} else {
				f.run(false)
				f.run(false, change)
			}
			f.published(tc.archive, tc.requests)
		})
	}
}

func (f downloadFixture) race(change string, signal syscall.Signal) {
	f.t.Helper()
	first, second := f.hold(), f.command([]string{"fixture"}, change)
	if signal != 0 {
		f.wait(first, signal)
	}
	f.contend(second)
	f.write("proceed", "go\n", 0600)
	if signal == 0 {
		f.wait(first, 0)
	}
	f.wait(second, 0)
}

func (f downloadFixture) awaitReleasedLock() {
	f.t.Helper()
	lock, err := os.OpenFile(filepath.Join(f.root, testArchive+".lock"), os.O_RDWR, 0)
	require.NoError(f.t, err)
	defer func() { assert.NoError(f.t, lock.Close()) }()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); <-tick.C {
		err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			require.NoError(f.t, err)
			return
		}
	}
	f.t.Fatal("timed out waiting for TERM transport to drop archive lock")
}

func TestDownloadRejectsEmptySourceFields(t *testing.T) {
	t.Parallel()
	for tc := range slices.Values([]struct{ name, url, archive, field string }{
		{"empty URL", "", "other.tar.gz", "url"},
		{"empty name", "https://example.invalid/other", "", "name"},
		{"URL renders empty", "{EMPTY}", "other.tar.gz", "url"},
		{"name renders empty", "https://example.invalid/other", "{EMPTY}", "name"},
	}) {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newDownloadFixture(t, releaseURL)
			f.write("metadata.json", fmt.Sprintf(`{"fixture":{"env":{"EMPTY":""},"downloads":[{"url":%q,"name":"source.tar.gz"},{"url":%q,"name":%q}]}}`, releaseURL, tc.url, tc.archive), 0600)
			f.execute(f.command([]string{"fixture"}), true, "target 'fixture'", "downloads[2]."+tc.field)
			f.absent("requests")
			f.absent(testArchive)
		})
	}
}

func TestDownloadRetry(t *testing.T) {
	t.Parallel()
	for tc := range slices.Values([]struct {
		result, url, requests string
		failedRefresh         bool
	}{
		{"success", releaseURL, request, false},
		{"empty-first", releaseURL, request + request, false},
		{"failure", branchURL, request + request + request, true},
		{"empty", branchURL, request + request + request, true},
	}) {
		t.Run(tc.result, func(t *testing.T) {
			t.Parallel()
			f := newDownloadFixture(t, tc.url)
			if tc.failedRefresh {
				f.run(false)
			}
			f.run(tc.failedRefresh, "DOWNLOAD_TEST_RESULT="+tc.result, "DOWNLOAD_RETRIES=2", "DOWNLOAD_BASE_DELAY=0")
			f.published(source, tc.requests)
			if tc.failedRefresh {
				f.run(false)
			}
		})
	}
}

func TestDownloadMaxTime(t *testing.T) {
	t.Parallel()
	const maxTimeEnv = "DOWNLOAD_MAX_TIME="
	cases := []struct{ name, env, want string }{
		{"zero", maxTimeEnv + "0", ""}, {"decimal zero", maxTimeEnv + "0.0", ""}, {"negative", maxTimeEnv + "-1", ""},
		{"nonnumeric", maxTimeEnv + "invalid", ""}, {"NaN", maxTimeEnv + "NaN", ""}, {"infinity", maxTimeEnv + "Inf", ""},
		{"submillisecond", maxTimeEnv + "0.0009", ""}, {"fractional", maxTimeEnv + "0.250", "0.250"},
		{"default", maxTimeEnv, "300"}, {"default unset", "", "300"},
	}
	for transport := range slices.Values([]struct{ name, executable, script string }{
		{"curl", "curl", fakeCurl}, {"wget", "timeout", fakeTimeout},
	}) {
		t.Run(transport.name, func(t *testing.T) {
			t.Parallel()
			for tc := range slices.Values(cases) {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					const previous = "previous source"
					f := downloadFixture{t, t.TempDir()}
					f.metadata(branchURL)
					f.write(transport.executable, transport.script, 0700)
					f.write(testArchive, previous, 0600)
					p := f.command([]string{"fixture"})
					p.Env = slices.DeleteFunc(p.Env, func(entry string) bool {
						return strings.HasPrefix(entry, maxTimeEnv)
					})
					if tc.env != "" {
						p.Env = append(p.Env, tc.env)
					}
					if tc.want == "" {
						f.execute(p, true, "DOWNLOAD_MAX_TIME")
						f.absent("requests")
						f.archive(previous)
						return
					}
					f.execute(p, false)
					f.contents("max-time", tc.want+"\n")
					f.archive(source)
				})
			}
		})
	}
}

func TestInterruptedDownloadCanRerun(t *testing.T) {
	t.Parallel()
	for signal := range slices.Values([]syscall.Signal{syscall.SIGTERM, syscall.SIGKILL}) {
		t.Run(signal.String(), func(t *testing.T) {
			t.Parallel()
			f := newDownloadFixture(t, branchURL)
			change := "DOWNLOAD_TEST_CONTENT=" + source
			if signal == syscall.SIGTERM {
				f.wait(f.hold(), signal)
				f.awaitReleasedLock()
				f.run(false, change)
			} else {
				f.race(change, signal)
			}
			f.published(source, request+request)
		})
	}
}

func TestTargetRequired(t *testing.T) {
	t.Parallel()
	f := downloadFixture{t, t.TempDir()}
	f.execute(f.command(nil), true, "<target>")
}

func TestAbandonedPartialCleanup(t *testing.T) {
	t.Parallel()
	for blocked := range slices.Values([]bool{false, true}) {
		t.Run(fmt.Sprintf("blocked=%t", blocked), func(t *testing.T) {
			t.Parallel()
			f := newDownloadFixture(t, releaseURL)
			f.run(false)
			partial := testArchive + ".tmp.abandoned"
			if blocked {
				require.NoError(t, os.Mkdir(filepath.Join(f.root, partial), 0700))
				f.write(partial+"/keep", "", 0600)
				f.run(true)
				f.contents(partial+"/keep", "")
				f.contents(testArchive, source)
				require.NoError(t, os.Remove(filepath.Join(f.root, partial, "keep")))
			} else {
				f.write(partial, "incomplete", 0600)
			}
			f.run(false)
			f.published(source, request)
		})
	}
}

func TestInsecureRefreshPreservesSource(t *testing.T) {
	t.Parallel()
	f := newDownloadFixture(t, branchURL)
	f.run(false)
	f.metadata(strings.Replace(branchURL, "https://", "http://", 1))
	f.execute(f.command([]string{"fixture"}), true, "https only")
	f.published(source, request)
}

func TestDownloadHelpWithoutMetadata(t *testing.T) {
	t.Parallel()
	f := downloadFixture{t, t.TempDir()}
	f.execute(f.command([]string{"--help"}), false, "Usage: download ")
}

type redirectCase struct {
	policy, name, path string
	requests           int32
	fails              bool
}

func TestDownloadRedirectPolicy(t *testing.T) {
	t.Parallel()
	rows := []redirectCase{
		{"", "direct HTTPS", "direct", 1, false},
		{"", "partial content", "partial", 1, true},
		{"curl", "HTTPS chain", "https", 3, false},
		{"curl", "HTTP downgrade", "downgrade", 2, true},
		{"curl", "redirect without Location", "incomplete", 1, true},
		{"wget", "redirect refused", "https", 1, true},
		{"wget", "downgrade refused", "downgrade", 1, true},
		{"unsupported wget", "unsupported policy", "direct", 0, true},
	}
	for transport := range slices.Values([]string{"curl", "wget"}) {
		t.Run(transport, func(t *testing.T) {
			t.Parallel()
			path := t.TempDir()
			executable := linkDownloadTool(t, path, transport)
			if executable == "" {
				t.Skipf("requires installed %s", transport)
			}
			policy := transport
			if transport == "wget" {
				timeout := linkDownloadTool(t, path, "timeout")
				gtimeout := linkDownloadTool(t, path, "gtimeout")
				linkDownloadTool(t, path, "ssl_client")
				linkDownloadTool(t, path, "openssl")
				if timeout == "" && gtimeout == "" {
					t.Skip("wget fallback requires timeout or gtimeout")
				}
				help, err := exec.CommandContext(t.Context(), executable, "--help").CombinedOutput()
				if len(bytes.TrimSpace(help)) == 0 {
					t.Skipf("cannot read wget's supported options: %v", err)
				}
				if !bytes.Contains(help, []byte("--max-redirect")) {
					policy = "unsupported wget"
				}
			}
			for tc := range slices.Values(rows) {
				if tc.policy == policy || (tc.policy == "" && policy == transport) {
					t.Run(tc.name, func(t *testing.T) {
						t.Parallel()
						checkDownloadRedirect(t, transport, path, tc)
					})
				}
			}
		})
	}
}

func linkDownloadTool(t *testing.T, path, tool string) string {
	t.Helper()
	bin, err := exec.LookPath(tool)
	if err != nil {
		return ""
	}
	require.NoError(t, os.Symlink(bin, filepath.Join(path, tool)))
	return bin
}

func checkDownloadRedirect(t *testing.T, transport, path string, tc redirectCase) {
	t.Helper()
	const previous, downloaded = "existing archive", "secure source"
	var httpsRequests, httpRequests, tlsConnections atomic.Int32
	clear := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpRequests.Add(1)
		_, _ = w.Write([]byte("insecure source"))
	}))
	t.Cleanup(clear.Close)
	routes := http.NewServeMux()
	for hop := range slices.Values([]struct{ from, to string }{
		{branchPath + "https", "/hop/https"}, {branchPath + "downgrade", "/hop/downgrade"},
		{"/hop/https", "/archive"}, {"/hop/downgrade", clear.URL + "/archive"},
	}) {
		routes.Handle(hop.from, http.RedirectHandler(hop.to, http.StatusFound))
	}
	for path := range slices.Values([]string{branchPath + "direct", "/archive"}) {
		routes.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(downloaded)) })
	}
	routes.HandleFunc(branchPath+"incomplete", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusFound)
		_, _ = w.Write([]byte("redirect response"))
	})
	routes.HandleFunc(branchPath+"partial", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Range", "bytes 0-6/13")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("partial"))
	})
	secure := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpsRequests.Add(1)
		routes.ServeHTTP(w, r)
	}))
	secure.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			tlsConnections.Add(1)
		}
	}
	secure.StartTLS()
	t.Cleanup(secure.Close)
	f := downloadFixture{t, t.TempDir()}
	caPath := filepath.Join(f.root, "ca.pem")
	f.metadata(secure.URL + branchPath + tc.path)
	f.write(testArchive, previous, 0600)
	f.write(".curlrc", "", 0600)
	f.write("ca.pem", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: secure.Certificate().Raw})), 0600)
	f.write("wgetrc", "ca_certificate = "+caPath+"\n", 0600)
	p := f.command([]string{"fixture"}, "PATH="+path, "CURL_HOME="+f.root, "CURL_CA_BUNDLE="+caPath, "WGETRC="+filepath.Join(f.root, "wgetrc"), "NO_PROXY=*", "no_proxy=*", "http_proxy=", "https_proxy=", "DOWNLOAD_CONNECT_TIMEOUT=3", "DOWNLOAD_MAX_TIME=5")
	want := downloaded
	var diagnostics []string
	if tc.fails {
		want = previous
		if transport == "wget" {
			diagnostics = []string{"--max-redirect=0", "Use curl"}
		}
	}
	f.execute(p, tc.fails, diagnostics...)
	f.archive(want)
	require.Equal(t, tc.requests, httpsRequests.Load(), "HTTPS requests")
	require.Zero(t, httpRequests.Load(), "HTTP requests")
	if tc.requests == 0 {
		require.Zero(t, tlsConnections.Load(), "HTTPS connections")
	}
}
