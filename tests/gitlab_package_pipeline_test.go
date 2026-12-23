package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
	for target := range slices.Values(manifest.Targets) {
		version, err := target.OfficialVersion()
		require.NoError(t, err)
		versions[target.Name] = version
	}
	const httpd = "apache-httpd"
	canonical := "httpd-" + versions[httpd]
	tag := canonical + "-1"
	fixture := taskFixture{root: "..", env: append(os.Environ(), "METADATA_PATH_OVERRIDE=")}
	for scenario := range slices.Values([]struct {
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
	}) {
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
			for item := range slices.Values(pipeline.Include) {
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
	mustRunFixtureCommand(t, fixture.command(t, "git", "remote", "add", "origin", fixture.root))
	for scenario := range slices.Values([]struct {
		name, base, head, source, target, runner string
		allTargets                               bool
	}{
		{name: "glibc change", base: base, head: current, source: "push", target: "nginx", runner: "rootless-amd64"},
		{name: "documentation only", base: current, head: docs, source: "push"},
		{name: "manual pipeline", base: current, head: docs, source: "web", allTargets: true},
		{name: "missing force-push base", base: strings.Repeat("1", 40), head: docs, source: "push", allTargets: true},
	}) {
		t.Run(scenario.name, func(t *testing.T) {
			command := fixture.command(t, "sh", ".gitlab/ci/render-package-pipeline.sh")
			command.Env = append(command.Env,
				"CI_SERVER_FQDN=gitlab.example.com", "CI_PROJECT_PATH=example/project", "CI_COMMIT_REF_NAME=main",
				"CI_COMMIT_BRANCH=main", "CI_DEFAULT_BRANCH=main", "CI_COMMIT_TAG=",
				"CI_PIPELINE_SOURCE="+scenario.source, "CI_COMMIT_BEFORE_SHA="+scenario.base, "CI_COMMIT_SHA="+scenario.head,
				"GITLAB_PACKAGE_RUNNER_TAG="+scenario.runner)
			stdout, err := command.Output()
			require.NoError(t, err, "%s", stdout)
			var pipeline struct {
				Include []struct {
					Inputs struct {
						Target     string   `yaml:"target"`
						Policy     string   `yaml:"run_policy"`
						ReleaseTag string   `yaml:"release_tag"`
						RunnerTags []string `yaml:"runner_tags"`
					} `yaml:"inputs"`
				} `yaml:"include"`
				NoAffected *struct {
					Script []string `yaml:"script"`
				} `yaml:"no-affected-packages"`
			}
			require.NoError(t, yaml.Unmarshal(stdout, &pipeline))
			for item := range slices.Values(pipeline.Include) {
				require.Equal(t, "manual", item.Inputs.Policy)
				require.Empty(t, item.Inputs.ReleaseTag)
				if scenario.runner == "" {
					require.Empty(t, item.Inputs.RunnerTags)
				} else {
					require.Equal(t, []string{scenario.runner}, item.Inputs.RunnerTags)
				}
			}
			switch {
			case scenario.allTargets:
				manifest, err := metadata.Load("../metadata.json")
				require.NoError(t, err)
				require.Len(t, pipeline.Include, len(manifest.Targets))
			case scenario.target != "":
				require.Len(t, pipeline.Include, 1)
				require.Equal(t, scenario.target, pipeline.Include[0].Inputs.Target)
			default:
				require.Empty(t, pipeline.Include)
				require.NotNil(t, pipeline.NoAffected)
				require.NotEmpty(t, pipeline.NoAffected.Script)
				mustRunFixtureCommand(t, fixture.command(t, "sh", "-ec", strings.Join(pipeline.NoAffected.Script, "\n")))
			}
		})
	}
}

func TestGitLabPackagePublication(t *testing.T) {
	t.Parallel()
	const build = "gitlab-static-package-$[[ inputs.target ]]"
	const publish = "gitlab-static-publish-$[[ inputs.target ]]"
	var job map[string]struct {
		Needs []struct {
			Job       string
			Artifacts bool
		}
		Rules     []map[string]string
		Script    []string
		Variables map[string]string
	}
	source, err := os.Open("../templates/static-release.yml")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, source.Close()) })
	decoder := yaml.NewDecoder(source)
	require.NoError(t, decoder.Decode(new(any)))
	require.NoError(t, decoder.Decode(&job))
	require.Equal(t, "true", job[build].Variables["FF_GIT_URLS_WITHOUT_TOKENS"])
	require.Equal(t, "clone", job[publish].Variables["GIT_STRATEGY"])
	require.Equal(t, []map[string]string{{"if": "$CI_COMMIT_TAG"}}, job[publish].Rules)
	require.Len(t, job[publish].Needs, 1)
	require.Equal(t, build, job[publish].Needs[0].Job)
	require.True(t, job[publish].Needs[0].Artifacts)

	t.Run("build receives no publishing credentials", func(t *testing.T) {
		fixture := newTaskFixture(t)
		mustRunFixtureCommand(t, fixture.command(t, "git", "remote", "add", "origin", "https://gitlab-ci-token:fixture@gitlab.example.com/example/project.git"))
		fixture.write(t, "bin/su-exec", []byte("#!/bin/sh\nshift\nexec \"$@\"\n"))
		fixture.write(t, "bin/go", []byte(`#!/bin/sh
set -e
test -z "${CI_JOB_TOKEN+x}${CI_BUILD_TOKEN+x}${CI_REGISTRY_PASSWORD+x}${CI_DEPENDENCY_PROXY_PASSWORD+x}${CI_REPOSITORY_URL+x}${GITLAB_TOKEN+x}"
test "$(git remote get-url origin)" = "$CI_PROJECT_URL.git"
case "$3" in
  download) ;;
  build|build:musl) mkdir -p "dist/$TARGET_INPUT" ;;
  goreleaser)
    test "$6" = release
    case " $* " in *' --snapshot '*) ;; *) exit 92 ;; esac
    case " $* " in *' --skip=publish,validate '*) ;; *) exit 92 ;; esac
    mkdir -p dist/packages
    case "${BUILD_LIBC:-glibc}" in
      musl) suffix=-musl ;;
      glibc) suffix= ;;
      *) exit 93 ;;
    esac
    touch "dist/packages/$TARGET_INPUT-$TAG$suffix.tgz" "dist/packages/$TARGET_INPUT-$TAG$suffix.tgz.sha256"
    ;;
  *) exit 94 ;;
esac
`))
		for binary := range slices.Values([]string{"su-exec", "go"}) {
			require.NoError(t, os.Chmod(filepath.Join(fixture.root, "bin", binary), 0700))
		}
		command := fixture.command(t, "sh", "-ec", strings.Join(job[build].Script, "\n"))
		command.Env = append(command.Env, "PATH="+filepath.Join(fixture.root, "bin")+":"+os.Getenv("PATH"),
			"CI_PROJECT_URL=https://gitlab.example.com/example/project", "TARGET_INPUT=nginx", "TAG=nginx-1",
			"CI_JOB_TOKEN=fixture", "CI_BUILD_TOKEN=fixture", "CI_REGISTRY_PASSWORD=fixture", "CI_DEPENDENCY_PROXY_PASSWORD=fixture",
			"CI_REPOSITORY_URL=https://gitlab-ci-token:fixture@gitlab.example.com/example/project.git", "GITLAB_TOKEN=fixture")
		mustRunFixtureCommand(t, command)
		require.FileExists(t, filepath.Join(fixture.root, "dist/packages/nginx-nginx-1.tgz"))
		require.FileExists(t, filepath.Join(fixture.root, "dist/packages/nginx-nginx-1-musl.tgz"))
	})

	for row := range slices.Values([]struct {
		name, ciTag, componentTag, publishExit, diagnostic string
		annotated, stale, publish, brokenArchive           bool
	}{
		{name: "different tag", ciTag: "other", componentTag: "nginx-1", diagnostic: "does not match"},
		{name: "missing ref", ciTag: "nginx-1", componentTag: "nginx-1", diagnostic: "release tag"},
		{name: "stale ref", ciTag: "nginx-1", componentTag: "nginx-1", stale: true, diagnostic: "no longer points"},
		{name: "annotated ref", ciTag: "nginx-1", componentTag: "nginx-1", annotated: true, publish: true},
		{name: "missing musl checksum", ciTag: "nginx-1", componentTag: "nginx-1", brokenArchive: true, diagnostic: "nginx-nginx-1-musl.tgz.sha256"},
		{name: "lightweight ref with failed upload", ciTag: "nginx-1", componentTag: "nginx-1", publishExit: "17", publish: true},
	}) {
		t.Run(row.name, func(t *testing.T) {
			fixture := newTaskFixture(t)
			mustRunFixtureCommand(t, fixture.command(t, "git", "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-qm", "Base"))
			mustRunFixtureCommand(t, fixture.command(t, "git", "remote", "add", "origin", fixture.root))
			if row.publish || row.stale || row.brokenArchive {
				args := []string{"-c", "user.name=Test", "-c", "user.email=test@example.com", "tag"}
				if row.annotated {
					args = append(args, "-a", "-m", "Fixture")
				}
				mustRunFixtureCommand(t, fixture.command(t, "git", append(args, row.componentTag)...))
			}
			if row.stale {
				mustRunFixtureCommand(t, fixture.command(t, "git", "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-qm", "New"))
			}
			head, err := fixture.command(t, "git", "rev-parse", "HEAD").Output()
			require.NoError(t, err)

			fixture.write(t, "bin/go", []byte(`#!/bin/sh
case "$3" in
  manifest)
    if [ "$5" = get-official-version ]; then
      echo 1.30.9
      exit 0
    fi
    if [ "$5" != check-release ]; then
      echo "Unexpected manifest query: $5" >&2
      exit 96
    fi
    test -z "${GITLAB_TOKEN:-}" && test -f "$7" && test -f "$7.sha256" || { echo "$7.sha256" >&2; exit 91; }
    echo "$7" >> verified
    ;;
  goreleaser)
    test "$GITLAB_TOKEN" = test-token && test "$GORELEASER_FORCE_TOKEN" = gitlab || exit 92
    test -f "$RELEASE_ARCHIVE" && test -f "$RELEASE_MUSL_ARCHIVE" || exit 93
    test "$RELEASE_VERSION" = 1.30.9 || exit 95
    rm dist/packages/*
    echo published > publisher
    exit "${PUBLISH_EXIT:-0}"
    ;;
  *) exit 94 ;;
esac
`))
			require.NoError(t, os.Chmod(filepath.Join(fixture.root, "bin/go"), 0700))
			files := []string{"nginx-nginx-1.tgz", "nginx-nginx-1.tgz.sha256", "nginx-nginx-1-musl.tgz", "nginx-nginx-1-musl.tgz.sha256"}
			if row.brokenArchive {
				files = files[:len(files)-1]
			}
			for filename := range slices.Values(files) {
				fixture.write(t, "dist/packages/"+filename, []byte(filename))
			}

			command := fixture.command(t, "sh", "-ec", strings.Join(job[publish].Script, "\n"))
			command.Env = append(command.Env, "PATH="+filepath.Join(fixture.root, "bin")+":"+os.Getenv("PATH"),
				"GITLAB_TOKEN=", "CI_JOB_TOKEN=test-token", "TAG=nginx-1", "TARGET_INPUT=nginx",
				"CI_COMMIT_TAG="+row.ciTag, "RELEASE_TAG="+row.componentTag,
				"CI_COMMIT_SHA="+strings.TrimSpace(string(head)), "PUBLISH_EXIT="+row.publishExit)
			output, err := command.CombinedOutput()
			switch {
			case row.publishExit != "":
				var exit *exec.ExitError
				require.ErrorAs(t, err, &exit, "%s", output)
				require.Equal(t, 17, exit.ExitCode())
			case row.diagnostic != "":
				require.Error(t, err, "%s", output)
				require.Contains(t, string(output), row.diagnostic)
			default:
				require.NoError(t, err, "%s", output)
			}
			if row.publish {
				require.FileExists(t, filepath.Join(fixture.root, "publisher"))
				probes, err := os.ReadFile(filepath.Join(fixture.root, "verified"))
				require.NoError(t, err)
				require.Equal(t, "dist/packages/nginx-nginx-1.tgz\ndist/packages/nginx-nginx-1-musl.tgz\n", string(probes))
			} else {
				require.NoFileExists(t, filepath.Join(fixture.root, "publisher"))
				for filename := range slices.Values(files) {
					content, err := os.ReadFile(filepath.Join(fixture.root, "dist/packages", filename))
					require.NoError(t, err)
					require.Equal(t, filename, string(content))
				}
			}
		})
	}
}
