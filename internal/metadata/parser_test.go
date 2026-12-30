package metadata_test

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ririnto/static-builds/internal/metadata"
)

func loadTestMetadata(t *testing.T, input string) (*metadata.Metadata, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "metadata.json")
	require.NoError(t, os.WriteFile(path, []byte(input), 0600))
	return metadata.Load(path)
}

func TestLoadPreservesOrderedQueries(t *testing.T) {
	t.Parallel()
	data, err := loadTestMetadata(t, `{"zeta":{"tag_prefix":"zeta","version_env_var":"VERSION","env":{"VERSION":"first","OTHER":"other","VERSION":"later"},"release_files":["sbin/zeta","conf","sbin/zeta"],"downloads":[{"url":"https://example.invalid/{VERSION}/{OTHER}/{VERSION}","name":"{VERSION}.tar.gz"},{"url":"https://example.invalid/second","name":"second.tar.gz"}]},"alpha":{"env":{"VERSION":"alpha"}},"zeta":{"env":{"VERSION":"duplicate target"}}}`)
	require.NoError(t, err)
	var names []string
	for target := range slices.Values(data.Targets) {
		names = append(names, target.Name)
	}
	require.Equal(t, []string{"zeta", "alpha", "zeta"}, names, "target order")
	target, err := data.Target("zeta")
	require.NoError(t, err)
	require.NotNil(t, target)
	entries, err := target.Environment()
	require.NoError(t, err)
	require.Equal(t, []metadata.Entry{{Key: "VERSION", Value: "first"}, {Key: "OTHER", Value: "other"}, {Key: "VERSION", Value: "later"}}, entries, "environment")
	version, err := target.OfficialVersion()
	require.NoError(t, err)
	require.Equal(t, "first", version, "version")
	files, err := target.Files()
	require.NoError(t, err)
	require.Equal(t, []string{"sbin/zeta", "conf", "sbin/zeta"}, files, "release files")
	downloads, err := target.RenderDownloads()
	require.NoError(t, err)
	require.Equal(t, []metadata.Download{{URL: "https://example.invalid/first/other/first", Name: "first.tar.gz"}, {URL: "https://example.invalid/second", Name: "second.tar.gz"}}, downloads, "downloads")
	target, err = data.Target("alpha")
	require.NoError(t, err)
	require.NotNil(t, target)
	downloads, err = target.RenderDownloads()
	require.NoError(t, err)
	require.Empty(t, downloads)
}

func TestTargetFromTag(t *testing.T) {
	t.Parallel()
	base := metadata.Target{Name: "base", TagPrefix: "nginx", VersionEnvVar: "VERSION", Env: []metadata.Entry{{Key: "VERSION", Value: "1.0.0"}}}
	healthcheck := metadata.Target{Name: "healthcheck", TagPrefix: "nginx-upstream-healthcheck", VersionEnvVar: "VERSION", Env: []metadata.Entry{{Key: "VERSION", Value: "1.0.0"}}}
	prerelease := metadata.Target{Name: "prerelease", TagPrefix: "nginx", VersionEnvVar: "VERSION", Env: []metadata.Entry{{Key: "VERSION", Value: "1.0.0-rc1"}}}
	duplicate := base
	duplicate.Env = []metadata.Entry{base.Env[0], {Key: "DUPLICATE", Value: "second"}}
	for test := range slices.Values([]struct {
		name, tag, wantErr string
		targets            []metadata.Target
		index              int
	}{
		{name: "longest prefix", targets: []metadata.Target{base, healthcheck}, tag: "nginx-upstream-healthcheck-1.0.0-1", index: 1},
		{name: "later shorter prefix", targets: []metadata.Target{healthcheck, base}, tag: "nginx-upstream-healthcheck-1.0.0-1", index: 0},
		{name: "free-form suffix", targets: []metadata.Target{base}, tag: "nginx-1.0.0-suffix.with-dashes"},
		{name: "version with a dash", targets: []metadata.Target{prerelease}, tag: "nginx-1.0.0-rc1-1"},
		{name: "canonical release", targets: []metadata.Target{base}, tag: "nginx-1.0.0"},
		{name: "canonical overlapping prefix", targets: []metadata.Target{base, healthcheck}, tag: "nginx-upstream-healthcheck-1.0.0", index: 1},
		{name: "canonical prerelease version", targets: []metadata.Target{prerelease}, tag: "nginx-1.0.0-rc1"},
		{name: "old tag format", targets: []metadata.Target{base}, tag: "nginx-1.0.0.1", wantErr: "invalid release tag"},
		{name: "empty version", targets: []metadata.Target{base}, tag: "nginx--1", wantErr: "invalid release tag"},
		{name: "empty suffix", targets: []metadata.Target{base}, tag: "nginx-1.0.0-", wantErr: "invalid release tag"},
		{name: "version mismatch", targets: []metadata.Target{base}, tag: "nginx-2.0.0-1", wantErr: "expected 'nginx-1.0.0' or 'nginx-1.0.0-<suffix>'"},
		{name: "ambiguous prefix", targets: []metadata.Target{{Name: "one", TagPrefix: "nginx"}, {Name: "two", TagPrefix: "nginx"}}, tag: "nginx-1.0.0-1", wantErr: "ambiguous tag"},
		{name: "duplicate target name", targets: []metadata.Target{base, duplicate}, tag: "nginx-1.0.0-1", index: 0},
		{name: "unknown tag", targets: []metadata.Target{{Name: "one", TagPrefix: "nginx"}}, tag: "other-1.0.0-1", wantErr: "unknown tag"},
		{name: "empty targets", tag: "nginx-1.0.0-1", wantErr: "unknown tag"},
	}) {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			data := metadata.Metadata{Targets: test.targets}
			target, err := data.TargetFromTag(test.tag)
			if test.wantErr != "" {
				require.ErrorContains(t, err, test.wantErr)
				require.Nil(t, target)
				return
			}
			require.NoError(t, err)
			require.Equal(t, &test.targets[test.index], target, "target")
		})
	}
}

