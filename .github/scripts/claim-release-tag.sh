#!/usr/bin/env bash
set -euo pipefail

mode=$1
tag=$2
commit=$(git rev-parse HEAD)
ref="refs/tags/$tag"
git check-ref-format "$ref"

case "$mode" in
  automatic)
    if ! gh api --method POST "repos/$GITHUB_REPOSITORY/git/refs" \
      --raw-field "ref=$ref" --raw-field "sha=$commit" --silent; then
      if git ls-remote --exit-code --refs origin "$ref" |
        awk -F '\t' -v ref="$ref" '$2 == ref { found = 1 } END { exit !found }'; then
        echo "::notice::Skipping automatic publication because $ref already exists."
        echo "publish=false" >>"$GITHUB_OUTPUT"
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
echo "publish=true" >>"$GITHUB_OUTPUT"
