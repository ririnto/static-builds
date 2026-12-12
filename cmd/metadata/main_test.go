package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestManifestQueries(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	manifest := filepath.Join(dir, "metadata.json")
	require.NoError(t, os.WriteFile(manifest, []byte(`{"healthcheck":{"tag_prefix":"nginx-healthcheck","version_env_var":"NGINX_VERSION","env":{"NGINX_VERSION":"1.30.6","SECOND":"ordered"},"release_files":["sbin/nginx","conf"],"downloads":[{"url":"https://example.invalid/nginx-{NGINX_VERSION}.tar.gz","name":"nginx-{NGINX_VERSION}.tar.gz"}]}}`), 0600))
	binary := filepath.Join(dir, "metadata.exe")
	output, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".").CombinedOutput()
	require.NoError(t, err, "%s", output)
	readOnly, err := os.Open(manifest)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, readOnly.Close()) })
	command := func(t *testing.T, path string, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(t.Context(), binary, args...)
		cmd.Env = append(cmd.Environ(), "METADATA_PATH_OVERRIDE="+path)
		return cmd
	}

	for _, test := range []struct{ query, argument, want string }{
		{"get-env", "healthcheck", "NGINX_VERSION=1.30.6\nSECOND=ordered\n"},
		{"get-official-version", "healthcheck", "1.30.6\n"},
		{"get-tag-prefix", "healthcheck", "nginx-healthcheck\n"},
		{"get-target-from-tag", "nginx-healthcheck-1.30.6-0.2.7-1", "healthcheck\n"},
		{"get-release-files", "healthcheck", "sbin/nginx\nconf\n"},
		{"get-downloads", "healthcheck", "https://example.invalid/nginx-1.30.6.tar.gz\tnginx-1.30.6.tar.gz\n"},
	} {
		t.Run(test.query, func(t *testing.T) {
			t.Parallel()
			args := []string{test.query, test.argument}
			output, err := command(t, manifest, args...).Output()
			require.NoError(t, err)
			require.Equal(t, test.want, string(output))
			denied := command(t, manifest, args...)
			denied.Stdout = readOnly
			requireMetadataExit(t, denied.Run())
		})
	}
	t.Run("unknown target", func(t *testing.T) {
		t.Parallel()
		output, err := command(t, manifest, "get-env", "unknown").CombinedOutput()
		requireMetadataExit(t, err)
		require.Contains(t, string(output), "unknown target 'unknown'")
	})
	t.Run("help without metadata", func(t *testing.T) {
		t.Parallel()
		output, err := command(t, filepath.Join(dir, "absent.json"), "--help").Output()
		require.NoError(t, err)
		require.True(t, bytes.HasPrefix(output, []byte("Usage: metadata ")), "%s", output)
	})
}

func requireMetadataExit(t *testing.T, err error) {
	t.Helper()
	var exitErr *exec.ExitError
	require.ErrorAs(t, err, &exitErr)
	require.Equal(t, 1, exitErr.ExitCode())
}
