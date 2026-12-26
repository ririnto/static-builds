#!/usr/bin/env sh

set -eu

. .gitlab/ci/package-registry.sh

[ "$#" -eq 0 ] || fail "Usage: sh .gitlab/ci/publish-package.sh"
if [ "${CI_PIPELINE_SOURCE:-}" != parent_pipeline ] ||
  [ "${PACKAGE_PARENT_SOURCE:-}" != push ] ||
  [ -n "${CI_COMMIT_TAG:-}" ] ||
  [ -z "${CI_COMMIT_BRANCH:-}" ] ||
  [ "$CI_COMMIT_BRANCH" != "${CI_DEFAULT_BRANCH:-}" ]; then
  fail "Generic packages can only be published by a child pipeline of a default-branch push."
fi

: "${TARGET_INPUT:?TARGET_INPUT is required}"
: "${VERSION:?VERSION is required}"
: "${TAG:?TAG is required}"
versions=$(manifest_versions)
if ! echo "$versions" | jq -e --arg target "$TARGET_INPUT" --arg version "$VERSION" \
  'any(.[]; .target == $target and .version == $version)' >/dev/null ||
  [ "$TAG" != "$TARGET_INPUT-$VERSION" ]; then
  fail "The package target, version and tag must match metadata.json."
fi

registry_setup
for suffix in .tgz -musl.tgz; do
  archive="dist/packages/$TARGET_INPUT-$TAG$suffix"
  name="$VERSION$suffix"
  go tool task manifest -- check-release "$TARGET_INPUT" "$archive"
  checksum=$(tr 'A-F' 'a-f' <"$archive.sha256")
  ln -s "$PWD/$archive" "$registry_scratch/$name"
  printf '%s  %s\n' "$checksum" "$name" >"$registry_scratch/$name.sha256"
  checksum_hash=$(sha256sum <"$registry_scratch/$name.sha256")
  jq -nc --arg name "$name" --arg hash "$checksum" --arg checksum_hash "${checksum_hash%% *}" \
    '{($name): $hash, ($name + ".sha256"): $checksum_hash}' >>"$registry_scratch/digests"
done
local_files=$(jq -cs 'add' "$registry_scratch/digests")

remote_files=$(registry_files "$TARGET_INPUT" "$VERSION")
if [ "$(printf '%s\n' "$remote_files" | jq -r 'length')" -eq 4 ]; then
  echo "GitLab package $TARGET_INPUT $VERSION is complete."
  exit 0
fi
printf '%s\n' "$remote_files" | jq -r --argjson local "$local_files" '
  . as $remote
  | if all(to_entries[]; $local[.key] == .value) then
      (($local | keys_unsorted) - ($remote | keys_unsorted))[]
    else error("Existing GitLab package file checksum conflicts with local bytes") end
' >"$registry_scratch/missing"

while read -r name; do
  path=$(jq -nr --arg target "$TARGET_INPUT" --arg version "$VERSION" --arg file "$name" \
    '[$target, $version, $file] | map(@uri) | join("/")')
  status=$(registry_request --upload-file "$registry_scratch/$name" --output /dev/null \
    --write-out '%{http_code}' "$registry_url/generic/$path")
  [ "$status" = 201 ] || fail "GitLab package upload failed for $name (HTTP $status)."
done <"$registry_scratch/missing"

remote_files=$(registry_files "$TARGET_INPUT" "$VERSION")
if ! printf '%s\n' "$remote_files" | jq -e --argjson local "$local_files" '. == $local' >/dev/null; then
  fail "GitLab package $TARGET_INPUT $VERSION failed final file verification."
fi
echo "Published GitLab package $TARGET_INPUT $VERSION."
