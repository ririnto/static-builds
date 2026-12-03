package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestManifestQueries(t *testing.T) {
	dir := t.TempDir()
	manifest := filepath.Join(dir, "metadata.json")
	if err := os.WriteFile(manifest, []byte(`{"healthcheck":{"tag_prefix":"nginx-healthcheck","version_env_var":"NGINX_VERSION","env":{"NGINX_VERSION":"1.30.6","SECOND":"ordered"},"release_files":["sbin/nginx","conf"],"downloads":[{"url":"https://example.invalid/nginx-{NGINX_VERSION}.tar.gz","name":"nginx-{NGINX_VERSION}.tar.gz"}]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "metadata.exe")
	if output, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build metadata: %v\n%s", err, output)
	}
	readOnly, err := os.Open(manifest)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := readOnly.Close(); err != nil {
			t.Error(err)
		}
	})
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
			args := []string{test.query, test.argument}
			output, err := command(t, manifest, args...).Output()
			if err != nil || string(output) != test.want {
				t.Fatalf("stdout = %q, error = %v; want %q", output, err, test.want)
			}
			denied := command(t, manifest, args...)
			denied.Stdout = readOnly
			requireMetadataExit(t, denied.Run())
		})
	}
	t.Run("unknown target", func(t *testing.T) {
		output, err := command(t, manifest, "get-env", "unknown").CombinedOutput()
		requireMetadataExit(t, err)
		if !bytes.Contains(output, []byte("unknown target 'unknown'")) {
			t.Fatalf("missing unknown-target diagnostic: %s", output)
		}
	})
	t.Run("help without metadata", func(t *testing.T) {
		output, err := command(t, filepath.Join(dir, "absent.json"), "--help").Output()
		if err != nil || !bytes.HasPrefix(output, []byte("Usage: metadata ")) {
			t.Fatalf("help output = %q, error = %v; want metadata usage", output, err)
		}
	})
}

func requireMetadataExit(t *testing.T, err error) {
	t.Helper()
	if exitErr, ok := errors.AsType[*exec.ExitError](err); !ok || exitErr.ExitCode() != 1 {
		t.Fatalf("metadata command = %v, want exit status 1", err)
	}
}
