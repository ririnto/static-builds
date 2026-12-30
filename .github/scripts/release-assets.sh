#!/usr/bin/env bash
set -eo pipefail

mode=${1:?Expected release asset operation.}
archive=${2:?Expected local archive prefix.}
version=${3:?Expected upstream version.}
tag=${TAG:?Expected a release tag.}
repo=${GITHUB_REPOSITORY:?Expected a repository.}
commit=$(git rev-parse HEAD)
case "$mode" in
  publish | check) ;;
  *) exit 1 ;;
esac

scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT
mkdir "$scratch/expected" "$scratch/actual"
for suffix in .tgz -musl.tgz; do
  cp "$archive$suffix" "$scratch/expected/$version$suffix"
  cp "$archive$suffix.sha256" "$scratch/expected/$version$suffix.sha256"
done
cd "$scratch/expected"
files=("$version.tgz" "$version.tgz.sha256" "$version-musl.tgz" "$version-musl.tgz.sha256")
for file in "${files[@]}"; do
  digest=$(sha256sum <"$file")
  jq -nc --arg name "$file" --arg digest "sha256:${digest%% *}" '{key:$name,value:$digest}'
done | jq -s 'from_entries' >"$scratch/digests.json"

if response=$(gh api "repos/$repo/releases/tags/$tag"); then
  jq -e --arg tag "$tag" --slurpfile expected "$scratch/digests.json" '
    .tag_name == $tag and .draft == false and .prerelease == false and
    (.body | contains("<!-- static-builds:dual-libc-v1 -->")) and
    (.assets | type == "array" and (map(.name) | unique | length) == length and
      all(.[]; .name as $name | ($expected[0] | has($name)) and .state == "uploaded" and .digest == $expected[0][$name]))
  ' <<<"$response"
else
  if [ "$mode" != publish ] || ! jq -e '.status == "404" and .message == "Not Found"' <<<"$response"; then
    exit 1
  fi
  latest=()
  if [[ $tag =~ -libc-[0-9]+$ ]]; then
    latest+=(--latest=false)
  fi
  gh release create "$tag" --repo "$repo" --verify-tag --target "$commit" --title "$tag" \
    --notes '<!-- static-builds:dual-libc-v1 -->' "${latest[@]}"
  response=$(gh api "repos/$repo/releases/tags/$tag")
  jq -e --arg tag "$tag" '.tag_name == $tag and .draft == false and .prerelease == false and .assets == []' <<<"$response"
fi

missing=()
for file in "${files[@]}"; do
  if ! jq -e --arg name "$file" 'any(.assets[]; .name == $name)' <<<"$response"; then
    missing+=("$file")
  fi
done
if [ "$mode" = publish ]; then
  if [ "${#missing[@]}" -gt 0 ]; then
    gh release upload "$tag" --repo "$repo" "${missing[@]}"
  fi
else
  if [ "${#missing[@]}" -gt 0 ]; then
    echo "Missing release assets: ${missing[*]}" >&2
    exit 1
  fi
  for file in "${files[@]}"; do
    gh release download "$tag" --repo "$repo" --pattern "$file" --output "$scratch/actual/$file"
    cmp "$file" "$scratch/actual/$file"
  done
fi
