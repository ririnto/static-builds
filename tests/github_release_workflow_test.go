package tests

import (
	"os"
	"slices"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/ririnto/static-builds/internal/metadata"
)

func TestGitHubReleaseTagFiltersMatchManifest(t *testing.T) {
	t.Parallel()
	const workflowPath = "../.github/workflows/release-from-tag.yml"
	source, err := os.ReadFile(workflowPath)
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		On struct {
			Push struct {
				Tags []string `yaml:"tags"`
			} `yaml:"push"`
		} `yaml:"on"`
	}
	if err := yaml.Unmarshal(source, &workflow); err != nil {
		t.Fatal(err)
	}
	manifest, err := metadata.Load("../metadata.json")
	if err != nil {
		t.Fatal(err)
	}
	want := make([]string, 0, len(manifest.Targets))
	for _, target := range manifest.Targets {
		prefix, err := target.Prefix()
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, prefix+"-*")
	}
	got := workflow.On.Push.Tags
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("%s: on.push.tags = %q, want %q from metadata.json", workflowPath, got, want)
	}
}
