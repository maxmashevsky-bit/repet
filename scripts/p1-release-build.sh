#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
version=${1:?Set a SemVer tag}
output=${2:?Set a directory for image metadata}
: "${REPET_RELEASE_HTML_PREVIEW_ORIGIN:?Set the public HTML origin for the target environment}"
printf '%s\n' "$version" | grep -Eq '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
printf '%s\n' "$REPET_RELEASE_HTML_PREVIEW_ORIGIN" | grep -Eq '^https://[A-Za-z0-9][A-Za-z0-9.-]*\.[A-Za-z]{2,}$'
mkdir -p "$output"
export SOURCE_DATE_EPOCH
SOURCE_DATE_EPOCH=$(git show -s --format=%ct HEAD)
commit=$(git rev-parse HEAD)
set --
while IFS= read -r line; do
  printf '%s\n' "$line" | grep -Eq '^[A-Z_]+=[A-Za-z0-9/_.:-]+@sha256:[a-f0-9]{64}$'
  set -- "$@" --build-arg "$line"
done < deploy/release-base-images.env
if [ -z "$(git status --porcelain)" ]; then
  set -- "$@" --label "org.opencontainers.image.revision=$commit"
fi
for target in api web pdf-extractor postgres proxy telegram-bot learning-telegram-bot learning-vk-bot; do
  docker buildx build "$@" --target "$target" --platform "${REPET_RELEASE_PLATFORM:-linux/amd64}" --load \
    --build-arg "HTML_PREVIEW_PUBLIC_URL=$REPET_RELEASE_HTML_PREVIEW_ORIGIN" \
    --label "org.opencontainers.image.version=$version" \
    --metadata-file "$output/$target.build.json" -t "repet-$target:$version" .
done
