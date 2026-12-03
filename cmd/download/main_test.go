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
  while [ ! -f proceed ]; do /bin/sleep 0.05; done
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

func requireDownload(t *testing.T, ok bool, format string, args ...any) {
	t.Helper()
	if !ok {
		t.Fatalf(format, args...)
	}
}

func mustDownload(t *testing.T, err error) {
	t.Helper()
	requireDownload(t, err == nil, "%v", err)
}

func (f downloadFixture) write(path, data string, mode os.FileMode) {
	f.t.Helper()
	path = filepath.Join(f.root, path)
	mustDownload(f.t, os.MkdirAll(filepath.Dir(path), 0755))
	mustDownload(f.t, os.WriteFile(path, []byte(data), mode))
}

func (f downloadFixture) contents(path, want string) {
	f.t.Helper()
	got, err := os.ReadFile(filepath.Join(f.root, path))
	mustDownload(f.t, err)
	requireDownload(f.t, string(got) == want, "%s = %q, want %q", path, got, want)
}

func (f downloadFixture) absent(path string) {
	f.t.Helper()
	_, err := os.Stat(filepath.Join(f.root, path))
	requireDownload(f.t, os.IsNotExist(err), "expected %s to be absent: %v", path, err)
}

func (f downloadFixture) archive(want string) {
	f.t.Helper()
	f.contents(testArchive, want)
	partials, err := filepath.Glob(filepath.Join(f.root, filepath.Dir(testArchive), "*.tmp.*"))
	requireDownload(f.t, err == nil && len(partials) == 0, "incomplete downloads: %v, %v", partials, err)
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
	mustDownload(f.t, err)
	ctx, cancel := context.WithTimeout(f.t.Context(), 15*time.Second)
	f.t.Cleanup(cancel)
	args := append([]string{"-test.run=^TestDownloadProcess$", "--"}, target...)
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Dir, cmd.SysProcAttr = f.root, &syscall.SysProcAttr{Setpgid: true}
	cmd.Env = append(os.Environ(), "DOWNLOAD_TEST_PROCESS=1", "METADATA_PATH_OVERRIDE="+filepath.Join(f.root, "metadata.json"), "PATH="+f.root, "DOWNLOAD_RETRIES=1")
	cmd.Env = append(cmd.Env, env...)
	return &downloadProcess{Cmd: cmd}
}

func (f downloadFixture) result(output []byte, err error, fails bool, diagnostics ...string) {
	f.t.Helper()
	requireDownload(f.t, (err != nil) == fails, "download exit: %v (want failure %t)\n%s", err, fails, output)
	for _, text := range diagnostics {
		requireDownload(f.t, bytes.Contains(output, []byte(text)), "missing %q in download output:\n%s", text, output)
	}
}

func (f downloadFixture) execute(p *downloadProcess, fails bool, diagnostics ...string) {
	f.t.Helper()
	output, err := p.CombinedOutput()
	f.result(output, err, fails, diagnostics...)
}

func (f downloadFixture) run(fails bool, env ...string) {
	f.t.Helper()
	f.execute(f.command([]string{"fixture"}, env...), fails)
}

func (f downloadFixture) wait(p *downloadProcess, signal syscall.Signal) {
	f.t.Helper()
	if signal != 0 {
		mustDownload(f.t, p.Process.Signal(signal))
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
	mustDownload(f.t, readErr)
	f.t.Fatalf("download exit after signal %v: %v (%v)\n%s", signal, err, state, output)
}

func (f downloadFixture) close(file *os.File) {
	f.t.Helper()
	if err := file.Close(); err != nil {
		f.t.Error(err)
	}
}

func (f downloadFixture) start(p *downloadProcess, description string, ready func() bool) {
	f.t.Helper()
	// The parent must be reapable even while an orphaned transport still writes.
	log, err := os.CreateTemp(f.root, "download-log-*")
	mustDownload(f.t, err)
	p.log = log.Name()
	p.Stdout, p.Stderr = log, log
	f.t.Cleanup(func() { f.close(log) })
	mustDownload(f.t, p.Start())
	f.t.Cleanup(func() {
		if err := syscall.Kill(-p.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			f.t.Error(err)
		}
		if p.ProcessState == nil {
			_ = p.Wait()
		}
	})
	f.await(description, ready)
}

func (f downloadFixture) await(description string, ready func() bool) {
	f.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if ready() {
			return
		}
	}
	f.t.Fatalf("timed out waiting for %s", description)
}

func (f downloadFixture) hold() *downloadProcess {
	f.t.Helper()
	p := f.command([]string{"fixture"}, "DOWNLOAD_TEST_HOLD=1")
	f.start(p, "transport to start", func() bool {
		_, err := os.Stat(filepath.Join(f.root, "started"))
		return err == nil
	})
	return p
}

