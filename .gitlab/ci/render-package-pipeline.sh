#!/usr/bin/env sh

set -eu

if [ -n "${CI_COMMIT_TAG:-}" ] || [ -z "${CI_COMMIT_BRANCH:-}" ]; then
  echo "The package pipeline requires a branch." >&2
  exit 1
fi
case "$CI_PIPELINE_SOURCE" in
  push | web) ;;
  *)
    echo "The package pipeline requires a push or web pipeline." >&2
    exit 1
    ;;
esac

branch=$CI_COMMIT_BRANCH
default_branch=${CI_DEFAULT_BRANCH:?}
component="$CI_SERVER_FQDN/$CI_PROJECT_PATH/static-release@${CI_COMMIT_SHA:?}"
set -- -S --ext-str "BRANCH=$branch" --ext-str "DEFAULT_BRANCH=$default_branch" \
  --ext-str "COMPONENT_REF=$component" --ext-str "RUNNER_TAG=${GITLAB_PACKAGE_RUNNER_TAG:-}"

if [ "$CI_PIPELINE_SOURCE" = push ] && [ "$branch" = "$default_branch" ]; then
  targets=$(sh .gitlab/ci/select-packages.sh)
  exec go tool task jsonnet -- "$@" --ext-code PUBLISH=true --ext-str "SELECTED_TARGETS=$targets"
fi

base=
if [ "$CI_PIPELINE_SOURCE" = push ]; then
  case ${CI_COMMIT_BEFORE_SHA:-} in
    "" | 0000000000000000000000000000000000000000)
      if git fetch --no-tags origin "refs/heads/$default_branch" >&2; then
        base=$(git merge-base FETCH_HEAD "$CI_COMMIT_SHA") || [ "$?" -eq 1 ]
      else
        echo "The default branch is unavailable. Offering all package builds." >&2
      fi
      ;;
    *) base=$CI_COMMIT_BEFORE_SHA ;;
  esac
fi

if [ -n "$base" ] && ! git cat-file -e "$base^{commit}"; then
  if ! git fetch --no-tags origin "$base" >&2 || ! git cat-file -e "$base^{commit}"; then
    echo "The previous commit is unavailable. Offering all package builds." >&2
    base=
  fi
fi
if [ -n "$base" ]; then
  scratch=$(mktemp -d)
  trap 'rm -rf "$scratch"' EXIT
  old_manifest=$(git ls-tree "$base" -- metadata.json)
  if [ -n "$old_manifest" ]; then
    git show "$base:metadata.json" >"$scratch/manifest.json"
  else
    echo '{}' >"$scratch/manifest.json"
  fi
  git diff --name-only --no-renames -z "$base" "$CI_COMMIT_SHA" -- >"$scratch/paths"
  set -- "$@" --ext-code-file "PREVIOUS_MANIFEST=$scratch/manifest.json" --ext-str-file "CHANGED_PATHS=$scratch/paths"
else
  set -- "$@" --ext-code PREVIOUS_MANIFEST=null --ext-str CHANGED_PATHS=
fi
go tool task jsonnet -- "$@" --ext-code PUBLISH=false
