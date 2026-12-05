package tests

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func newPackageFixture(t *testing.T, tag string) taskFixture {
	t.Helper()
	fixture := newTaskFixture(t, ".goreleaser.yaml", "metadata.json")
	fixture.env = append(fixture.env, "TAG="+tag)
	for _, dir := range []string{"cmd/metadata", "internal/metadata"} {
		if err := os.CopyFS(filepath.Join(fixture.root, dir), os.DirFS(filepath.Join("..", dir))); err != nil {
			t.Fatal(err)
		}
	}
	mustRunFixtureCommand(t, fixture.command(t, "git", "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "Fixture", "--allow-empty"))
	return fixture
}

func TestGoReleaserRequiresSubcommandBeforeOptions(t *testing.T) {
	t.Parallel()
	const tag = "node-exporter-preflight"
	const archive = "dist/packages/node-exporter-" + tag + ".tgz"
	snapshot := []string{"--clean", "--snapshot", "--skip=publish,validate"}
	for _, test := range []struct {
		name string
		args []string
	}{
		{"release options without subcommand", snapshot},
		{"global option before release", append([]string{"--verbose", "release"}, snapshot...)},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			fixture := newPackageFixture(t, tag)
			for _, name := range []string{"LICENSE", "NOTICE", "bin/node_exporter"} {
				fixture.write(t, "dist/node-exporter/"+name, []byte("fixture payload"))
			}
			output, err := fixture.task(t, append([]string{"goreleaser", "--", "node-exporter"}, test.args...)...).CombinedOutput()
			if exitErr, ok := errors.AsType[*exec.ExitError](err); !ok || exitErr.ExitCode() != 201 ||
				!bytes.Contains(output, []byte("Pass global options after the command")) {
				t.Errorf("GoReleaser task exit = %v, want exit status 201 and an argument-order diagnostic\n%s", err, output)
			}
			for _, name := range []string{archive, archive + ".sha256"} {
				if _, err := os.Lstat(filepath.Join(fixture.root, name)); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("expected %s to be absent, stat returned %v", name, err)
				}
			}
		})
	}
}

func TestApacheHTTPdSnapshotIncludesPipedLogging(t *testing.T) {
	t.Parallel()
	const tag = "httpd-preflight"
	const target = "apache-httpd"
	const output = "dist/" + target + "/"
	fixture := newPackageFixture(t, tag)
	for _, name := range []string{"bin/httpd", "bin/rotatelogs", "bin/unlisted"} {
		fixture.write(t, output+name, []byte(name))
		if err := os.Chmod(filepath.Join(fixture.root, output+name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	fixture.write(t, "dist/packages/stale", nil)
	mustRunFixtureCommand(t, fixture.task(t, "goreleaser", "--", target, "release", "--clean", "--snapshot", "--skip=publish,validate"))
	if _, err := os.Stat(filepath.Join(fixture.root, "dist/packages/stale")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stale package output: %v, want it removed", err)
	}
	if _, err := os.Stat(filepath.Join(fixture.root, output, "bin/unlisted")); err != nil {
		t.Errorf("packaging removed existing target output: %v", err)
	}
	file, err := os.Open(filepath.Join(fixture.root, "dist/packages", target+"-"+tag+".tgz"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})
	compressed, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := compressed.Close(); err != nil {
			t.Error(err)
		}
	})
	archive := tar.NewReader(compressed)
	var files []string
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Typeflag == tar.TypeDir {
			continue
		}
		files = append(files, header.Name)
		if header.Typeflag != tar.TypeReg || header.Mode&0100 == 0 {
			t.Errorf("%s: want a regular executable archive entry", header.Name)
		}
		body, err := io.ReadAll(archive)
		if err != nil || string(body) != header.Name {
			t.Errorf("%s: archive payload = %q, error = %v", header.Name, body, err)
		}
	}
	slices.Sort(files)
	if !slices.Equal(files, []string{"bin/httpd", "bin/rotatelogs"}) {
		t.Errorf("Apache HTTPd archive contents = %v, want httpd and rotatelogs", files)
	}
}
