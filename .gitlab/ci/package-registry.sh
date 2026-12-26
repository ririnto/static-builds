#!/usr/bin/env sh

fail() {
  echo "$*" >&2
  exit 1
}

registry_setup() {
  : "${CI_JOB_TOKEN:?CI_JOB_TOKEN is required}"
  : "${CI_API_V4_URL:?CI_API_V4_URL is required}"
  case ${CI_PROJECT_ID:-} in
    '' | *[!0-9]*) fail "Expected a numeric CI_PROJECT_ID." ;;
  esac
  registry_url="${CI_API_V4_URL%/}/projects/$CI_PROJECT_ID/packages"
  registry_scratch=$(mktemp -d)
  trap 'rm -rf "$registry_scratch"' EXIT
}

manifest_versions() {
  jq -ecs '
    if length != 1 or (.[0] | type != "object" or length == 0) then
      error("Expected one nonempty release manifest")
    else .[0] end
    | to_entries | sort_by(.key) | map(
      .key as $target
      | if (.value.version_env_var | type != "string" or length == 0) or
           (.value.env | type != "object")
        then error("Invalid release metadata for " + $target) else . end
      | (.value.env[.value.version_env_var]) as $version
      | if ($target | test("\\A[A-Za-z0-9_][A-Za-z0-9_-]*\\z")) and
           ($version | type == "string" and test("\\A[A-Za-z0-9_][A-Za-z0-9_.+-]*\\z"))
        then {target: $target, version: $version}
        else error("Invalid release metadata for " + $target) end
    )
  ' metadata.json
}

registry_request() {
  curl -q --silent --show-error --globoff --proto '=http,https' \
    --header "JOB-TOKEN: $CI_JOB_TOKEN" "$@"
}

registry_pages() {
  url=$1
  shift
  page=1
  : >"$registry_scratch/pages"
  while :; do
    response=$(registry_request --get --data-urlencode 'per_page=100' --data-urlencode "page=$page" \
      --output "$registry_scratch/page" --write-out '{"status":%{http_code},"headers":%{header_json}}' "$url" "$@")
    status=$(printf '%s\n' "$response" | jq -er '.status')
    if [ "$status" != 200 ]; then
      fail "GitLab package listing failed for $url on page $page (HTTP $status)."
    fi
    jq -ecs '
      if length == 1 and (.[0] | type == "array") then .[0]
      else error("Expected one array from GitLab package listing") end
    ' "$registry_scratch/page" >>"$registry_scratch/pages"

    next=$(printf '%s\n' "$response" | jq -er '
      .headers
      | (.["x-next-page"] // [] | map(select(length > 0))) as $header
      | [.link[]? | split(",")[] | select(test(";\\s*rel=\"next\"\\s*$"))
        | [capture("[?&]page=(?<page>[1-9][0-9]*)(?:[&>])").page]
        | if length == 1 then .[0] else error("Invalid GitLab next-page link") end] as $link
      | ($header + $link | unique)
      | if length == 0 then "" elif length == 1 then .[0]
        else error("Conflicting GitLab next-page headers") end
    ')
    [ -n "$next" ] || break
    page=$((page + 1))
    [ "$page" = "$next" ] || fail "Unexpected GitLab next page for $url: $next."
  done
  jq -cs 'add' "$registry_scratch/pages"
}

registry_package_id() {
  package=$(registry_pages "$registry_url" --data-urlencode 'package_type=generic' \
    --data-urlencode "package_name=$1" --data-urlencode "package_version=$2")
  printf '%s\n' "$package" | jq -er --arg target "$1" --arg version "$2" '
    if any(.[]; type != "object" or
      (.id | type != "number" or . <= 0 or . != floor) or
      (.name | type != "string" or length == 0) or
      (.version | type != "string" or length == 0) or
      (.package_type | type != "string" or length == 0)) then
      error("Invalid GitLab package record")
    else map(select(.name == $target and .version == $version and .package_type == "generic")) end
    | if length == 0 then ""
      elif length == 1 and (.[0] | if has("status") then .status == "default" else true end) then .[0].id
      else error("Ambiguous GitLab package for " + $target + " " + $version) end
  '
}

registry_files() {
  package_id=$(registry_package_id "$1" "$2")
  if [ -z "$package_id" ]; then
    echo '{}'
    return
  fi

  files=$(registry_pages "$registry_url/$package_id/package_files")
  printf '%s\n' "$files" | jq -ec --arg version "$2" '
    [$version + ".tgz", $version + ".tgz.sha256",
     $version + "-musl.tgz", $version + "-musl.tgz.sha256"] as $expected
    | if any(.[]; type != "object" or (.file_name | type != "string" or length == 0)) then
        error("Invalid GitLab package file record")
      else . end
    | reduce (.[] | .file_name as $name | select($expected | index($name))) as $file
        ({}; $file.file_name as $name
          | if has($name) then error("Duplicate GitLab package file " + $name)
            elif ($file.file_sha256 | type == "string" and test("\\A[0-9A-Fa-f]{64}\\z")) then
              .[$name] = ($file.file_sha256 | ascii_downcase)
            else error("Invalid GitLab package file checksum for " + $name) end)
  '
}
