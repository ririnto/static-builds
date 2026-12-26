package tests

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/ririnto/static-builds/internal/metadata"
)

const (
	packageTarget  = "nginx"
	registryPath   = "/api/v4/projects/42/packages"
	registryToken  = "fixture-job-token"
	buildPackage   = "gitlab-static-package-$[[ inputs.target ]]"
	publishPackage = "gitlab-static-publish-$[[ inputs.target ]]"
)

type packageInput struct {
	Target     string   `yaml:"target"`
	Version    string   `yaml:"version"`
	Package    string   `yaml:"package_name"`
	Policy     string   `yaml:"run_policy"`
	Publish    *bool    `yaml:"publish"`
	RunnerTags []string `yaml:"runner_tags"`
}

type packagePipeline struct {
	Include []struct {
		Component string
		Inputs    packageInput
	}
	NoAffected *struct{ Script []string } `yaml:"no-affected-packages"`
}

func TestGitLabPackagePipeline(t *testing.T) {
	t.Parallel()
	versions := officialPackageVersions(t)
	fixture := newTaskFixture(t, "metadata.json", ".gitlab/ci/package-pipeline.gitlab-ci.jsonnet",
		".gitlab/ci/render-package-pipeline.sh", ".gitlab/ci/select-packages.sh", ".gitlab/ci/package-registry.sh")
	base := commitPackageFixture(t, fixture)
	fixture.write(t, "nginx/glibc.Dockerfile", []byte("FROM scratch\n"))
	current := commitPackageFixture(t, fixture)
	fixture.write(t, "nginx/README.md", []byte("# Notes\n"))
	docs := commitPackageFixture(t, fixture)
	mustRunFixtureCommand(t, fixture.command(t, "git", "remote", "add", "origin", fixture.root))

	for scenario := range slices.Values([]struct {
		name, branch, source, base, head, runner string
		targets                                  []string
		registryState                            string
	}{
		{name: "default push discovers missing packages after a docs change", branch: "trunk", source: "push", base: current, head: docs,
			runner: "rootless-amd64", targets: []string{packageTarget}, registryState: "missing"},
		{name: "default push skips an already registered version", branch: "trunk", source: "push", base: base, head: current, registryState: "partial"},
		{name: "default push with complete packages", branch: "trunk", source: "push", base: base, head: current, registryState: "complete"},
		{name: "default push cannot read registry", branch: "trunk", source: "push", base: base, head: current},
		{name: "feature push offers affected target", branch: "feature/package-smoke", source: "push", base: base, head: current,
			runner: "rootless-amd64", targets: []string{packageTarget}},
		{name: "feature push with docs only", branch: "feature/package-smoke", source: "push", base: current, head: docs},
		{name: "feature push with lost base", branch: "feature/package-smoke", source: "push", base: strings.Repeat("1", 40), head: docs,
			targets: slices.Sorted(maps.Keys(versions))},
		{name: "web default branch", branch: "trunk", source: "web", base: current, head: docs,
			targets: slices.Sorted(maps.Keys(versions))},
		{name: "web feature branch", branch: "feature/package-smoke", source: "web", base: current, head: docs,
			targets: slices.Sorted(maps.Keys(versions))},
	}) {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()
			registry := newPackageRegistry(t)
			registry.rejectLists = scenario.registryState == ""
			if !registry.rejectLists {
				version := versions[packageTarget]
				registry.add(packageTarget+"-tools", version, registryPackageFiles(t, version))
				registry.add(packageTarget, version+"-1", registryPackageFiles(t, version))
				for target, version := range versions {
					if target != packageTarget || scenario.registryState != "missing" {
						files := registryPackageFiles(t, version)
						if target == packageTarget && scenario.registryState == "partial" {
							delete(files, version+"-musl.tgz.sha256")
							files[version+"-musl.tgz.sha256.backup"] = "unrelated file"
						}
						registry.add(target, version, files)
					}
				}
			}
			command := fixture.command(t, "sh", ".gitlab/ci/render-package-pipeline.sh")
			command.Env = append(slices.Clone(command.Env), registry.env()...)
			command.Env = append(command.Env,
				"CI_SERVER_FQDN=gitlab.example.com", "CI_PROJECT_PATH=example/project", "CI_COMMIT_REF_NAME="+scenario.branch,
				"CI_COMMIT_BRANCH="+scenario.branch, "CI_DEFAULT_BRANCH=trunk", "CI_COMMIT_TAG=",
				"CI_PIPELINE_SOURCE="+scenario.source, "CI_COMMIT_BEFORE_SHA="+scenario.base, "CI_COMMIT_SHA="+scenario.head,
				"GITLAB_PACKAGE_RUNNER_TAG="+scenario.runner)
			var stderr bytes.Buffer
			command.Stderr = &stderr
			stdout, err := command.Output()
			automatic := scenario.source == "push" && scenario.branch == "trunk"
			if automatic && registry.rejectLists {
				require.Error(t, err, "%s", stderr.String())
				require.Contains(t, stderr.String(), "HTTP 403")
				require.Empty(t, stdout)
				return
			}
			require.NoError(t, err, "%s", stderr.String())
			var pipeline packagePipeline
			require.NoError(t, yaml.Unmarshal(stdout, &pipeline))
			if len(scenario.targets) == 0 {
				require.Empty(t, pipeline.Include)
				require.NotNil(t, pipeline.NoAffected)
				require.NotEmpty(t, pipeline.NoAffected.Script)
				mustRunFixtureCommand(t, fixture.command(t, "sh", "-ec", strings.Join(pipeline.NoAffected.Script, "\n")))
				return
			}
			require.Nil(t, pipeline.NoAffected)
			policy, suffix := "manual", ""
			if automatic {
				policy = "on_success"
			}
			if scenario.branch != "trunk" {
				suffix = "-beta"
			}
			var targets []string
			for item := range slices.Values(pipeline.Include) {
				input := item.Inputs
				targets = append(targets, input.Target)
				require.Equal(t, "gitlab.example.com/example/project/static-release@"+scenario.head, item.Component)
				require.Equal(t, versions[input.Target], input.Version)
				require.Equal(t, input.Target+"-"+input.Version+suffix, input.Package)
				require.Equal(t, policy, input.Policy)
				require.Equal(t, &automatic, input.Publish)
				if scenario.runner == "" {
					require.Empty(t, input.RunnerTags)
				} else {
					require.Equal(t, []string{scenario.runner}, input.RunnerTags)
				}
			}
			require.ElementsMatch(t, scenario.targets, targets)
		})
	}
}