func (f downloadFixture) contend(p *downloadProcess) {
	f.t.Helper()
	partials, err := filepath.Glob(filepath.Join(f.root, filepath.Dir(testArchive), "*.tmp.*"))
	requireDownload(f.t, err == nil && len(partials) == 1, "expected one active partial: %v, %v", partials, err)
	original, err := os.Stat(partials[0])
	mustDownload(f.t, err)
	lock, err := os.OpenFile(filepath.Join(f.root, testArchive+".lock"), os.O_RDWR, 0)
	mustDownload(f.t, err)
	defer f.close(lock)
	f.start(p, "replacement to reach download", func() bool {
		output, err := os.ReadFile(p.log)
		mustDownload(f.t, err)
		return bytes.Contains(output, []byte("Downloading "))
	})
	// Observe at least one full production lock-poll interval.
	for deadline := time.Now().Add(1100 * time.Millisecond); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		requireDownload(f.t, errors.Is(err, syscall.EWOULDBLOCK), "active transport lost exclusive ownership: %v", err)
		f.contents("requests", request)
		info, err := os.Stat(partials[0])
		requireDownload(f.t, err == nil && os.SameFile(original, info), "active partial removed or replaced: %v", err)
		f.contents(filepath.Join(filepath.Dir(testArchive), filepath.Base(partials[0])), "partial")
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
	f := newDownloadFixture(t, releaseURL)
	f.write("metadata.json", `{"fixture":{"env":{"VERSION":"1"},"downloads":[{"url":"https://example.invalid/first.tar.gz","name":"source.tar.gz"}]},"other":{"env":{"VERSION":"1"},"downloads":[{"url":"https://example.invalid/second.tar.gz","name":"source.tar.gz"}]}}`, 0600)
	f.write(".cache/downloads/source.tar.gz", "legacy archive", 0600)
	first := f.hold()
	f.execute(f.command([]string{"other"}, "DOWNLOAD_TEST_CONTENT=other source"), false)
	f.write("proceed", "", 0600)
	f.wait(first, 0)
	for _, target := range []string{"fixture", "other"} {
		f.execute(f.command([]string{target}, "DOWNLOAD_TEST_CONTENT=unexpected replacement"), false)
	}
	f.published(source, request+request)
	f.contents(".cache/downloads/other/source.tar.gz", "other source")
	f.contents(".cache/downloads/source.tar.gz", "legacy archive")
}

func TestDownloadRerun(t *testing.T) {
	checkRefresh(t, "refreshed source", false)
}

func TestConcurrentDownloads(t *testing.T) {
	t.Parallel()
	checkRefresh(t, "second source", true)
}

type downloadTransition struct {
	url, replacement, archive, requests string
	concurrent                          bool
	signal                              syscall.Signal
}

func checkRefresh(t *testing.T, replacement string, concurrent bool) {
	t.Helper()
	for _, tc := range []downloadTransition{
		{url: releaseURL, replacement: replacement, archive: source, requests: request, concurrent: concurrent},
		{url: branchURL, replacement: replacement, archive: replacement, requests: request + request, concurrent: concurrent},
	} {
		t.Run(fmt.Sprintf("branch=%t", tc.url == branchURL), func(t *testing.T) {
			checkDownloadTransition(t, tc)
		})
	}
}

func checkDownloadTransition(t *testing.T, tc downloadTransition) {
	t.Helper()
	if tc.concurrent || tc.signal != 0 {
		t.Parallel()
	}
	f := newDownloadFixture(t, tc.url)
	change := "DOWNLOAD_TEST_CONTENT=" + tc.replacement
	if tc.concurrent || tc.signal == syscall.SIGKILL {
		first, second := f.hold(), f.command([]string{"fixture"}, change)
		if tc.signal != 0 {
			f.wait(first, tc.signal)
		}
		f.contend(second)
		f.write("proceed", "", 0600)
		if tc.signal == 0 {
			f.wait(first, 0)
		}
		f.wait(second, 0)
	} else {
		if tc.signal == syscall.SIGTERM {
			f.wait(f.hold(), tc.signal)
			f.awaitReleasedLock()
		} else {
			f.run(false)
		}
		f.run(false, change)
	}
	f.published(tc.archive, tc.requests)
}

func (f downloadFixture) awaitReleasedLock() {
	f.t.Helper()
	lock, err := os.OpenFile(filepath.Join(f.root, testArchive+".lock"), os.O_RDWR, 0)
	mustDownload(f.t, err)
	defer f.close(lock)
	f.await("TERM transport to drop archive lock", func() bool {
		err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return false
		}
		mustDownload(f.t, err)
		return true
	})
}

func TestDownloadRejectsEmptySourceFields(t *testing.T) {
	for _, tc := range []struct{ name, url, archive, field string }{
		{"empty URL", "", "other.tar.gz", "url"},
		{"empty name", "https://example.invalid/other", "", "name"},
		{"URL renders empty", "{EMPTY}", "other.tar.gz", "url"},
		{"name renders empty", "https://example.invalid/other", "{EMPTY}", "name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDownloadFixture(t, releaseURL)
			f.write("metadata.json", fmt.Sprintf(`{"fixture":{"env":{"EMPTY":""},"downloads":[{"url":%q,"name":"source.tar.gz"},{"url":%q,"name":%q}]}}`, releaseURL, tc.url, tc.archive), 0600)
			p := f.command([]string{"fixture"})
			f.execute(p, true, "target 'fixture'", "downloads[2]."+tc.field)
			f.absent("requests")
			f.absent(testArchive)
		})
	}
}

