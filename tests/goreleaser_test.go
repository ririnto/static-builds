package tests

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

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
			fixture := newTaskFixture(t, ".goreleaser.yaml", "metadata.json")
			fixture.env = append(fixture.env, "TAG="+tag)
			for _, dir := range []string{"cmd/metadata", "internal/metadata"} {
				if err := os.CopyFS(filepath.Join(fixture.root, dir), os.DirFS(filepath.Join("..", dir))); err != nil {
					t.Fatal(err)
				}
			}
			for _, name := range []string{"LICENSE", "NOTICE", "bin/node_exporter"} {
				fixture.write(t, "dist/node-exporter/"+name, []byte("fixture payload"))
			}
			fixture.mustRun(t, "git", "init", "-q")
			fixture.mustRun(t, "git", "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "Fixture", "--allow-empty")
			args := append([]string{"tool", "task", "goreleaser", "--", "node-exporter"}, test.args...)
			output, err := fixture.run(t, "go", args...)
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
