#!/usr/bin/env sh

set -e

# The outer GoReleaser invocation owns publication.
unset PREPARE_RELEASE RELEASE_ARCHIVE RELEASE_MUSL_ARCHIVE RELEASE_VERSION GITLAB_TOKEN GITHUB_TOKEN GORELEASER_FORCE_TOKEN
go tool task download -- "$TARGET"
mkdir -p dist/release-inputs
for libc in musl glibc; do
  go tool task "build:$libc" -- "$TARGET" \
    --output "type=local,dest=dist/$TARGET" \
    --import-cache "type=local,src=.cache/$TARGET-$libc" \
    --export-cache "type=local,dest=.cache/$TARGET-$libc,mode=max"
  BUILD_LIBC="$libc" go tool task goreleaser -- "$TARGET" release --clean --verbose --timeout=6h --snapshot --skip=before,publish,validate
  if [ "$libc" = musl ]; then
    mv "dist/$TARGET" "dist/$TARGET-musl"
    mv "dist/packages/$TARGET-$TAG-musl.tgz" "dist/packages/$TARGET-$TAG-musl.tgz.sha256" dist/release-inputs/
    go tool task manifest -- verify-release "$TARGET" "dist/release-inputs/$TARGET-$TAG-musl.tgz"
  else
    mv "dist/packages/$TARGET-$TAG.tgz" "dist/packages/$TARGET-$TAG.tgz.sha256" dist/release-inputs/
    go tool task manifest -- verify-release "$TARGET" "dist/release-inputs/$TARGET-$TAG.tgz"
  fi
done
rm -rf dist/packages

if [ -n "${CI_COMMIT_TAG:-}" ]; then
  ref="refs/tags/$CI_COMMIT_TAG"
  remote_refs=$(git ls-remote --exit-code origin "$ref" "$ref^{}")
  printf '%s\n' "$remote_refs" |
    awk -v ref="$ref" -v expected="$CI_COMMIT_SHA" '
      $2 == ref { direct = $1 }
      $2 == ref "^{}" { peeled = $1 }
      END { exit (expected == "" || expected != (peeled != "" ? peeled : direct)) }'
fi
