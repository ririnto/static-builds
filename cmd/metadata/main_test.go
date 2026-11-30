package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestManifestQueries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metadata.json")
	if err := os.WriteFile(path, []byte(`{"healthcheck":{"tag_prefix":"nginx-healthcheck","version_env_var":"NGINX_VERSION","env":{"NGINX_VERSION":"1.30.6"},"release_files":["sbin/nginx","conf"],"downloads":[{"url":"https://example.invalid/nginx-{NGINX_VERSION}.tar.gz","name":"nginx-{NGINX_VERSION}.tar.gz"}]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("METADATA_PATH_OVERRIDE", path)
	binary := filepath.Join(t.TempDir(), "metadata.exe")
	if output, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build metadata: %v\n%s", err, output)
	}
	for test := range slices.Values([]struct{ query, argument, want string }{
		{"get-env", "healthcheck", "NGINX_VERSION=1.30.6\n"},
		{"get-official-version", "healthcheck", "1.30.6\n"},
		{"get-tag-prefix", "healthcheck", "nginx-healthcheck\n"},
		{"get-target-from-tag", "nginx-healthcheck-1.30.6-0.2.7-1", "healthcheck\n"},
		{"get-release-files", "healthcheck", "sbin/nginx\nconf\n"},
		{"get-downloads", "healthcheck", "https://example.invalid/nginx-1.30.6.tar.gz\tnginx-1.30.6.tar.gz\n"},
	}) {
		t.Run(test.query, func(t *testing.T) {
			output := filepath.Join(t.TempDir(), "stdout")
			writable, err := os.Create(output)
			if err != nil {
				t.Fatal(err)
			}
			command := exec.CommandContext(t.Context(), binary, test.query, test.argument)
			command.Stdout = writable
			command.Stderr = os.Stderr
			err = command.Run()
			if closeErr := writable.Close(); closeErr != nil {
				t.Fatal(closeErr)
			}
			if err != nil {
				t.Fatalf("writable stdout: %v", err)
			}
			data, err := os.ReadFile(output)
			if err != nil || string(data) != test.want {
				t.Fatalf("output = %q, error = %v; want %q", data, err, test.want)
			}

			readOnly, err := os.Open(output)
			if err != nil {
				t.Fatal(err)
			}
			command = exec.CommandContext(t.Context(), binary, test.query, test.argument)
			command.Stdout = readOnly
			command.Stderr = os.Stderr
			err = command.Run()
			if closeErr := readOnly.Close(); closeErr != nil {
				t.Fatal(closeErr)
			}
			if exitErr, ok := errors.AsType[*exec.ExitError](err); !ok || exitErr.ExitCode() <= 0 {
				t.Fatalf("read-only stdout: got %v, want nonzero exit status", err)
			}
		})
	}
	if err := run([]string{"get-env", "unknown"}); err == nil {
		t.Fatal("accepted an unknown target")
	}
}

func TestMetadataHelpWithoutMetadata(t *testing.T) {
	command := exec.Command("go", "run", ".", "--help")
	command.Env = append(os.Environ(), "METADATA_PATH_OVERRIDE="+filepath.Join(t.TempDir(), "absent.json"))
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("help failed: %v\n%s", err, output)
	}
}
