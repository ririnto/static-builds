package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type taskFixture struct {
	root string
	env  []string
}

func newTaskFixture(t *testing.T, files ...string) taskFixture {
	t.Helper()
	env := slices.DeleteFunc(os.Environ(), func(variable string) bool { return strings.HasPrefix(variable, "GIT_") })
	fixture := taskFixture{t.TempDir(), append(env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "METADATA_PATH_OVERRIDE=")}
	for name := range slices.Values(append([]string{"Taskfile.yaml", "go.mod", "go.sum"}, files...)) {
		source, err := os.ReadFile(filepath.Join("..", name))
		require.NoError(t, err)
		fixture.write(t, name, source)
	}
	mustRunFixtureCommand(t, fixture.command(t, "git", "init", "-q"))
	return fixture
}

func (fixture taskFixture) write(t *testing.T, name string, data []byte) {
	t.Helper()
	path := filepath.Join(fixture.root, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, data, 0600))
}

func mustRunFixtureCommand(t *testing.T, command *exec.Cmd) {
	t.Helper()
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%v\n%s", command.Args, output)
}

func (fixture taskFixture) command(t *testing.T, name string, args ...string) *exec.Cmd {
	command := exec.CommandContext(t.Context(), name, args...)
	command.Dir, command.Env = fixture.root, fixture.env
	return command
}

func (fixture taskFixture) task(t *testing.T, args ...string) *exec.Cmd {
	return fixture.command(t, "go", append([]string{"tool", "task"}, args...)...)
}

func TestShellCheckPrefersEchoForPlainOutput(t *testing.T) {
	t.Parallel()
	fixture := newTaskFixture(t, ".editorconfig", "rules/prefer-echo.jsonnet")

	const controls = `echo 'Ready'
printf '%s' 'Ready'
printf 'Ready\tset\n'
printf 'Value: %d\n' 7
printf '%s\n' "$message"
printf '%s\n' '-n'
printf '%s\n' 'a\b'
printf -- 'Ready\n'
printf 'Ready\n' >"$output"
cat <<'OUTPUT'
printf 'Ready\n'
OUTPUT
`
	fixture.write(t, "output.sh", []byte(controls))
	mustRunFixtureCommand(t, fixture.command(t, "git", "add", "--", "output.sh"))
	mustRunFixtureCommand(t, fixture.task(t, "check:shfmt"))

	fixture.write(t, "output.sh", []byte(controls+`printf 'Ready\n'
printf '%s\n' "All done"
`))
	output, err := fixture.task(t, "check:shfmt").CombinedOutput()
	require.Error(t, err, "ordinary printf lines passed the shell check: %s", output)
	require.Equal(t, 2, strings.Count(string(output), "R32/prefer-echo"), "%s", output)
	require.Contains(t, string(output), "output.sh:13: R32/prefer-echo")
	require.Contains(t, string(output), "output.sh:14: R32/prefer-echo")
}

func TestShellPolicyFormatting(t *testing.T) {
	t.Parallel()
	fixture := newTaskFixture(t, ".gitlab/ci/package-pipeline.gitlab-ci.jsonnet")
	const policy = "rules/prefer-echo.jsonnet"
	unformatted := []byte("{  }\n")
	fixture.write(t, policy, unformatted)
	mustRunFixtureCommand(t, fixture.command(t, "git", "add", "--", ".gitlab/ci/package-pipeline.gitlab-ci.jsonnet", policy))

	output, err := fixture.task(t, "check:jsonnetfmt").CombinedOutput()
	require.Error(t, err, "%s", output)
	require.Contains(t, string(output), policy)
	content, err := os.ReadFile(filepath.Join(fixture.root, policy))
	require.NoError(t, err)
	require.Equal(t, unformatted, content)

	mustRunFixtureCommand(t, fixture.task(t, "fix:jsonnetfmt"))
	mustRunFixtureCommand(t, fixture.task(t, "check:jsonnetfmt"))
}
