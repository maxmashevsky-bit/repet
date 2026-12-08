#!/bin/sh

release_targets='api web pdf-extractor postgres proxy telegram-bot learning-telegram-bot learning-vk-bot'

file_digest() {
  digest_output=$(openssl dgst -sha256 -r < "$1") || return 1
  printf 'sha256:%s\n' "${digest_output%% *}"
}

validate_release_context() {
  printf '%s\n' "$1" | grep -Eq '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$' &&
  printf '%s\n' "$2" | grep -Eq '^https://[A-Za-z0-9][A-Za-z0-9.-]*\.[A-Za-z]{2,}$' &&
  case "$3" in ci|staging|production) true ;; *) false ;; esac &&
  case "$4" in linux/amd64|linux/arm64) true ;; *) false ;; esac
}

validate_image_manifest() {
  check_manifest=$1
  check_metadata=$2
  check_digest=$(file_digest "$check_manifest") || return 1
  check_config=$(jq -er '
    select(.schemaVersion == 2 and .mediaType == "application/vnd.oci.image.manifest.v1+json") |
    .config.digest | select(test("^sha256:[a-f0-9]{64}$"))' "$check_manifest") || return 1
  jq -e --arg digest "$check_digest" --arg config "$check_config" '
    .["containerimage.digest"] == $digest and .["containerimage.config.digest"] == $config and
    (.["buildx.build.provenance"] | type == "object" and length > 0)
  ' "$check_metadata" >/dev/null
}

validate_archive_config() {
  archive_config=$(skopeo inspect --config "oci-archive:$1") || return 1
  printf '%s\n' "$archive_config" | jq -e --arg revision "$2" --arg version "$3" --arg platform "$4" '
    (.os + "/" + .architecture) == $platform and
    .config.Labels["org.opencontainers.image.revision"] == $revision and
    .config.Labels["org.opencontainers.image.version"] == $version
  ' >/dev/null
}

validate_scan_reports() {
  scan_config=$(jq -er '.config.digest' "$3") || return 1
  sbom_digest=$(file_digest "$3") || return 1
  jq -e --arg config "$scan_config" '
    .SchemaVersion == 2 and .ArtifactType == "container_image" and .Metadata.ImageID == $config and
    (.Results | type == "array" and length > 0) and
    ([.Results[] | .Vulnerabilities[]? | select(.Severity == "HIGH" or .Severity == "CRITICAL")] | length == 0)
  ' "$1" >/dev/null &&
  jq -e --arg image "repet-$4@$sbom_digest" '
    .spdxVersion == "SPDX-2.3" and .name == $image and
    (.packages | type == "array" and length > 0)
  ' "$2" >/dev/null
}
