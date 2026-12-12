package tests

import (
	"os"
	"os/exec"
	"path/filepath"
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
