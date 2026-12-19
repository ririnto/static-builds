package tests

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGoReleaserRequiresSubcommandBeforeOptions(t *testing.T) {
	t.Parallel()
	const tag = "node-exporter-preflight"
	const archive = "dist/packages/node-exporter-" + tag + ".tgz"
	fixture := newTaskFixture(t, ".goreleaser.yaml", "metadata.json")
	fixture.env = append(fixture.env, "TAG="+tag)
	for _, dir := range []string{"cmd/metadata", "internal/metadata"} {
		require.NoError(t, os.CopyFS(filepath.Join(fixture.root, dir), os.DirFS(filepath.Join("..", dir))))
	}
	for _, name := range []string{"LICENSE", "NOTICE", "bin/node_exporter"} {
		fixture.write(t, "dist/node-exporter/"+name, []byte("fixture payload"))
	}
	mustRunFixtureCommand(t, fixture.command(t, "git", "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "Fixture", "--allow-empty"))
	snapshot := []string{"--clean", "--snapshot", "--skip=publish,validate"}
	for _, test := range []struct {
		name string
		args []string
	}{
		{"release options without subcommand", snapshot},
		{"global option before release", append([]string{"--verbose", "release"}, snapshot...)},
	} {
		t.Run(test.name, func(t *testing.T) {
			output, err := fixture.task(t, append([]string{"goreleaser", "--", "node-exporter"}, test.args...)...).CombinedOutput()
			var exitErr *exec.ExitError
			require.ErrorAs(t, err, &exitErr)
			require.Equal(t, 201, exitErr.ExitCode(), "%s", output)
			require.Contains(t, string(output), "Pass global options after the command")
			for _, name := range []string{archive, archive + ".sha256"} {
				_, err := os.Lstat(filepath.Join(fixture.root, name))
				require.ErrorIs(t, err, os.ErrNotExist, "%s", name)
			}
		})
	}
}

func TestGoReleaserPublishesVersionOnlyAssets(t *testing.T) {
	t.Parallel()
	fixture := newTaskFixture(t, ".goreleaser.yaml")
	fixture.write(t, "metadata.json", []byte(`{
		"nginx":{"version_env_var":"VERSION","env":{"VERSION":"1.30.7"},"release_files":["sbin/nginx"]},
		"nginx-upstream-healthcheck":{"version_env_var":"VERSION","env":{"VERSION":"1.30.7"},"release_files":["sbin/nginx"]},
		"node-exporter":{"version_env_var":"VERSION","env":{"VERSION":"1.13.1"},"release_files":["bin/node_exporter","LICENSE","NOTICE"]}
	}`))
	for _, dir := range []string{"cmd/metadata", "internal/metadata"} {
		require.NoError(t, os.CopyFS(filepath.Join(fixture.root, dir), os.DirFS(filepath.Join("..", dir))))
	}
	mustRunFixtureCommand(t, fixture.command(t, "git", "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "Fixture", "--allow-empty"))
	mustRunFixtureCommand(t, fixture.command(t, "git", "remote", "add", "origin", "https://gitlab.com/fixture/static-builds.git"))
	var mutex sync.Mutex
	uploads := map[string][]byte{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/releases/") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method == http.MethodPut {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			mutex.Lock()
			uploads[r.URL.Path] = body
			mutex.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(server.Close)
	for _, release := range []struct {
		target, version string
		files           []string
	}{
		{"nginx", "1.30.7", []string{"sbin/nginx"}},
		{"nginx-upstream-healthcheck", "1.30.7", []string{"sbin/nginx"}},
		{"node-exporter", "1.13.1", []string{"bin/node_exporter", "LICENSE", "NOTICE"}},
	} {
		tag := release.target + "-" + release.version + "-1"
		for _, name := range release.files {
			fixture.write(t, "dist/"+release.target+"/"+name, []byte("fixture for "+release.target+"/"+name))
		}
		snapshot := fixture.task(t, "goreleaser", "--", release.target, "release", "--clean", "--snapshot", "--skip=publish,validate")
		snapshot.Env = append(snapshot.Env, "TAG="+tag, "GORELEASER_CURRENT_TAG="+tag)
		mustRunFixtureCommand(t, snapshot)
		archivePath := "dist/packages/" + release.target + "-" + tag + ".tgz"
		mustRunFixtureCommand(t, fixture.task(t, "manifest", "--", "verify-release", release.target, archivePath))
		payload, err := os.ReadFile(filepath.Join(fixture.root, archivePath))
		require.NoError(t, err)
		fixture.write(t, "input/"+release.target+".tgz", payload)
		fixture.write(t, "dist/"+release.target+"/"+release.files[0], []byte("separate musl payload"))
		musl := fixture.task(t, "goreleaser", "--", release.target, "release", "--clean", "--snapshot", "--skip=publish,validate")
		musl.Env = append(musl.Env, "TAG="+tag, "GORELEASER_CURRENT_TAG="+tag, "BUILD_LIBC=musl")
		mustRunFixtureCommand(t, musl)
		muslArchive := strings.TrimSuffix(archivePath, ".tgz") + "-musl.tgz"
		mustRunFixtureCommand(t, fixture.task(t, "manifest", "--", "verify-release", release.target, muslArchive))
		muslPayload, err := os.ReadFile(filepath.Join(fixture.root, muslArchive))
		require.NoError(t, err)
		require.NotEqual(t, payload, muslPayload)
		fixture.write(t, "input/"+release.target+"-musl.tgz", muslPayload)
		version, err := fixture.task(t, "manifest", "--", "get-official-version", release.target).Output()
		require.NoError(t, err)
		command := fixture.task(t, "goreleaser", "--", release.target, "release", "--clean", "--skip=archive,validate")
		command.Env = append(command.Env,
			"TAG="+tag, "GORELEASER_CURRENT_TAG="+tag,
			"RELEASE_ARCHIVE="+filepath.Join(fixture.root, "input", release.target+".tgz"), "RELEASE_VERSION="+strings.TrimSpace(string(version)),
			"RELEASE_MUSL_ARCHIVE="+filepath.Join(fixture.root, "input", release.target+"-musl.tgz"),
			"GORELEASER_FORCE_TOKEN=gitlab", "GITLAB_TOKEN=fixture", "CI_JOB_TOKEN=fixture",
			"CI_API_V4_URL="+server.URL+"/api/v4", "CI_SERVER_URL="+server.URL, "CI_SERVER_VERSION=18.0.0")
		mustRunFixtureCommand(t, command)
		prefix := "/api/v4/projects/fixture/static-builds/packages/generic/static-builds/" + tag + "/" + release.version + ".tgz"
		mutex.Lock()
		archive, checksum := uploads[prefix], uploads[prefix+".sha256"]
		muslPrefix := strings.TrimSuffix(prefix, ".tgz") + "-musl.tgz"
		muslUpload, muslChecksum := uploads[muslPrefix], uploads[muslPrefix+".sha256"]
		mutex.Unlock()
		require.Equal(t, payload, archive)
		require.Equal(t, fmt.Sprintf("%x", sha256.Sum256(payload)), string(checksum))
		require.Equal(t, muslPayload, muslUpload)
		require.Equal(t, fmt.Sprintf("%x", sha256.Sum256(muslPayload)), string(muslChecksum))
	}
}
