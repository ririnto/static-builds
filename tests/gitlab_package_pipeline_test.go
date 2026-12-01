package tests

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"slices"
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
	const httpdTarget = "apache-httpd"
	httpd, err := manifest.Target(httpdTarget)
	if err != nil {
		t.Fatal(err)
	}
	httpdVersion, err := httpd.OfficialVersion()
	if err != nil {
		t.Fatal(err)
	}
	tag := "httpd-" + httpdVersion + "-1"

	mainPackages := make(map[string]string, len(manifest.Targets))
	featurePackages := make(map[string]string, len(manifest.Targets))
	for target := range slices.Values(manifest.Targets) {
		version, err := target.OfficialVersion()
		if err != nil {
			t.Fatal(err)
		}
		mainPackages[target.Name] = target.Name + "-" + version
		featurePackages[target.Name] = mainPackages[target.Name] + "-beta"
	}

	runTask := func(t *testing.T, args ...string) ([]byte, error) {
		command := exec.CommandContext(t.Context(), "go", append([]string{"tool", "task"}, args...)...)
		command.Dir = ".."
		command.Env = append(command.Environ(), "METADATA_PATH_OVERRIDE=")
		var stderr bytes.Buffer
		command.Stderr = &stderr
		output, err := command.Output()
		if err != nil {
			return nil, fmt.Errorf("go tool task %v: %w\n%s", args, err, stderr.Bytes())
		}
		return output, nil
	}
	render := func(t *testing.T, branch, target, tag string) ([]byte, error) {
		return runTask(t, "jsonnet", "--", "-S", "--ext-str", "branch="+branch,
			"--ext-str", "target="+target,
			"--ext-str", "component_ref=gitlab.example.com/group/project/static-release@test",
			"--tla-str", "release_tag="+tag)
	}

	for _, test := range []struct {
		name, branch, tag, runPolicy string
		packages                     map[string]string
	}{
		{name: "main", branch: "main", runPolicy: "manual", packages: mainPackages},
		{name: "feature", branch: "feature/package-smoke", runPolicy: "manual", packages: featurePackages},
		{name: "httpd tag", tag: tag, runPolicy: "on_success", packages: map[string]string{httpdTarget: tag}},
	} {
		t.Run(test.name, func(t *testing.T) {
			target := ""
			if test.tag != "" {
				output, err := runTask(t, "manifest", "--", "get-target-from-tag", test.tag)
				if err != nil {
					t.Fatal(err)
				}
				target = strings.TrimSpace(string(output))
				if target != httpdTarget {
					t.Fatalf("target for %q = %q, want %q", test.tag, target, httpdTarget)
				}
			}
			output, err := render(t, test.branch, target, test.tag)
			if err != nil {
				t.Fatal(err)
			}
			var pipeline struct {
				Include []struct {
					Inputs struct {
						Target      string  `yaml:"target"`
						PackageName string  `yaml:"package_name"`
						ReleaseTag  *string `yaml:"release_tag"`
						RunPolicy   string  `yaml:"run_policy"`
					} `yaml:"inputs"`
				} `yaml:"include"`
			}
			if err := yaml.Unmarshal(output, &pipeline); err != nil {
				t.Fatal(err)
			}
			if len(pipeline.Include) != len(test.packages) {
				t.Fatalf("pipeline includes %d entries, want %d", len(pipeline.Include), len(test.packages))
			}
			for entry := range slices.Values(pipeline.Include) {
				input := entry.Inputs
				packageName, ok := test.packages[input.Target]
				if !ok {
					t.Fatalf("unexpected or duplicate target %q", input.Target)
				}
				delete(test.packages, input.Target)
				if input.PackageName != packageName {
					t.Errorf("%s: package_name = %q, want %q", input.Target, input.PackageName, packageName)
				}
				if input.ReleaseTag == nil {
					t.Errorf("%s: release_tag is missing, want %q", input.Target, test.tag)
				} else if *input.ReleaseTag != test.tag {
					t.Errorf("%s: release_tag = %q, want %q", input.Target, *input.ReleaseTag, test.tag)
				}
				if input.RunPolicy != test.runPolicy {
					t.Errorf("%s: run_policy = %q, want %q", input.Target, input.RunPolicy, test.runPolicy)
				}
			}
		})
	}

	t.Run("tag without target", func(t *testing.T) {
		_, err := render(t, "", "", tag)
		if exitErr, ok := errors.AsType[*exec.ExitError](err); !ok || exitErr.ExitCode() <= 0 {
			t.Fatalf("expected the render command to exit with an error, got %v", err)
		}
	})
}
