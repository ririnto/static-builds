#!/usr/bin/env sh

set -eu

. .gitlab/ci/package-registry.sh

[ "$#" -eq 0 ] || fail "Usage: sh .gitlab/ci/select-packages.sh"

registry_setup
versions=$(manifest_versions)
echo "$versions" | jq -r '.[] | "\(.target) \(.version)"' >"$registry_scratch/versions"
: >"$registry_scratch/selected"
while read -r target version; do
  package_id=$(registry_package_id "$target" "$version")
  if [ -z "$package_id" ]; then
    echo "$target" >>"$registry_scratch/selected"
  fi
done <"$registry_scratch/versions"
jq -cRs 'split("\n") | map(select(length > 0))' "$registry_scratch/selected"
