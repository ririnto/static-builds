package main

import (
	"bytes"
	"context"
	"encoding/pem"
	"errors"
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
	if err != nil {
		t.Fatal(err)
	}
}

func (f downloadFixture) write(path, data string, mode os.FileMode) {
	f.t.Helper()
	path = filepath.Join(f.root, path)
	mustDownload(f.t, os.MkdirAll(filepath.Dir(path), 0755))
	mustDownload(f.t, os.WriteFile(path, []byte(data), mode))
}

func (f downloadFixture) read(path string) string {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.root, path))
	mustDownload(f.t, err)
	return string(data)
}

func (f downloadFixture) contents(path, want string) {
	f.t.Helper()
	got := f.read(path)
	requireDownload(f.t, got == want, "%s = %q, want %q", path, got, want)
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
	log *os.File
}

func (f downloadFixture) command(extra ...string) downloadProcess {
	f.t.Helper()
	executable, err := os.Executable()
	requireDownload(f.t, err == nil, "locate test executable: %v", err)
	ctx, cancel := context.WithTimeout(f.t.Context(), 15*time.Second)
	f.t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, executable, "-test.run=^TestDownloadProcess$")
	cmd.Dir, cmd.SysProcAttr = f.root, &syscall.SysProcAttr{Setpgid: true}
	cmd.Env = append(os.Environ(), "DOWNLOAD_TEST_PROCESS=1", "METADATA_PATH_OVERRIDE="+filepath.Join(f.root, "metadata.json"), "PATH="+f.root, "DOWNLOAD_RETRIES=1")
	cmd.Env = append(cmd.Env, extra...)
	// A file lets Wait reap the parent even if a transport still holds the descriptor.
	log, err := os.CreateTemp(f.root, "download-log-*")
	requireDownload(f.t, err == nil, "create download log: %v", err)
	f.t.Cleanup(func() {
		if err := log.Close(); err != nil {
			f.t.Error(err)
		}
	})
	cmd.Stdout, cmd.Stderr = log, log
	return downloadProcess{cmd, log}
}

func (f downloadFixture) exit(p downloadProcess, err error, fails bool, diagnostics ...string) {
	f.t.Helper()
	if (err != nil) != fails || len(diagnostics) != 0 {
		output := f.read(filepath.Base(p.log.Name()))
		requireDownload(f.t, (err != nil) == fails, "download exit: %v (want failure %t)\n%s", err, fails, output)
		for _, text := range diagnostics {
			requireDownload(f.t, strings.Contains(output, text), "missing %q in download output:\n%s", text, output)
		}
	}
}

func (f downloadFixture) run(fails bool, extra ...string) {
	f.t.Helper()
	p := f.command(extra...)
	f.exit(p, p.Run(), fails)
}

func (f downloadFixture) start(p downloadProcess) {
	f.t.Helper()
	mustDownload(f.t, p.Start())
	f.t.Cleanup(func() {
		if err := syscall.Kill(-p.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			f.t.Error(err)
		}
		if p.ProcessState == nil {
			_ = p.Wait()
		}
	})
}

func (f downloadFixture) wait(description string, ready func() bool) {
	f.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if ready() {
			return
		}
	}
	f.t.Fatalf("timed out waiting for %s", description)
}

func (f downloadFixture) hold() downloadProcess {
	f.t.Helper()
	p := f.command("DOWNLOAD_TEST_HOLD=1")
	f.start(p)
	f.wait("transport to start", func() bool {
		_, err := os.Stat(filepath.Join(f.root, "started"))
		return err == nil
	})
	return p
}