type packageJob struct {
	Needs []struct {
		Job       string
		Artifacts bool
	}
	Artifacts     struct{ Paths []string }
	ResourceGroup string `yaml:"resource_group"`
	Rules         []map[string]string
	Script        []string
	Tags          string
	Variables     map[string]string
}

func TestGitLabPackageBuild(t *testing.T) {
	t.Parallel()
	job := gitLabPackageJobs(t)[buildPackage]
	require.Equal(t, "true", job.Variables["FF_GIT_URLS_WITHOUT_TOKENS"])
	require.Equal(t, "$[[ inputs.runner_tags ]]", job.Tags)
	require.ElementsMatch(t, []string{
		"dist/$[[ inputs.target ]]/",
		"dist/$[[ inputs.target ]]-musl/",
		"dist/packages/$[[ inputs.target ]]-$[[ inputs.package_name ]].tgz",
		"dist/packages/$[[ inputs.target ]]-$[[ inputs.package_name ]].tgz.sha256",
		"dist/packages/$[[ inputs.target ]]-$[[ inputs.package_name ]]-musl.tgz",
		"dist/packages/$[[ inputs.target ]]-$[[ inputs.package_name ]]-musl.tgz.sha256",
	}, job.Artifacts.Paths)

	fixture := newTaskFixture(t, ".goreleaser.yaml", "metadata.json", "cmd/metadata/main.go", "cmd/metadata/release.go", "internal/metadata/parser.go")
	commitPackageFixture(t, fixture)
	mustRunFixtureCommand(t, fixture.command(t, "git", "remote", "add", "origin", "https://gitlab-ci-token:fixture@gitlab.example.com/example/project.git"))
	fixture.write(t, "bin/su-exec", []byte("#!/bin/sh\nshift\nexec \"$@\"\n"))
	fixture.write(t, "bin/go", []byte(`#!/bin/sh
set -e
test -z "${CI_JOB_TOKEN+x}${CI_BUILD_TOKEN+x}${CI_REGISTRY_PASSWORD+x}${CI_DEPENDENCY_PROXY_PASSWORD+x}${CI_REPOSITORY_URL+x}${GITLAB_TOKEN+x}"
test "$(git remote get-url origin)" = "$CI_PROJECT_URL.git"
case "$3" in
  download) ;;
  build|build:musl)
    mkdir -p "dist/$TARGET_INPUT/sbin"
    echo "$3" >"dist/$TARGET_INPUT/sbin/nginx"
    ;;
  manifest|goreleaser) PATH="${PATH#*:}" exec "$REAL_GO" "$@" ;;
  *) exit 94 ;;
esac
`))
	for binary := range slices.Values([]string{"su-exec", "go"}) {
		require.NoError(t, os.Chmod(filepath.Join(fixture.root, "bin", binary), 0700))
	}
	realGo, err := exec.LookPath("go")
	require.NoError(t, err)
	version := officialPackageVersions(t)[packageTarget]

	command := fixture.command(t, "sh", "-ec", strings.Join(job.Script, "\n"))
	command.Env = append(command.Env, "PATH="+filepath.Join(fixture.root, "bin")+":"+os.Getenv("PATH"), "REAL_GO="+realGo,
		"CI_PROJECT_URL=https://gitlab.example.com/example/project", "TARGET_INPUT="+packageTarget, "TAG="+packageTarget+"-"+version,
		"GORELEASER_CURRENT_TAG="+packageTarget+"-"+version,
		"CI_JOB_TOKEN=fixture", "CI_BUILD_TOKEN=fixture", "CI_REGISTRY_PASSWORD=fixture", "CI_DEPENDENCY_PROXY_PASSWORD=fixture",
		"CI_REPOSITORY_URL=https://gitlab-ci-token:fixture@gitlab.example.com/example/project.git", "GITLAB_TOKEN=fixture")
	mustRunFixtureCommand(t, command)
	for suffix, build := range map[string]string{"": "build", "-musl": "build:musl"} {
		got, err := os.ReadFile(filepath.Join(fixture.root, "dist", packageTarget+suffix, "sbin", "nginx"))
		require.NoError(t, err)
		require.Equal(t, build+"\n", string(got))
		archive := filepath.Join(fixture.root, "dist/packages", packageTarget+"-"+packageTarget+"-"+version+suffix+".tgz")
		content, err := os.ReadFile(archive)
		require.NoError(t, err)
		checksum, err := os.ReadFile(archive + ".sha256")
		require.NoError(t, err)
		require.Equal(t, packageDigest(string(content)), string(checksum))
	}
}

