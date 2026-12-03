package tests

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/ririnto/static-builds/internal/metadata"
)

func TestGitLabPackagePipeline(t *testing.T) {
	t.Parallel()
	manifest, err := metadata.Load("../metadata.json")
	if err != nil {
		t.Fatal(err)
	}
	versions := make(map[string]string, len(manifest.Targets))
	for _, target := range manifest.Targets {
		version, err := target.OfficialVersion()
		if err != nil {
			t.Fatal(err)
		}
		versions[target.Name] = version
	}
	const httpd = "apache-httpd"
	tag := "httpd-" + versions[httpd] + "-1"
	fixture := taskFixture{root: "..", env: append(os.Environ(), "METADATA_PATH_OVERRIDE=")}
	task := func(t *testing.T, args ...string) ([]byte, error) {
		return fixture.command(t, "go", append([]string{"tool", "task"}, args...)...).Output()
	}

	for _, scenario := range []struct {
		name, branch, tag, suffix, policy, wantError string
	}{
		{name: "main", branch: "main", policy: "manual"},
		{name: "feature", branch: "feature/package-smoke", suffix: "-beta", policy: "manual"},
		{name: "httpd tag", tag: tag, policy: "on_success"},
		{name: "tag without target", tag: tag, wantError: "release tags require one target"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			target := ""
			packages := make(map[string]string, len(versions))
			switch {
			case scenario.tag == "":
				for target, version := range versions {
					packages[target] = target + "-" + version + scenario.suffix
				}
			case scenario.wantError == "":
				stdout, err := task(t, "manifest", "--", "get-target-from-tag", scenario.tag)
				target = strings.TrimSpace(string(stdout))
				if err != nil || target != httpd {
					t.Fatalf("target for %q = %q, error = %v; want %q", scenario.tag, target, err, httpd)
				}
				packages[httpd] = scenario.tag
			}

			stdout, err := task(t, "jsonnet", "--", "-S", "--ext-str", "branch="+scenario.branch,
				"--ext-str", "target="+target, "--ext-str", "component_ref=gitlab.example.com/group/project/static-release@test",
				"--tla-str", "release_tag="+scenario.tag)
			if scenario.wantError != "" {
				exitErr, ok := errors.AsType[*exec.ExitError](err)
				if !ok || exitErr.ExitCode() <= 0 || !strings.Contains(string(exitErr.Stderr), scenario.wantError) {
					t.Fatalf("render error = %v; want a task exit with %q", err, scenario.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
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
			if err := yaml.Unmarshal(stdout, &pipeline); err != nil {
				t.Fatal(err)
			}
			if len(pipeline.Include) != len(packages) {
				t.Fatalf("got %d includes, want %d", len(pipeline.Include), len(packages))
			}
			for _, item := range pipeline.Include {
				input := item.Inputs
				pkg, present := packages[input.Target]
				if !present {
					t.Fatalf("unexpected or duplicate target %q", input.Target)
				}
				delete(packages, input.Target)
				if input.Package != pkg || input.Policy != scenario.policy || input.ReleaseTag == nil || *input.ReleaseTag != scenario.tag {
					t.Errorf("%s: got %v, want package_name %q, release_tag %q and run_policy %q",
						input.Target, input, pkg, scenario.tag, scenario.policy)
				}
			}
		})
	}
}
