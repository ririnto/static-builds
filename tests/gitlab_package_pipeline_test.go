package tests

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/ririnto/static-builds/internal/metadata"
)

func TestGitLabPackagePipeline(t *testing.T) {
	t.Parallel()
	manifest, err := metadata.Load("../metadata.json")
	require.NoError(t, err)
	versions := make(map[string]string, len(manifest.Targets))
	for _, target := range manifest.Targets {
		version, err := target.OfficialVersion()
		require.NoError(t, err)
		versions[target.Name] = version
	}
	const httpd = "apache-httpd"
	tag := "httpd-" + versions[httpd] + "-1"
	fixture := taskFixture{root: "..", env: append(os.Environ(), "METADATA_PATH_OVERRIDE=")}
	for _, scenario := range []struct {
		name, branch, tag, suffix, policy, wantError string
	}{
		{name: "main", branch: "main", policy: "manual"},
		{name: "feature", branch: "feature/package-smoke", suffix: "-beta", policy: "manual"},
		{name: "plain", branch: "plain", suffix: "-beta", policy: "manual"},
		{name: "nested", branch: "codex/topic", suffix: "-beta", policy: "manual"},
		{name: "no branch", policy: "manual"},
		{name: "httpd tag", tag: tag, policy: "on_success"},
		{name: "tag without target", tag: tag, wantError: "release tags require one target"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()
			target := ""
			packages := make(map[string]string, len(versions))
			switch {
			case scenario.tag == "":
				for target, version := range versions {
					packages[target] = target + "-" + version + scenario.suffix
				}
			case scenario.wantError == "":
				stdout, err := fixture.task(t, "manifest", "--", "get-target-from-tag", scenario.tag).Output()
				target = strings.TrimSpace(string(stdout))
				require.NoError(t, err)
				require.Equal(t, httpd, target, scenario.tag)
				packages[httpd] = scenario.tag
			}

			stdout, err := fixture.task(t, "jsonnet", "--", "-S", "--ext-str", "branch="+scenario.branch,
				"--ext-str", "target="+target, "--ext-str", "component_ref=gitlab.example.com/group/project/static-release@test",
				"--tla-str", "release_tag="+scenario.tag).Output()
			if scenario.wantError != "" {
				var exitErr *exec.ExitError
				require.ErrorAs(t, err, &exitErr)
				require.Positive(t, exitErr.ExitCode())
				require.Contains(t, string(exitErr.Stderr), scenario.wantError)
				return
			}
			require.NoError(t, err)
			var pipeline struct {
				Include []struct {
					Inputs struct {
						Target     string  `yaml:"target"`
						Package    string  `yaml:"package_name"`
						ReleaseTag *string `yaml:"release_tag"`
						Policy     string  `yaml:"run_policy"`
					} `yaml:"inputs"`
				} `yaml:"include"`
			}
			require.NoError(t, yaml.Unmarshal(stdout, &pipeline))
			require.Len(t, pipeline.Include, len(packages))
			for _, item := range pipeline.Include {
				input := item.Inputs
				require.Contains(t, packages, input.Target, "unexpected or duplicate target")
				require.Equal(t, packages[input.Target], input.Package, input.Target)
				require.Equal(t, scenario.policy, input.Policy, input.Target)
				require.Equal(t, &scenario.tag, input.ReleaseTag, input.Target)
				delete(packages, input.Target)
			}
		})
	}
}
