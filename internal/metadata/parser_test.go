package metadata_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ririnto/static-builds/internal/metadata"
)

func loadTestMetadata(t *testing.T, input string) (*metadata.Metadata, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "metadata.json")
	if err := os.WriteFile(path, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	return metadata.Load(path)
}

func wantMetadataResult[T any](t *testing.T, label string, got, want T, err error) {
	t.Helper()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%s = %#v, error = %v; want %#v", label, got, err, want)
	}
}

func TestLoadPreservesOrderedQueries(t *testing.T) {
	t.Parallel()
	data, err := loadTestMetadata(t, `{"zeta":{"tag_prefix":"zeta","version_env_var":"VERSION","env":{"VERSION":"first","OTHER":"other","VERSION":"later"},"release_files":["sbin/zeta","conf","sbin/zeta"],"downloads":[{"url":"https://example.invalid/{VERSION}/{OTHER}/{VERSION}","name":"{VERSION}.tar.gz"},{"url":"https://example.invalid/second","name":"second.tar.gz"}]},"alpha":{"env":{"VERSION":"alpha"}},"zeta":{"env":{"VERSION":"duplicate target"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, target := range data.Targets {
		names = append(names, target.Name)
	}
	wantMetadataResult(t, "target order", names, []string{"zeta", "alpha", "zeta"}, nil)
	target, err := data.Target("zeta")
	if err != nil || target == nil {
		t.Fatalf("first zeta target = %#v, error = %v", target, err)
	}
	entries, err := target.Environment()
	wantMetadataResult(t, "environment", entries, []metadata.Entry{{Key: "VERSION", Value: "first"}, {Key: "OTHER", Value: "other"}, {Key: "VERSION", Value: "later"}}, err)
	version, err := target.OfficialVersion()
	wantMetadataResult(t, "version", version, "first", err)
	files, err := target.Files()
	wantMetadataResult(t, "release files", files, []string{"sbin/zeta", "conf", "sbin/zeta"}, err)
	downloads, err := target.RenderDownloads()
	wantMetadataResult(t, "downloads", downloads, []metadata.Download{{URL: "https://example.invalid/first/other/first", Name: "first.tar.gz"}, {URL: "https://example.invalid/second", Name: "second.tar.gz"}}, err)
	target, err = data.Target("alpha")
	if err != nil || target == nil {
		t.Fatalf("alpha target = %#v, error = %v", target, err)
	}
	downloads, err = target.RenderDownloads()
	wantMetadataResult(t, "alpha download count", len(downloads), 0, err)
}

func TestTargetFromTag(t *testing.T) {
	t.Parallel()
	base := metadata.Target{Name: "base", TagPrefix: "nginx", VersionEnvVar: "VERSION", Env: []metadata.Entry{{Key: "VERSION", Value: "1.0.0"}}}
	healthcheck := metadata.Target{Name: "healthcheck", TagPrefix: "nginx-upstream-healthcheck", VersionEnvVar: "VERSION", Env: []metadata.Entry{{Key: "VERSION", Value: "1.0.0"}}}
	prerelease := metadata.Target{Name: "prerelease", TagPrefix: "nginx", VersionEnvVar: "VERSION", Env: []metadata.Entry{{Key: "VERSION", Value: "1.0.0-rc1"}}}
	duplicate := base
	duplicate.Env = []metadata.Entry{base.Env[0], {Key: "DUPLICATE", Value: "second"}}
	for _, test := range []struct {
		name, tag, wantErr string
		targets            []metadata.Target
		index              int
	}{
		{name: "longest prefix", targets: []metadata.Target{base, healthcheck}, tag: "nginx-upstream-healthcheck-1.0.0-1", index: 1},
		{name: "later shorter prefix", targets: []metadata.Target{healthcheck, base}, tag: "nginx-upstream-healthcheck-1.0.0-1", index: 0},
		{name: "free-form suffix", targets: []metadata.Target{base}, tag: "nginx-1.0.0-suffix.with-dashes"},
		{name: "version with a dash", targets: []metadata.Target{prerelease}, tag: "nginx-1.0.0-rc1-1"},
		{name: "missing suffix separator", targets: []metadata.Target{base}, tag: "nginx-1.0.0", wantErr: "invalid release tag"},
		{name: "old tag format", targets: []metadata.Target{base}, tag: "nginx-1.0.0.1", wantErr: "invalid release tag"},
		{name: "empty version", targets: []metadata.Target{base}, tag: "nginx--1", wantErr: "invalid release tag"},
		{name: "empty suffix", targets: []metadata.Target{base}, tag: "nginx-1.0.0-", wantErr: "invalid release tag"},
		{name: "version mismatch", targets: []metadata.Target{base}, tag: "nginx-2.0.0-1", wantErr: "expected 'nginx-1.0.0-<suffix>'"},
		{name: "ambiguous prefix", targets: []metadata.Target{{Name: "one", TagPrefix: "nginx"}, {Name: "two", TagPrefix: "nginx"}}, tag: "nginx-1.0.0-1", wantErr: "ambiguous tag"},
		{name: "duplicate target name", targets: []metadata.Target{base, duplicate}, tag: "nginx-1.0.0-1", index: 0},
		{name: "unknown tag", targets: []metadata.Target{{Name: "one", TagPrefix: "nginx"}}, tag: "other-1.0.0-1", wantErr: "unknown tag"},
		{name: "empty targets", tag: "nginx-1.0.0-1", wantErr: "unknown tag"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			data := metadata.Metadata{Targets: test.targets}
			target, err := data.TargetFromTag(test.tag)
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) || target != nil {
					t.Fatalf("target = %#v, error = %v; want %s", target, err, test.wantErr)
				}
				return
			}
			wantMetadataResult(t, "target", target, &test.targets[test.index], err)
		})
	}
}

func TestLoadRejectsInvalidMetadata(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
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
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			data, err := loadTestMetadata(t, test.input)
			if err == nil || !strings.Contains(err.Error(), test.wantErr) || data != nil {
				t.Fatalf("metadata = %#v, error = %v; want %s", data, err, test.wantErr)
			}
		})
	}
}

func TestDownloadPlaceholderErrors(t *testing.T) {
	t.Parallel()
	first := metadata.Download{URL: "{VERSION}", Name: "first"}
	for _, test := range []struct {
		name, wantErr string
		downloads     []metadata.Download
	}{
		{name: "unknown URL placeholder", downloads: []metadata.Download{{URL: "{MISSING}", Name: "source"}}, wantErr: "downloads[1].url"},
		{name: "unknown second name placeholder", downloads: []metadata.Download{first, {URL: "{VERSION}", Name: "{MISSING}"}}, wantErr: "downloads[2].name"},
		{name: "empty URL", downloads: []metadata.Download{{Name: "source"}}, wantErr: "downloads[1].url is empty"},
		{name: "empty rendered name", downloads: []metadata.Download{first, {URL: "{VERSION}", Name: "{EMPTY}"}}, wantErr: "downloads[2].name is empty"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			target := metadata.Target{Name: "target", Env: []metadata.Entry{{Key: "VERSION", Value: "1"}, {Key: "EMPTY", Value: ""}}, Downloads: test.downloads}
			downloads, err := target.RenderDownloads()
			if err == nil || !strings.Contains(err.Error(), test.wantErr) || downloads != nil {
				t.Fatalf("downloads = %#v, error = %v; want %s", downloads, err, test.wantErr)
			}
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
	if version, err := target.OfficialVersion(); err == nil || !strings.Contains(err.Error(), "missing official version value") || version != "" {
		t.Fatalf("version = %q, error = %v; want missing official version value", version, err)
	}
	downloads, err := target.RenderDownloads()
	wantMetadataResult(t, "empty placeholder substitution", downloads, []metadata.Download{{URL: "https://example.invalid/", Name: ".tar.gz"}}, err)
}