func (f downloadFixture) contend(p downloadProcess) {
	f.t.Helper()
	partials, err := filepath.Glob(filepath.Join(f.root, filepath.Dir(testArchive), "*.tmp.*"))
	requireDownload(f.t, err == nil && len(partials) == 1, "expected one active partial: %v, %v", partials, err)
	original, err := os.Stat(partials[0])
	requireDownload(f.t, err == nil, "stat active partial: %v", err)
	lock, err := os.OpenFile(filepath.Join(f.root, testArchive+".lock"), os.O_RDWR, 0)
	requireDownload(f.t, err == nil, "open archive lock: %v", err)
	defer func() {
		if err := lock.Close(); err != nil {
			f.t.Error(err)
		}
	}()
	f.start(p)
	f.wait("replacement to reach download", func() bool {
		return strings.Contains(f.read(filepath.Base(p.log.Name())), "Downloading ")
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
		os.Args = []string{"download", setting("DOWNLOAD_TEST_TARGET", "fixture")}
		main()
		os.Exit(0)
	}
}

func TestTargetDownloadsAreIndependent(t *testing.T) {
	f := newDownloadFixture(t, releaseURL)
	f.write("metadata.json", `{"fixture":{"env":{"VERSION":"1"},"downloads":[{"url":"https://example.invalid/first.tar.gz","name":"source.tar.gz"}]},"other":{"env":{"VERSION":"1"},"downloads":[{"url":"https://example.invalid/second.tar.gz","name":"source.tar.gz"}]}}`, 0600)
	f.write(".cache/downloads/source.tar.gz", "legacy archive", 0600)
	first := f.hold()
	f.run(false, "DOWNLOAD_TEST_TARGET=other", "DOWNLOAD_TEST_CONTENT=other source")
	f.write("proceed", "", 0600)
	f.exit(first, first.Wait(), false)
	f.archive(source)
	for _, target := range []string{"fixture", "other"} {
		f.run(false, "DOWNLOAD_TEST_TARGET="+target, "DOWNLOAD_TEST_CONTENT=unexpected replacement")
	}
	f.archive(source)
	f.contents(".cache/downloads/other/source.tar.gz", "other source")
	f.contents(".cache/downloads/source.tar.gz", "legacy archive")
	f.contents("requests", request+request)
}

func TestDownloadRerun(t *testing.T) {
	for _, tc := range []struct{ name, url, archive, requests string }{
		{"branch=false", releaseURL, source, request},
		{"branch=true", branchURL, "refreshed source", request + request},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDownloadFixture(t, tc.url)
			f.run(false)
			f.run(false, "DOWNLOAD_TEST_CONTENT=refreshed source")
			f.archive(tc.archive)
			f.contents("requests", tc.requests)
		})
	}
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
			p := f.command()
			f.exit(p, p.Run(), true, "target 'fixture'", "downloads[2]."+tc.field)
			f.absent("requests")
			f.absent(testArchive)
		})
	}
}

func TestDownloadRetriesEmptyResponse(t *testing.T) {
	for _, tc := range []struct{ result, requests string }{{"success", request}, {"empty-first", request + request}} {
		t.Run(tc.result, func(t *testing.T) {
			f := newDownloadFixture(t, releaseURL)
			f.run(false, "DOWNLOAD_TEST_RESULT="+tc.result, "DOWNLOAD_RETRIES=2", "DOWNLOAD_BASE_DELAY=0")
			f.contents("requests", tc.requests)
			f.archive(source)
		})
	}
}

func TestFailedRefreshPreservesSource(t *testing.T) {
	for _, result := range []string{"failure", "empty"} {
		t.Run(result, func(t *testing.T) {
			f := newDownloadFixture(t, branchURL)
			f.run(false)
			f.run(true, "DOWNLOAD_TEST_RESULT="+result, "DOWNLOAD_RETRIES=2", "DOWNLOAD_BASE_DELAY=0")
			f.archive(source)
			f.contents("requests", request+request+request)
			f.run(false)
		})
	}
}