func TestGitLabPackagePublication(t *testing.T) {
	t.Parallel()
	config, err := os.ReadFile("../.gitlab-ci.yaml")
	require.NoError(t, err)
	var parent struct {
		Bridge struct{ Variables map[string]string } `yaml:"trigger:package"`
	}
	require.NoError(t, yaml.Unmarshal(config, &parent))
	require.Equal(t, "$CI_PIPELINE_SOURCE", parent.Bridge.Variables["PACKAGE_PARENT_SOURCE"])

	job := gitLabPackageJobs(t)[publishPackage]
	require.Equal(t, []map[string]string{{
		"if": `"$[[ inputs.publish ]]" == "true" && $CI_PIPELINE_SOURCE == "parent_pipeline" && $PACKAGE_PARENT_SOURCE == "push" && $CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH`,
	}}, job.Rules)
	require.Equal(t, "gitlab-package-$[[ inputs.target ]]-$[[ inputs.version ]]", job.ResourceGroup)
	require.Equal(t, "$[[ inputs.runner_tags ]]", job.Tags)
	require.Len(t, job.Needs, 1)
	require.Equal(t, buildPackage, job.Needs[0].Job)
	require.True(t, job.Needs[0].Artifacts)

	version := officialPackageVersions(t)[packageTarget]
	for scenario := range slices.Values([]string{"web", "feature push", "invalid archive", "invalid checksum", "partial upload and queued retry", "conflict"}) {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			fixture := newTaskFixture(t, "metadata.json", ".gitlab/ci/publish-package.sh", ".gitlab/ci/package-registry.sh",
				"cmd/metadata/main.go", "cmd/metadata/release.go", "internal/metadata/parser.go")
			registry := newPackageRegistry(t)
			files := registryPackageFiles(t, version)
			branch, source := "trunk", "push"
			var diagnostic string
			localFiles := maps.Clone(files)
			switch scenario {
			case "web":
				source = "web"
				diagnostic = "default-branch push"
			case "feature push":
				branch = "topic"
				diagnostic = "default-branch push"
			case "invalid archive":
				archive := packageArchive(t, "wrong-member", "contents")
				localFiles[version+".tgz"] = archive
				localFiles[version+".tgz.sha256"] = packageDigest(archive)
				diagnostic = "unexpected archive member"
			case "invalid checksum":
				localFiles[version+"-musl.tgz.sha256"] = strings.Repeat("0", 64)
				diagnostic = "checksum mismatch"
			case "partial upload and queued retry":
				registry.failUpload = 2
				diagnostic = "HTTP 500"
			case "conflict":
				registry.add(packageTarget, version, map[string]string{version + "-musl.tgz": "different archive"})
				diagnostic = "checksum conflicts"
			}
			for name, content := range localFiles {
				if strings.HasSuffix(name, ".sha256") {
					content, _, _ = strings.Cut(content, " ")
				}
				fixture.write(t, "dist/packages/"+packageTarget+"-"+packageTarget+"-"+name, []byte(content))
			}
			run := func() (string, error) {
				command := fixture.command(t, "sh", "-ec", strings.Join(job.Script, "\n"))
				command.Env = append(slices.Clone(command.Env), registry.env()...)
				command.Env = append(command.Env, "CI_PIPELINE_SOURCE=parent_pipeline", "PACKAGE_PARENT_SOURCE="+source,
					"CI_COMMIT_BRANCH="+branch, "CI_DEFAULT_BRANCH=trunk", "CI_COMMIT_TAG=",
					"TARGET_INPUT="+packageTarget, "VERSION="+version, "TAG="+packageTarget+"-"+version)
				output, err := command.CombinedOutput()
				return string(output), err
			}

			output, err := run()
			require.Error(t, err, "%s", output)
			require.Contains(t, output, diagnostic)
			uploaded, attempts := registry.snapshot(version)
			if scenario != "partial upload and queued retry" {
				require.Empty(t, attempts, "%s", output)
				return
			}
			require.Len(t, uploaded, 1, "%s", output)
			require.Len(t, attempts, 2, "%s", output)

			output, err = run()
			require.NoError(t, err, "%s", output)
			uploaded, attempts = registry.snapshot(version)
			require.Equal(t, files, uploaded)
			require.Len(t, attempts, len(files)+1)

			output, err = run()
			require.NoError(t, err, "%s", output)
			uploaded, attempts = registry.snapshot(version)
			require.Equal(t, files, uploaded)
			require.Len(t, attempts, len(files)+1, "the queued publisher must recheck the registry")
		})
	}
}