func TestTargetFromTagEnumeratedLongestPrefixes(t *testing.T) {
	t.Parallel()
	const tag = "a-b-c-1"
	options := []struct{ name, prefix string }{
		{"short", "a"},
		{"middle", "a-b"},
		{"long", "a-b-c"},
		{"other-long", "a-b-c"},
		{"other-middle", "a-b"},
		{"nonmatching", "a-b-c-1x"},
	}
	combinations := 1
	for size := 0; size <= 4; size++ {
		for sequence := 0; sequence < combinations; sequence++ {
			var data metadata.Metadata
			var matching []int
			digits := sequence
			for index := 0; index < size; index++ {
				option := options[digits%len(options)]
				digits /= len(options)
				version, matches := strings.CutPrefix(tag, option.prefix+"-")
				data.Targets = append(data.Targets, metadata.Target{
					Name: option.name, TagPrefix: option.prefix, VersionEnvVar: "VERSION",
					Env: []metadata.Entry{{Key: "VERSION", Value: version}},
				})
				if matches {
					matching = append(matching, index)
				}
			}
			actual, err := data.TargetFromTag(tag)
			if len(matching) == 0 {
				require.ErrorContains(t, err, "unknown tag")
				require.Nil(t, actual)
			} else {
				slices.SortStableFunc(matching, func(a, b int) int {
					return cmp.Compare(len(data.Targets[b].TagPrefix), len(data.Targets[a].TagPrefix))
				})
				best := &data.Targets[matching[0]]
				ambiguous := slices.ContainsFunc(matching[1:], func(index int) bool {
					candidate := data.Targets[index]
					return len(candidate.TagPrefix) == len(best.TagPrefix) && candidate.Name != best.Name
				})
				if ambiguous {
					require.ErrorContains(t, err, "ambiguous tag")
					require.Nil(t, actual)
				} else {
					require.NoError(t, err)
					require.Same(t, best, actual)
				}
			}
		}
		combinations *= len(options)
	}
}

func TestLoadRejectsInvalidMetadata(t *testing.T) {
	t.Parallel()
	for test := range slices.Values([]struct {
		name, input, wantErr string
	}{
		{"empty document", `{}`, "non-empty object"},
		{"invalid target", `{"valid":{"env":{"VERSION":"1"}},"invalid":[]}`, "entries must be objects"},
		{"invalid environment", `{"target":{"env":[]}}`, "malformed env object"},
		{"non-string environment", `{"target":{"env":{"VERSION":1}}}`, "expected string"},
		{"invalid download fields", `{"target":{"downloads":[{"url":"https://example.invalid"}]}}`, "invalid download fields in entry #1"},
		{"invalid second download", `{"target":{"downloads":[{"url":"https://example.invalid","name":"source"},false]}}`, "invalid download entry #2"},
		{"trailing content", `{"target":{}} {}`, "unexpected trailing content"},
		{"unicode in ignored field", `{"target":{"ignored":"\u0061"}}`, "unsupported unicode escape"},
	}) {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			data, err := loadTestMetadata(t, test.input)
			require.ErrorContains(t, err, test.wantErr)
			require.Nil(t, data)
		})
	}
}

func TestDownloadPlaceholderErrors(t *testing.T) {
	t.Parallel()
	first := metadata.Download{URL: "{VERSION}", Name: "first"}
	for test := range slices.Values([]struct {
		name, wantErr string
		downloads     []metadata.Download
	}{
		{name: "unknown URL placeholder", downloads: []metadata.Download{{URL: "{MISSING}", Name: "source"}}, wantErr: "downloads[1].url"},
		{name: "unknown second name placeholder", downloads: []metadata.Download{first, {URL: "{VERSION}", Name: "{MISSING}"}}, wantErr: "downloads[2].name"},
	}) {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			target := metadata.Target{Name: "target", Env: []metadata.Entry{{Key: "VERSION", Value: "1"}}, Downloads: test.downloads}
			downloads, err := target.RenderDownloads()
			require.ErrorContains(t, err, test.wantErr)
			require.Nil(t, downloads)
		})
	}
}

func TestEmptyFirstEnvironmentValue(t *testing.T) {
	t.Parallel()
	target := metadata.Target{
		Name:          "target",
		VersionEnvVar: "VERSION",
		Env:           []metadata.Entry{{Key: "VERSION", Value: ""}, {Key: "VERSION", Value: "later"}},
		Downloads:     []metadata.Download{{URL: "https://example.invalid/{VERSION}", Name: "{VERSION}.tar.gz"}},
	}
	version, err := target.OfficialVersion()
	require.ErrorContains(t, err, "missing official version value")
	require.Equal(t, "", version, "version")
	downloads, err := target.RenderDownloads()
	require.NoError(t, err)
	require.Equal(t, []metadata.Download{{URL: "https://example.invalid/", Name: ".tar.gz"}}, downloads, "empty placeholder substitution")
}
