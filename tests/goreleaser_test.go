package tests

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestGoReleaserRequiresSubcommandBeforeOptions(t *testing.T) {
	t.Parallel()

	const tag = "node-exporter-preflight"
	const archive = "dist/packages/node-exporter-" + tag + ".tgz"
	snapshot := []string{"--clean", "--snapshot", "--skip=publish,validate"}
	env := slices.DeleteFunc(os.Environ(), func(variable string) bool {
		return strings.HasPrefix(variable, "GIT_")
	})
	env = append(env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "TAG="+tag, "METADATA_PATH_OVERRIDE=")
	for _, test := range []struct {
		name string
		args []string
	}{
		{name: "release options without subcommand", args: snapshot},
		{name: "global option before release", args: append([]string{"--verbose", "release"}, snapshot...)},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			checkout := t.TempDir()
			write := func(name string, data []byte) {
				t.Helper()
				path := filepath.Join(checkout, name)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			for _, name := range []string{"Taskfile.yaml", ".goreleaser.yaml", "go.mod", "go.sum", "metadata.json"} {
				data, err := os.ReadFile(filepath.Join("..", name))
				if err != nil {
					t.Fatal(err)
				}
				write(name, data)
			}
			for _, dir := range []string{"cmd/metadata", "internal/metadata"} {
				if err := os.CopyFS(filepath.Join(checkout, dir), os.DirFS(filepath.Join("..", dir))); err != nil {
					t.Fatal(err)
				}
			}
			write("dist/node-exporter/LICENSE", []byte("test license"))
			write("dist/node-exporter/bin/node_exporter", []byte("test binary"))

			run := func(name string, args ...string) ([]byte, error) {
				command := exec.CommandContext(t.Context(), name, args...)
				command.Dir = checkout
				command.Env = env
				return command.CombinedOutput()
			}
			for _, args := range [][]string{
				{"init", "-q"},
				{"-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "Fixture", "--allow-empty"},
			} {
				if output, err := run("git", args...); err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, output)
				}
			}
			output, err := run("go", append([]string{"tool", "task", "goreleaser", "--", "node-exporter"}, test.args...)...)
			if exitErr, ok := errors.AsType[*exec.ExitError](err); !ok || exitErr.ExitCode() != 201 {
				t.Errorf("GoReleaser task exit = %v, want exit status 201\n%s", err, output)
			}
			for _, name := range []string{archive, archive + ".sha256"} {
				if _, err := os.Lstat(filepath.Join(checkout, name)); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("expected %s to be absent, stat returned %v", name, err)
				}
			}
		})
	}
}
