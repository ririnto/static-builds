package main

import (
	"archive/tar"
	"bytes"
	"cmp"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

	for test := range slices.Values([]struct{ query, argument, want string }{
		{"get-env", "healthcheck", "NGINX_VERSION=1.30.6\nSECOND=ordered\n"},
		{"get-official-version", "healthcheck", "1.30.6\n"},
		{"get-tag-prefix", "healthcheck", "nginx-healthcheck\n"},
		{"get-target-from-tag", "nginx-healthcheck-1.30.6", "healthcheck\n"},
		{"get-target-from-tag", "nginx-healthcheck-1.30.6-0.2.7-1", "healthcheck\n"},
		{"get-release-files", "healthcheck", "sbin/nginx\nconf\n"},
		{"get-downloads", "healthcheck", "https://example.invalid/nginx-1.30.6.tar.gz\tnginx-1.30.6.tar.gz\n"},
	}) {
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
	t.Run("offline release check", func(t *testing.T) {
		t.Parallel()
		const releaseMetadata = `{"nginx":{"version_env_var":"VERSION","env":{"VERSION":"1.30.7"},"release_files":["bin/tool","LICENSE"]},"nginx-healthcheck":{"version_env_var":"VERSION","env":{"VERSION":"1.30.7"},"release_files":["bin/tool","LICENSE"]}}`
		const filename = "nginx-local.tgz"
		const healthcheck = "nginx-healthcheck-local.tgz"
		valid := releaseArchive(t, "bin/tool", "LICENSE")
		incomplete := releaseArchive(t, "bin/tool")
		for test := range slices.Values([]struct {
			name, target, filename, metadata, checksum, wantError string
			omitChecksum                                          bool
			payload                                               []byte
			args                                                  []string
		}{
			{name: "valid archive", target: "nginx", filename: filename, payload: valid},
			{name: "reordered members", target: "nginx", filename: filename, payload: releaseArchive(t, "LICENSE", "bin/tool")},
			{name: "version archive", target: "nginx", filename: "1.30.7.tgz", payload: valid},
			{name: "published musl archive", target: "nginx", filename: "1.30.7-musl.tgz", payload: valid},
			{name: "shared version archive", target: "nginx-healthcheck", filename: "1.30.7.tgz", payload: valid},
			{name: "wrong version", target: "nginx", filename: "1.30.8.tgz", payload: valid, wantError: "expected archive"},
			{name: "longest target", target: "nginx-healthcheck", filename: healthcheck, payload: valid},
			{name: "missing archive", target: "nginx", filename: filename, wantError: filename},
			{name: "missing sidecar", target: "nginx", filename: filename, payload: valid, omitChecksum: true, wantError: ".sha256"},
			{name: "checksum mismatch", target: "nginx", filename: filename, payload: valid, checksum: fmt.Sprintf("%064x", 0), wantError: "checksum mismatch"},
			{name: "checksum mismatch precedes content errors", target: "nginx", filename: filename, payload: []byte("corrupt archive"), checksum: fmt.Sprintf("%064x", 0), wantError: "checksum mismatch"},
			{name: "extra newline", target: "nginx", filename: filename, payload: valid, checksum: fmt.Sprintf("%x\n", sha256.Sum256(valid)), wantError: "invalid checksum"},
			{name: "corrupt archive", target: "nginx", filename: filename, payload: []byte("corrupt archive"), wantError: "gzip header"},
			{name: "truncated gzip", target: "nginx", filename: filename, payload: valid[:len(valid)-1], wantError: "gzip"},
			{name: "second stream", target: "nginx", filename: filename, payload: bytes.Repeat(valid, 2), wantError: "unexpected data"},
			{name: "duplicate member", target: "nginx", filename: filename, payload: releaseArchive(t, "bin/tool", "bin/tool", "LICENSE"), wantError: "duplicate archive member"},
			{name: "unexpected member", target: "nginx", filename: filename, payload: releaseArchive(t, "bin/tool", "LICENSE", "extra.txt"), wantError: "unexpected archive member"},
			{name: "missing member", target: "nginx", filename: filename, payload: incomplete, wantError: `missing archive member "LICENSE"`},
			{name: "first missing member follows metadata order", target: "nginx", filename: filename, payload: releaseArchive(t), wantError: `missing archive member "bin/tool"`},
			{name: "trailing data precedes missing member", target: "nginx", filename: filename, payload: append(bytes.Clone(incomplete), 0), wantError: "unexpected data after gzip stream"},
			{name: "wrong target", target: "nginx", filename: healthcheck, payload: valid, wantError: "belongs to target"},
			{name: "ambiguous target", target: "nginx", filename: filename, metadata: `{"nginx":{},"nginx":{}}`, payload: valid, wantError: "ambiguous target"},
			{name: "duplicate metadata", target: "nginx", filename: filename, metadata: `{"nginx":{"release_files":["bin/tool","LICENSE","LICENSE"]}}`, payload: valid, wantError: "duplicate release metadata"},
			{name: "invalid path", target: "nginx", filename: filename, metadata: `{"nginx":{"release_files":["../tool"]}}`, payload: releaseArchive(t, "../tool"), wantError: "invalid release metadata path"},
			{name: "unknown target", target: "unknown", filename: filename, payload: valid, wantError: "unknown target"},
			{name: "empty tag", target: "nginx", filename: "nginx-.tgz", payload: valid, wantError: "expected archive"},
			{name: "extra argument", args: []string{"check-release", "nginx", filename, "extra"}, wantError: "extra"},
			{name: "missing archive argument", args: []string{"check-release", "nginx"}, wantError: "usage: metadata check-release"},
			{name: "extra query argument", args: []string{"get-env", "nginx", filename}, wantError: "unexpected archive argument"},
		}) {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				metadataPath := filepath.Join(dir, "metadata.json")
				metadata := cmp.Or(test.metadata, releaseMetadata)
				require.NoError(t, os.WriteFile(metadataPath, []byte(metadata), 0600))
				archivePath := filepath.Join(dir, test.filename)
				args := test.args
				if args == nil {
					args = []string{"check-release", test.target, archivePath}
					if test.payload != nil {
						require.NoError(t, os.WriteFile(archivePath, test.payload, 0600))
					}
					if !test.omitChecksum {
						checksum := cmp.Or(test.checksum, fmt.Sprintf("%x", sha256.Sum256(test.payload)))
						require.NoError(t, os.WriteFile(archivePath+".sha256", []byte(checksum), 0600))
					}
				}
				cmd := command(t, metadataPath, args...)
				var stderr bytes.Buffer
				cmd.Stderr = &stderr
				output, err := cmd.Output()
				if test.wantError != "" {
					require.Empty(t, output)
					requireMetadataExit(t, err)
					require.Contains(t, stderr.String(), test.wantError)
					return
				}
				require.NoError(t, err)
				require.Empty(t, stderr.String())
				require.Equal(t, "verified "+archivePath+"\n", string(output))
			})
		}
	})
}

func releaseArchive(t *testing.T, names ...string) []byte {
	t.Helper()
	var archive bytes.Buffer
	gzipWriter := gzip.NewWriter(&archive)
	tarWriter := tar.NewWriter(gzipWriter)
	for name := range slices.Values(names) {
		data := []byte(name)
		require.NoError(t, tarWriter.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(data)), Typeflag: tar.TypeReg}))
		_, err := tarWriter.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, tarWriter.Close())
	require.NoError(t, gzipWriter.Close())
	return archive.Bytes()
}

func requireMetadataExit(t *testing.T, err error) {
	t.Helper()
	var exitErr *exec.ExitError
	require.ErrorAs(t, err, &exitErr)
	require.Equal(t, 1, exitErr.ExitCode())
}
