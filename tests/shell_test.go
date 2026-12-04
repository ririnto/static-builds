package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type taskFixture struct {
	root string
	env  []string
}

func newTaskFixture(t *testing.T, files ...string) taskFixture {
	t.Helper()
	env := slices.DeleteFunc(os.Environ(), func(variable string) bool { return strings.HasPrefix(variable, "GIT_") })
	fixture := taskFixture{t.TempDir(), append(env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "METADATA_PATH_OVERRIDE=")}
	for _, name := range append([]string{"Taskfile.yaml", "go.mod", "go.sum"}, files...) {
		source, err := os.ReadFile(filepath.Join("..", name))
		if err != nil {
			t.Fatal(err)
		}
		fixture.write(t, name, source)
	}
	mustRunFixtureCommand(t, fixture.command(t, "git", "init", "-q"))
	return fixture
}

func (fixture taskFixture) write(t *testing.T, name string, data []byte) {
	t.Helper()
	path := filepath.Join(fixture.root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func mustRunFixtureCommand(t *testing.T, command *exec.Cmd) {
	t.Helper()
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%v: %v\n%s", command.Args, err, output)
	}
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
	fixture := newTaskFixture(t, ".editorconfig")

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
	mustRunFixtureCommand(t, fixture.task(t, "shfmt", "--", "-d"))

	fixture.write(t, "output.sh", []byte(controls+`printf 'Ready\n'
printf '%s\n' "All done"
`))
	output, err := fixture.task(t, "shfmt", "--", "-d").CombinedOutput()
	if err == nil {
		t.Fatalf("expected the shell check to fail for ordinary printf lines:\n%s", output)
	}
	if strings.Count(string(output), "R32/prefer-echo") != 2 ||
		!strings.Contains(string(output), "output.sh:13: R32/prefer-echo") ||
		!strings.Contains(string(output), "output.sh:14: R32/prefer-echo") {
		t.Fatalf("expected diagnostics for both ordinary printf lines:\n%s", output)
	}
}
