#!/bin/sh
# Runs extract.py inside a Home Assistant image and writes its JSON to the
# directory given as the first argument. Usage (from the repository root):
#
#   internal/gen/extract/run.sh internal/gen/spec/core    (`make fetch-spec`)
#
# The image is the one the integration suite is pinned to; HA_GO_TEST_HA_TAG
# overrides the tag ("stable" finds upstream drift). It uses Apple's
# `container` CLI where there is one, else docker; CONTAINER_RUNTIME overrides.
set -eu

out=${1:?usage: run.sh <output directory>}
here=$(cd "$(dirname "$0")" && pwd)
dockerfile="$here/../../test/testdata/homeassistant/Dockerfile"
tag=${HA_GO_TEST_HA_TAG:-$(sed -n 's/^ARG HA_VERSION=//p' "$dockerfile")}
image="ghcr.io/home-assistant/home-assistant:$tag"

if [ -z "${CONTAINER_RUNTIME:-}" ]; then
	if command -v container >/dev/null 2>&1; then CONTAINER_RUNTIME=container; else CONTAINER_RUNTIME=docker; fi
fi

case "$CONTAINER_RUNTIME" in
container)
	container image pull "$image" >/dev/null
	digest=$(container image inspect "$image" | sed -n 's/.*"digest" *: *"\(sha256:[0-9a-f]*\)".*/\1/p' | head -n 1)
	;;
docker)
	docker pull --quiet "$image" >/dev/null
	digest=$(docker image inspect --format '{{index .RepoDigests 0}}' "$image" | sed 's/.*@//')
	;;
*)
	echo "unknown CONTAINER_RUNTIME $CONTAINER_RUNTIME" >&2
	exit 2
	;;
esac
[ -n "$digest" ] || { echo "cannot find the digest of $image" >&2; exit 1; }

mkdir -p "$out"
out=$(cd "$out" && pwd)
# Only the script is visible to Python besides the image's own packages.
"$CONTAINER_RUNTIME" run --rm \
	--env "HA_IMAGE=$image" --env "HA_IMAGE_DIGEST=$digest" --env PYTHONDONTWRITEBYTECODE=1 \
	--volume "$here:/extract" --volume "$out:/out" \
	--entrypoint python3 "$image" /extract/extract.py
