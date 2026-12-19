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
	canonical := "httpd-" + versions[httpd]
	tag := canonical + "-1"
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
		{name: "httpd canonical tag", tag: canonical, policy: "on_success"},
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

func TestGitLabPackagesAffectedTargets(t *testing.T) {
	t.Parallel()
	fixture := newTaskFixture(t, "metadata.json", ".gitlab/ci/package-pipeline.gitlab-ci.jsonnet", ".gitlab/ci/render-package-pipeline.sh")
	commit := func() string {
		t.Helper()
		mustRunFixtureCommand(t, fixture.command(t, "git", "add", "."))
		mustRunFixtureCommand(t, fixture.command(t, "git", "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "Fixture"))
		output, err := fixture.command(t, "git", "rev-parse", "HEAD").Output()
		require.NoError(t, err)
		return strings.TrimSpace(string(output))
	}
	base := commit()
	fixture.write(t, "nginx/glibc.Dockerfile", []byte("FROM scratch\n"))
	current := commit()
	fixture.write(t, "nginx/README.md", []byte("# Notes\n"))
	docs := commit()
	for _, scenario := range []struct {
		name, base, head, source, target string
	}{
		{"glibc change", base, current, "push", "nginx"},
		{"documentation only", current, docs, "push", ""},
		{"manual pipeline", current, docs, "web", ""},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			command := fixture.command(t, "sh", ".gitlab/ci/render-package-pipeline.sh")
			command.Env = append(command.Env,
				"CI_SERVER_FQDN=gitlab.example.com", "CI_PROJECT_PATH=example/project", "CI_COMMIT_REF_NAME=main",
				"CI_COMMIT_BRANCH=main", "CI_DEFAULT_BRANCH=main", "CI_COMMIT_TAG=",
				"CI_PIPELINE_SOURCE="+scenario.source, "CI_COMMIT_BEFORE_SHA="+scenario.base, "CI_COMMIT_SHA="+scenario.head)
			stdout, err := command.CombinedOutput()
			require.NoError(t, err, "%s", stdout)
			var pipeline struct {
				Include []struct {
					Inputs struct {
						Target string `yaml:"target"`
					} `yaml:"inputs"`
				} `yaml:"include"`
				NoAffected struct {
					Script []string `yaml:"script"`
				} `yaml:"no-affected-packages"`
			}
			require.NoError(t, yaml.Unmarshal(stdout, &pipeline))
			switch {
			case scenario.source == "web":
				require.Greater(t, len(pipeline.Include), 1)
			case scenario.target != "":
				require.Len(t, pipeline.Include, 1)
				require.Equal(t, scenario.target, pipeline.Include[0].Inputs.Target)
			default:
				require.Empty(t, pipeline.Include)
				require.Equal(t, []string{`echo "No affected packages."`}, pipeline.NoAffected.Script)
			}
		})
	}
}
