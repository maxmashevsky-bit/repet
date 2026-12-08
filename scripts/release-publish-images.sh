#!/bin/sh
set -eu

repo=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
. "$repo/scripts/release-oci-functions.sh"
mode=${1:?Set verify or publish}
bundle=${2:?Set a verified bundle directory}
source=${3:?Set the tagged source commit}
version=${REPET_RELEASE_TAG:?Set the release tag}
preview=${REPET_RELEASE_HTML_PREVIEW_ORIGIN:?Set the preview origin}
environment=${REPET_RELEASE_ENVIRONMENT:?Set the release environment}
platform=${REPET_RELEASE_PLATFORM:-linux/amd64}
validate_release_context "$version" "$preview" "$environment" "$platform"
printf '%s\n' "$source" | grep -Eq '^[a-f0-9]{40}$'
reports="$bundle/evidence"
verified="$reports/verified.json"
archives="$bundle/archives"
work=$(mktemp -d "${TMPDIR:-/tmp}/repet-release-check.XXXXXXXX")
trap 'rm -rf "$work"' EXIT

target_names=$(printf '%s\n' $release_targets | jq -R . | jq -s .)
jq -e --arg source "$source" --arg version "$version" --arg preview "$preview" \
  --arg environment "$environment" --arg platform "$platform" --argjson targets "$target_names" '
    .schema == 1 and .source == $source and .tag == $version and .preview_origin == $preview and
    .environment == $environment and .platform == $platform and
    [.images[].target] == $targets
  ' "$verified" >/dev/null

check_digest() {
  test -f "$1" && test ! -L "$1" && test "$(file_digest "$1")" = "$2" || {
    printf 'Release bundle file failed checksum validation: %s\n' "$1" >&2
    return 1
  }
}

check_digest "$reports/base-images.env" "$(jq -er '.base_images' "$verified")"
check_digest "$reports/trivy-version.json" "$(jq -er '.trivy_version' "$verified")"
check_digest "$reports/smoke.log" "$(jq -er '.smoke' "$verified")"
grep -Fxq "Release smoke passed for $version" "$reports/smoke.log"

for target in $release_targets; do
  image=$(jq -ce --arg target "$target" '.images[] | select(.target == $target)' "$verified")
  archive="$archives/$target.tar"
  manifest="$reports/$target.manifest.json"
  build="$reports/$target.build.json"
  scan="$reports/$target.trivy.json"
  sbom="$reports/$target.spdx.json"
  check_digest "$archive" "$(printf '%s' "$image" | jq -er '.archive')"
  check_digest "$manifest" "$(printf '%s' "$image" | jq -er '.digest')"
  check_digest "$build" "$(printf '%s' "$image" | jq -er '.build')"
  check_digest "$scan" "$(printf '%s' "$image" | jq -er '.trivy')"
  check_digest "$sbom" "$(printf '%s' "$image" | jq -er '.sbom')"
  validate_image_manifest "$manifest" "$build"
  validate_archive_config "$archive" "$source" "$version" "$platform"
  validate_scan_reports "$scan" "$sbom" "$manifest" "$target"
  skopeo inspect --raw "oci-archive:$archive" > "$work/$target.manifest.json"
  cmp -s "$work/$target.manifest.json" "$manifest"
  test "$(jq -er '.config.digest' "$manifest")" = "$(printf '%s' "$image" | jq -er '.config')"
done

if [ "$mode" = verify ]; then
  printf 'All eight release image archives, manifests and reports verified\n'
  exit 0
fi
test "$mode" = publish
case "$environment" in staging|production) ;; *) exit 2 ;; esac
repository=${REPET_RELEASE_REPOSITORY:?Set the destination repository below ghcr.io}
printf '%s\n' "$repository" | grep -Eq '^ghcr\.io/[a-z0-9][a-z0-9_.-]*/[a-z0-9][a-z0-9_.-]*$'
repository="$repository/$environment"
: "${REGISTRY_AUTH_FILE:?Set the isolated registry auth file}"

# Refuse a different manifest on an existing version before copying any image.
for target in $release_targets; do
  ref="$repository/$target:$version"
  if skopeo inspect --raw "docker://$ref" > "$work/$target.remote.json" 2> "$work/$target.remote.error"; then
    if ! cmp -s "$work/$target.remote.json" "$work/$target.manifest.json"; then
      printf 'Release tag already points to a different digest: %s\n' "$ref" >&2
      exit 1
    fi
    : > "$work/$target.published"
  else
    grep -Eiq 'manifest unknown|name unknown' "$work/$target.remote.error" || {
      cat "$work/$target.remote.error" >&2
      exit 1
    }
  fi
done

for target in $release_targets; do
  ref="$repository/$target:$version"
  digest=$(file_digest "$work/$target.manifest.json")
  if [ ! -f "$work/$target.published" ]; then
    skopeo copy --preserve-digests --digestfile "$work/$target.pushed-digest" \
      "oci-archive:$archives/$target.tar" "docker://$ref" >&2
    test "$(cat "$work/$target.pushed-digest")" = "$digest"
  fi
  skopeo inspect --raw "docker://$ref" > "$work/$target.remote.json"
  cmp -s "$work/$target.remote.json" "$work/$target.manifest.json"
  printf '%s/%s@%s\n' "$repository" "$target" "$digest"
done
