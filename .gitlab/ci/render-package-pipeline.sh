#!/usr/bin/env sh

set -e

tag=${CI_COMMIT_TAG:-}
branch=${CI_COMMIT_BRANCH:-}
target=
base=
if [ -n "$tag" ]; then
  target=$(go tool task manifest -- get-target-from-tag "$tag")
elif [ "$CI_PIPELINE_SOURCE" = push ]; then
  case ${CI_COMMIT_BEFORE_SHA:-} in
    "" | 0000000000000000000000000000000000000000)
      if [ "$branch" != "$CI_DEFAULT_BRANCH" ]; then
        git fetch --no-tags origin "refs/heads/$CI_DEFAULT_BRANCH" >&2
        base=$(git merge-base FETCH_HEAD "$CI_COMMIT_SHA") || [ "$?" -eq 1 ]
      fi
      ;;
    *) base=$CI_COMMIT_BEFORE_SHA ;;
  esac
fi

set -- -S --ext-str "branch=$branch" --ext-str "target=$target" \
  --ext-str "component_ref=$CI_SERVER_FQDN/$CI_PROJECT_PATH/static-release@$CI_COMMIT_REF_NAME" \
  --tla-str "release_tag=$tag"
if [ -n "$base" ]; then
  if ! git cat-file -e "$base^{commit}" 2>/dev/null; then
    git fetch --no-tags origin "$base" >&2
  fi
  scratch=$(mktemp -d)
  trap 'rm -rf "$scratch"' EXIT
  if git cat-file -e "$base:metadata.json" 2>/dev/null; then
    git show "$base:metadata.json" >"$scratch/manifest.json"
  else
    echo '{}' >"$scratch/manifest.json"
  fi
  git diff --name-only --no-renames -z "$base" "$CI_COMMIT_SHA" -- >"$scratch/paths"
  set -- "$@" --tla-code-file "previous_manifest=$scratch/manifest.json" --tla-str-file "changed_paths=$scratch/paths"
fi
go tool task jsonnet -- "$@"
