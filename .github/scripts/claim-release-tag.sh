#!/usr/bin/env bash
set -eo pipefail

mode=${1:?Expected a release tag mode.}
tag=${2:?Expected a release tag.}
output=${GITHUB_OUTPUT:?Expected a GitHub Actions output path.}
commit=$(git rev-parse HEAD)
ref="refs/tags/$tag"
git check-ref-format "$ref"

case "$mode" in
  automatic)
    if ! git -c user.name='github-actions[bot]' -c user.email='41898282+github-actions[bot]@users.noreply.github.com' \
      tag -a -m "Release $tag" -- "$tag" ||
      ! git -c credential.helper= -c 'credential.helper=!gh auth git-credential' \
        push --porcelain origin "$ref:$ref" |
      awk -F '\t' -v ref="$ref:$ref" '$1 == "*" && $2 == ref { found = 1 } END { exit !found }'; then
      if git ls-remote --exit-code --refs origin "$ref" |
        awk -F '\t' -v ref="$ref" '$2 == ref { found = 1 } END { exit !found }'; then
        echo "::notice::Skipping automatic publication because $ref already exists."
        echo "publish=false" >>"$output"
        exit 0
      fi
      exit 1
    fi
    ;;
  existing) ;;
  *)
    echo "Unknown release tag mode: $mode" >&2
    exit 1
    ;;
esac

if ! git ls-remote --exit-code origin "$ref" "$ref^{}" | awk -v ref="$ref" -v expected="$commit" '
  $2 == ref { direct = $1 }
  $2 == ref "^{}" { peeled = $1 }
  END { exit (direct == "" || expected != (peeled != "" ? peeled : direct)) }'; then
  echo "::error::The release tag no longer points to the build commit."
  exit 1
fi
echo "publish=true" >>"$output"
