# Test image: pinned Home Assistant with the homeassistant-go test configuration baked in.
# The configuration is baked into the image (instead of bind-mounted) so the
# harness also works with remote/VM docker daemons that cannot see this
# repository's filesystem (e.g. Docker Desktop from inside a devcontainer).
#
# The tag is pinned; docker-compose.yaml, container.sh and UPSTREAM.md name the
# same one (pins_test.go). HA_GO_TEST_HA_TAG overrides it: the nightly CI run
# uses "stable" to notice a new release.
ARG HA_VERSION=2026.11.3
FROM ghcr.io/home-assistant/home-assistant:${HA_VERSION}
COPY config/ /config/