func TestDownloadMaxTime(t *testing.T) {
	for _, transport := range []string{"curl", "wget"} {
		t.Run(transport, func(t *testing.T) {
			for _, tc := range []struct{ name, input, want string }{
				{"zero", "0", ""}, {"decimal zero", "0.0", ""}, {"negative", "-1", ""},
				{"nonnumeric", "invalid", ""}, {"NaN", "NaN", ""}, {"infinity", "Inf", ""},
				{"submillisecond", "0.0009", ""}, {"fractional", "0.250", "0.250"}, {"default", "", "300"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					f := downloadFixture{t, t.TempDir()}
					f.metadata(branchURL)
					if transport == "curl" {
						f.write("curl", fakeCurl, 0700)
					} else {
						f.write("timeout", fakeTimeout, 0700)
					}
					f.write(testArchive, "previous source", 0600)
					p := f.command()
					p.Env = slices.DeleteFunc(p.Env, func(entry string) bool {
						return strings.HasPrefix(entry, "DOWNLOAD_MAX_TIME=")
					})
					if tc.input != "" {
						p.Env = append(p.Env, "DOWNLOAD_MAX_TIME="+tc.input)
					}
					err := p.Run()
					if tc.want == "" {
						f.exit(p, err, true, "DOWNLOAD_MAX_TIME")
						f.absent("requests")
						f.archive("previous source")
					} else {
						f.exit(p, err, false)
						f.contents("max-time", tc.want+"\n")
						f.archive(source)
					}
				})
			}
		})
	}
}

func TestConcurrentDownloads(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, url, archive, requests string }{
		{"branch=false", releaseURL, source, request},
		{"branch=true", branchURL, "second source", request + request},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newDownloadFixture(t, tc.url)
			first := f.hold()
			second := f.command("DOWNLOAD_TEST_CONTENT=second source")
			f.contend(second)
			f.write("proceed", "", 0600)
			f.exit(first, first.Wait(), false)
			f.exit(second, second.Wait(), false)
			f.archive(tc.archive)
			f.contents("requests", tc.requests)
		})
	}
}

func TestInterruptedDownloadCanRerun(t *testing.T) {
	t.Parallel()
	for _, signal := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		t.Run(signal.String(), func(t *testing.T) {
			t.Parallel()
			f := newDownloadFixture(t, branchURL)
			first := f.hold()
			mustDownload(t, first.Process.Signal(signal))
			f.exit(first, first.Wait(), true)
			if signal == syscall.SIGKILL {
				second := f.command()
				f.contend(second)
				f.write("proceed", "", 0600)
				f.exit(second, second.Wait(), false)
			} else {
				f.run(false)
			}
			f.archive(source)
		})
	}
}

func TestTargetRequired(t *testing.T) {
	requireDownload(t, run(context.Background(), nil) != nil, "accepted a missing target")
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
				mustDownload(t, os.Remove(filepath.Join(f.root, partial, "keep")))
			} else {
				f.write(partial, "incomplete", 0600)
			}
			f.run(false)
			f.archive(source)
		})
	}
}

func TestInsecureRefreshPreservesSource(t *testing.T) {
	f := newDownloadFixture(t, branchURL)
	f.run(false)
	f.metadata(strings.Replace(branchURL, "https://", "http://", 1))
	p := f.command()
	f.exit(p, p.Run(), true, "https only")
	f.archive(source)
}

func TestDownloadHelpWithoutMetadata(t *testing.T) {
	cmd := exec.Command("go", "run", ".", "--help")
	cmd.Env = append(os.Environ(), "METADATA_PATH_OVERRIDE="+filepath.Join(t.TempDir(), "absent.json"))
	output, err := cmd.CombinedOutput()
	requireDownload(t, err == nil, "help failed: %v\n%s", err, output)
}

type redirectCase struct {
	name, path string
	requests   int32
	fails      bool
}