func TestDownloadRetry(t *testing.T) {
	for _, tc := range []struct {
		result, url, requests string
		failedRefresh         bool
	}{
		{"success", releaseURL, request, false},
		{"empty-first", releaseURL, request + request, false},
		{"failure", branchURL, request + request + request, true},
		{"empty", branchURL, request + request + request, true},
	} {
		t.Run(tc.result, func(t *testing.T) {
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
	const maxTimeEnv = "DOWNLOAD_MAX_TIME="
	for _, transport := range []struct{ name, executable, script string }{
		{"curl", "curl", fakeCurl}, {"wget", "timeout", fakeTimeout},
	} {
		t.Run(transport.name, func(t *testing.T) {
			for _, tc := range []struct{ name, env, want string }{
				{"zero", maxTimeEnv + "0", ""}, {"decimal zero", maxTimeEnv + "0.0", ""}, {"negative", maxTimeEnv + "-1", ""},
				{"nonnumeric", maxTimeEnv + "invalid", ""}, {"NaN", maxTimeEnv + "NaN", ""}, {"infinity", maxTimeEnv + "Inf", ""},
				{"submillisecond", maxTimeEnv + "0.0009", ""}, {"fractional", maxTimeEnv + "0.250", "0.250"},
				{"default", maxTimeEnv, "300"}, {"default unset", "", "300"},
			} {
				t.Run(tc.name, func(t *testing.T) {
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
	for _, signal := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		t.Run(signal.String(), func(t *testing.T) {
			checkDownloadTransition(t, downloadTransition{url: branchURL, replacement: source, archive: source, requests: request + request, signal: signal})
		})
	}
}

func TestTargetRequired(t *testing.T) {
	f := downloadFixture{t, t.TempDir()}
	f.execute(f.command(nil), true, "<target>")
}

func TestAbandonedPartialCleanup(t *testing.T) {
	for _, blocked := range []bool{false, true} {
		t.Run(fmt.Sprintf("blocked=%t", blocked), func(t *testing.T) {
			f := newDownloadFixture(t, releaseURL)
			f.run(false)
			partial := testArchive + ".tmp.abandoned"
			if blocked {
				mustDownload(t, os.Mkdir(filepath.Join(f.root, partial), 0700))
				f.write(partial+"/keep", "", 0600)
				f.run(true)
				f.contents(partial+"/keep", "")
				f.contents(testArchive, source)
				mustDownload(t, os.Remove(filepath.Join(f.root, partial, "keep")))
			} else {
				f.write(partial, "incomplete", 0600)
			}
			f.run(false)
			f.published(source, request)
		})
	}
}

func TestInsecureRefreshPreservesSource(t *testing.T) {
	f := newDownloadFixture(t, branchURL)
	f.run(false)
	f.metadata(strings.Replace(branchURL, "https://", "http://", 1))
	p := f.command([]string{"fixture"})
	f.execute(p, true, "https only")
	f.published(source, request)
}

func TestDownloadHelpWithoutMetadata(t *testing.T) {
	cmd := exec.Command("go", "run", ".", "--help")
	cmd.Env = append(os.Environ(), "METADATA_PATH_OVERRIDE="+filepath.Join(t.TempDir(), "absent.json"))
	output, err := cmd.CombinedOutput()
	requireDownload(t, err == nil, "help failed: %v\n%s", err, output)
}

type redirectCase struct {
	policy, name, path string
	requests           int32
	fails              bool
}

func TestDownloadRedirectPolicy(t *testing.T) {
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
	for _, transport := range []string{"curl", "wget"} {
		t.Run(transport, func(t *testing.T) {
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
			for _, tc := range rows {
				if tc.policy == policy || (tc.policy == "" && policy != "unsupported wget") {
					t.Run(tc.name, func(t *testing.T) { checkDownloadRedirect(t, transport, path, tc) })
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
	mustDownload(t, os.Symlink(bin, filepath.Join(path, tool)))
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
	for _, hop := range []struct{ from, to string }{
		{branchPath + "https", "/hop/https"}, {branchPath + "downgrade", "/hop/downgrade"},
		{"/hop/https", "/archive"}, {"/hop/downgrade", clear.URL + "/archive"},
	} {
		routes.Handle(hop.from, http.RedirectHandler(hop.to, http.StatusFound))
	}
	for _, path := range []string{branchPath + "direct", "/archive"} {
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
	requireDownload(t, httpsRequests.Load() == tc.requests, "HTTPS requests = %d, want %d", httpsRequests.Load(), tc.requests)
	requireDownload(t, httpRequests.Load() == 0, "HTTP requests = %d, want 0", httpRequests.Load())
	requireDownload(t, tc.requests != 0 || tlsConnections.Load() == 0, "HTTPS connections = %d, want 0", tlsConnections.Load())
}