func commitPackageFixture(t *testing.T, fixture taskFixture) string {
	t.Helper()
	mustRunFixtureCommand(t, fixture.command(t, "git", "add", "."))
	mustRunFixtureCommand(t, fixture.command(t, "git", "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "Fixture"))
	output, err := fixture.command(t, "git", "rev-parse", "HEAD").Output()
	require.NoError(t, err)
	return strings.TrimSpace(string(output))
}

func gitLabPackageJobs(t *testing.T) map[string]packageJob {
	t.Helper()
	source, err := os.ReadFile("../templates/static-release.yml")
	require.NoError(t, err)
	decoder := yaml.NewDecoder(bytes.NewReader(source))
	require.NoError(t, decoder.Decode(new(any)))
	var jobs map[string]packageJob
	require.NoError(t, decoder.Decode(&jobs))
	return jobs
}

func officialPackageVersions(t *testing.T) map[string]string {
	t.Helper()
	manifest, err := metadata.Load("../metadata.json")
	require.NoError(t, err)
	versions := make(map[string]string, len(manifest.Targets))
	for target := range slices.Values(manifest.Targets) {
		version, err := target.OfficialVersion()
		require.NoError(t, err)
		versions[target.Name] = version
	}
	return versions
}

func registryPackageFiles(t *testing.T, version string) map[string]string {
	t.Helper()
	files := make(map[string]string)
	for variant, suffix := range map[string]string{"glibc": "", "musl": "-musl"} {
		name := version + suffix + ".tgz"
		archive := packageArchive(t, "sbin/nginx", variant)
		files[name] = archive
		files[name+".sha256"] = packageDigest(archive) + "  " + name + "\n"
	}
	return files
}

func packageArchive(t *testing.T, member, content string) string {
	t.Helper()
	var buffer bytes.Buffer
	compressed, err := gzip.NewWriterLevel(&buffer, gzip.DefaultCompression)
	require.NoError(t, err)
	archive := tar.NewWriter(compressed)
	require.NoError(t, archive.WriteHeader(&tar.Header{Name: member, Mode: 0755, Size: int64(len(content)), Typeflag: tar.TypeReg}))
	_, err = io.WriteString(archive, content)
	require.NoError(t, err)
	require.NoError(t, archive.Close())
	require.NoError(t, compressed.Close())
	return buffer.String()
}

func packageDigest(data string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
}

type registryPackage struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Type    string `json:"package_type"`
	files   map[string]string
}

type packageRegistry struct {
	mutex       sync.Mutex
	url         string
	packages    []registryPackage
	attempts    []string
	failUpload  int
	rejectLists bool
}

func newPackageRegistry(t *testing.T) *packageRegistry {
	t.Helper()
	registry := new(packageRegistry)
	server := httptest.NewServer(http.HandlerFunc(registry.serveHTTP))
	t.Cleanup(server.Close)
	registry.url = server.URL
	return registry
}

func (registry *packageRegistry) env() []string {
	return []string{"CI_API_V4_URL=" + registry.url + "/api/v4", "CI_PROJECT_ID=42", "CI_JOB_TOKEN=" + registryToken, "NO_PROXY=127.0.0.1"}
}

func (registry *packageRegistry) add(name, version string, files map[string]string) {
	registry.mutex.Lock()
	defer registry.mutex.Unlock()
	registry.packages = append(registry.packages, registryPackage{ID: len(registry.packages) + 1,
		Name: name, Version: version, Type: "generic", files: files})
}

func (registry *packageRegistry) snapshot(version string) (map[string]string, []string) {
	registry.mutex.Lock()
	defer registry.mutex.Unlock()
	for item := range slices.Values(registry.packages) {
		if item.Name == packageTarget && item.Version == version {
			return maps.Clone(item.files), slices.Clone(registry.attempts)
		}
	}
	return nil, slices.Clone(registry.attempts)
}

func (registry *packageRegistry) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("JOB-TOKEN") != registryToken {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	path, ok := strings.CutPrefix(r.URL.Path, registryPath)
	if !ok {
		http.NotFound(w, r)
		return
	}
	registry.mutex.Lock()
	defer registry.mutex.Unlock()
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	switch {
	case r.Method == http.MethodGet && registry.rejectLists:
		w.WriteHeader(http.StatusForbidden)
	case r.Method == http.MethodGet && path == "":
		name := r.URL.Query().Get("package_name")
		if name == "" || r.URL.Query().Get("package_version") == "" || r.URL.Query().Get("package_type") != "generic" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		packages := []registryPackage{}
		for item := range slices.Values(registry.packages) {
			if strings.Contains(item.Name, name) {
				packages = append(packages, item)
			}
		}
		writePackagePage(w, r, packages)
	case r.Method == http.MethodGet && len(parts) == 2 && parts[1] == "package_files":
		id, err := strconv.Atoi(parts[0])
		if err != nil || id < 1 || id > len(registry.packages) {
			http.NotFound(w, r)
			return
		}
		type packageFile struct {
			Name   string `json:"file_name"`
			Digest string `json:"file_sha256"`
		}
		files := []packageFile{}
		for name := range slices.Values(slices.Sorted(maps.Keys(registry.packages[id-1].files))) {
			files = append(files, packageFile{Name: name, Digest: packageDigest(registry.packages[id-1].files[name])})
		}
		writePackagePage(w, r, files)
	case r.Method == http.MethodPut && len(parts) == 4 && parts[0] == "generic":
		registry.upload(w, r, parts[1], parts[2], parts[3])
	default:
		http.NotFound(w, r)
	}
}

func (registry *packageRegistry) upload(w http.ResponseWriter, r *http.Request, name, version, file string) {
	registry.attempts = append(registry.attempts, file)
	if len(registry.attempts) == registry.failUpload {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	for item := range slices.Values(registry.packages) {
		if item.Name == name && item.Version == version {
			if _, exists := item.files[file]; exists {
				w.WriteHeader(http.StatusConflict)
				return
			}
			item.files[file] = string(body)
			w.WriteHeader(http.StatusCreated)
			return
		}
	}
	registry.packages = append(registry.packages, registryPackage{ID: len(registry.packages) + 1,
		Name: name, Version: version, Type: "generic", files: map[string]string{file: string(body)}})
	w.WriteHeader(http.StatusCreated)
}

func writePackagePage[T any](w http.ResponseWriter, r *http.Request, records []T) {
	page, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || page < 1 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	result := []T{}
	if page <= len(records) {
		result = records[page-1 : page]
	}
	if page < len(records) {
		next := strconv.Itoa(page + 1)
		if strings.HasSuffix(r.URL.Path, "/package_files") {
			w.Header().Set("Link", `<`+r.URL.Path+`?page=`+next+`>; rel="next"`)
		} else {
			w.Header().Set("X-Next-Page", next)
		}
	}
	_ = json.NewEncoder(w).Encode(result)
}