func TestDownloadRedirectPolicy(t *testing.T) {
	for _, transport := range []string{"curl", "wget"} {
		t.Run(transport, func(t *testing.T) {
			executable, err := exec.LookPath(transport)
			if err != nil {
				t.Skipf("requires installed %s: %v", transport, err)
			}
			path := t.TempDir()
			mustDownload(t, os.Symlink(executable, filepath.Join(path, transport)))
			cases := []redirectCase{{"direct HTTPS", "direct", 1, false}, {"HTTPS chain", "https", 3, false}, {"HTTP downgrade", "downgrade", 2, true}, {"redirect without Location", "incomplete", 1, true}, {"partial content", "partial", 1, true}}
			if transport == "wget" {
				cases = wgetCases(t, executable, path)
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					checkDownloadRedirect(t, transport, path, tc)
				})
			}
		})
	}
}

func wgetCases(t *testing.T, executable, path string) []redirectCase {
	t.Helper()
	for _, helper := range []string{"timeout", "gtimeout", "ssl_client", "openssl"} {
		if tool, err := exec.LookPath(helper); err == nil {
			mustDownload(t, os.Symlink(tool, filepath.Join(path, helper)))
		}
	}
	_, timeoutErr := os.Stat(filepath.Join(path, "timeout"))
	_, gtimeoutErr := os.Stat(filepath.Join(path, "gtimeout"))
	if timeoutErr != nil && gtimeoutErr != nil {
		t.Skip("wget fallback requires timeout or gtimeout")
	}
	help, err := exec.CommandContext(t.Context(), executable, "--help").CombinedOutput()
	if len(bytes.TrimSpace(help)) == 0 {
		t.Skipf("cannot read wget's supported options: %v", err)
	}
	if !bytes.Contains(help, []byte("--max-redirect")) {
		return []redirectCase{{"unsupported policy", "direct", 0, true}}
	}
	return []redirectCase{{"direct HTTPS", "direct", 1, false}, {"redirect refused", "https", 1, true}, {"downgrade refused", "downgrade", 1, true}, {"partial content", "partial", 1, true}}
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
	secure := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpsRequests.Add(1)
		switch r.URL.Path {
		case branchPath + "https", branchPath + "downgrade":
			http.Redirect(w, r, "/hop/"+strings.TrimPrefix(r.URL.Path, branchPath), http.StatusFound)
		case "/hop/https":
			http.Redirect(w, r, "/archive", http.StatusFound)
		case "/hop/downgrade":
			http.Redirect(w, r, clear.URL+"/archive", http.StatusFound)
		case branchPath + "direct", "/archive":
			_, _ = w.Write([]byte(downloaded))
		case branchPath + "incomplete":
			w.WriteHeader(http.StatusFound)
			_, _ = w.Write([]byte("redirect response"))
		case branchPath + "partial":
			w.Header().Set("Content-Range", "bytes 0-6/13")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("partial"))
		default:
			http.NotFound(w, r)
		}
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
	p := f.command("PATH="+path, "CURL_HOME="+f.root, "CURL_CA_BUNDLE="+caPath, "WGETRC="+filepath.Join(f.root, "wgetrc"), "NO_PROXY=*", "no_proxy=*", "http_proxy=", "https_proxy=", "DOWNLOAD_CONNECT_TIMEOUT=3", "DOWNLOAD_MAX_TIME=5")
	want := downloaded
	var diagnostics []string
	if tc.fails {
		want = previous
		if transport == "wget" {
			diagnostics = []string{"--max-redirect=0", "Use curl"}
		}
	}
	f.exit(p, p.Run(), tc.fails, diagnostics...)
	f.archive(want)
	requireDownload(t, httpsRequests.Load() == tc.requests, "HTTPS requests = %d, want %d", httpsRequests.Load(), tc.requests)
	requireDownload(t, httpRequests.Load() == 0, "HTTP requests = %d, want 0", httpRequests.Load())
	requireDownload(t, tc.requests != 0 || tlsConnections.Load() == 0, "HTTPS connections = %d, want 0", tlsConnections.Load())
}
