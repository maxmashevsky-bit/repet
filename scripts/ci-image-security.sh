#!/bin/sh
set -eu

repo=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
output=${1:?Set a directory for the image bundle and reports}
source=${2:-$repo}
mkdir -p "$output"
output=$(CDPATH= cd -- "$output" && pwd)
source=$(CDPATH= cd -- "$source" && pwd)
version=${REPET_RELEASE_TAG:-v0.0.0}
preview=${REPET_RELEASE_HTML_PREVIEW_ORIGIN:-https://html.repet.example}
environment=${REPET_RELEASE_ENVIRONMENT:-ci}
platform=${REPET_RELEASE_PLATFORM:-linux/amd64}
trivy=aquasec/trivy:0.77.0@sha256:6c905f47039ccead7e05e9c452b9a880e02d5a410d7eb6b70fa71fd9f7f54a36
syft=anchore/syft:v1.57.2@sha256:e97e20b6e6d1699c60296b66ab337941724f9bd06ac279d893eda89601fc4b2a
archives="$output/archives"
reports="$output/evidence"
mkdir "$archives" "$reports"

. "$repo/scripts/release-oci-functions.sh"
validate_release_context "$version" "$preview" "$environment" "$platform"
revision=$(git -C "$source" rev-parse HEAD)
SOURCE_DATE_EPOCH=$(git -C "$source" show -s --format=%ct HEAD)
export SOURCE_DATE_EPOCH
export BUILDX_METADATA_PROVENANCE=max

set --
while IFS= read -r line; do
  printf '%s\n' "$line" | grep -Eq '^[A-Z_]+=[A-Za-z0-9/_.:-]+@sha256:[a-f0-9]{64}$'
  set -- "$@" --build-arg "$line"
done < "$source/deploy/release-base-images.env"
cp "$source/deploy/release-base-images.env" "$reports/base-images.env"

work=$(mktemp -d "$output/work.XXXXXX")
trap 'rm -rf "$work"' EXIT
cache="$work/trivy"
mkdir "$cache"
scanner_user="$(id -u):$(id -g)"
docker run --rm --user "$scanner_user" -v "$cache:/cache" "$trivy" --cache-dir /cache image --download-db-only \
  --db-repository ghcr.io/aquasecurity/trivy-db:2 --db-repository mirror.gcr.io/aquasec/trivy-db:2 \
  > "$reports/trivy-database.log"
docker run --rm --network none --user "$scanner_user" -v "$cache:/cache:ro" "$trivy" --cache-dir /cache version --format json \
  > "$reports/trivy-version.json"
failed=0

for target in $release_targets; do
  archive="$archives/$target.tar"
  layout="$work/$target"
  docker buildx build "$@" --target "$target" --platform "$platform" --provenance=false --sbom=false \
    --build-arg "HTML_PREVIEW_PUBLIC_URL=$preview" \
    --label "org.opencontainers.image.revision=$revision" --label "org.opencontainers.image.version=$version" \
    --metadata-file "$reports/$target.build.json" --output "type=oci,tar=false,dest=$layout" "$source"

  tar --format=ustar -C "$layout" -cf "$archive" oci-layout index.json blobs
  skopeo inspect --raw "oci:$layout" > "$reports/$target.manifest.json"
  validate_image_manifest "$reports/$target.manifest.json" "$reports/$target.build.json"
  validate_archive_config "$archive" "$revision" "$version" "$platform"
  if ! docker run --rm --network none --user "$scanner_user" -v "$layout:/scan/image:ro" \
      -v "$cache:/cache:ro" -v "$reports:/reports" "$trivy" --cache-dir /cache \
      image --input /scan/image --cache-backend memory --skip-db-update --skip-java-db-update --offline-scan \
      --ignorefile '' --scanners vuln \
      --format json --output "/reports/$target.trivy.json"; then
    failed=1
  fi
  digest=$(file_digest "$reports/$target.manifest.json")
  docker run --rm --network none -e SYFT_CHECK_FOR_APP_UPDATE=false -v "$layout:/scan/image:ro" "$syft" \
    scan oci-dir:/scan/image --source-name "repet-$target@$digest" --source-version "$digest" \
    -o spdx-json@2.3 > "$reports/$target.spdx.json"
  if ! validate_scan_reports "$reports/$target.trivy.json" "$reports/$target.spdx.json" "$reports/$target.manifest.json" "$target"; then
    printf 'Image security or SBOM verification failed for %s\n' "$target" >&2
    failed=1
  fi
  skopeo copy "oci-archive:$archive" "docker-daemon:repet-$target:$version"
  # Recent Docker engines can report the manifest digest as the image ID.
  skopeo inspect --raw "docker-daemon:repet-$target:$version" > "$reports/$target.loaded-manifest.json"
  actual_config=$(jq -er '.config.digest' "$reports/$target.loaded-manifest.json")
  test "$actual_config" = "$(jq -er '.config.digest' "$reports/$target.manifest.json")"
done

test "$failed" = 0
REPET_RELEASE_VERIFIED_MANIFESTS="$reports" sh "$repo/scripts/p1-release-smoke.sh" "$version" "$source" \
  > "$reports/smoke.log" 2>&1 || {
  cat "$reports/smoke.log" >&2
  exit 1
}
cat "$reports/smoke.log"

for target in $release_targets; do
  archive="$archives/$target.tar"
  manifest="$reports/$target.manifest.json"
  build="$reports/$target.build.json"
  scan="$reports/$target.trivy.json"
  sbom="$reports/$target.spdx.json"
  jq -n --arg name "$target" --arg digest "$(file_digest "$manifest")" \
    --arg config "$(jq -er '.config.digest' "$manifest")" --arg archive "$(file_digest "$archive")" \
    --arg build "$(file_digest "$build")" --arg scan "$(file_digest "$scan")" --arg sbom "$(file_digest "$sbom")" \
    '{target:$name,digest:$digest,config:$config,archive:$archive,build:$build,trivy:$scan,sbom:$sbom}'
done > "$reports/images.jsonl"

jq -n --slurpfile images "$reports/images.jsonl" --arg source "$revision" --arg version "$version" \
  --arg preview "$preview" --arg environment "$environment" --arg platform "$platform" \
  --arg base_images "$(file_digest "$reports/base-images.env")" --arg smoke "$(file_digest "$reports/smoke.log")" \
  --arg trivy_version "$(file_digest "$reports/trivy-version.json")" --arg trivy_image "$trivy" --arg syft_image "$syft" \
  '{schema:1,source:$source,tag:$version,preview_origin:$preview,environment:$environment,platform:$platform,
    base_images:$base_images,smoke:$smoke,trivy_version:$trivy_version,trivy_image:$trivy_image,syft_image:$syft_image,images:$images}' \
  > "$reports/verified.json"
