#!/bin/sh
# Starts the integration environment with Apple's `container` CLI (no docker needed) and prints
# the variables the harness reads. Usage:
#
#   eval "$(internal/test/testdata/container.sh up)"   # start, export HA_GO_TEST_URL / _BROKER
#   make integration
#   internal/test/testdata/container.sh down
#
# The container CLI and its API server must be the same version (`container system status`);
# after `brew upgrade container` run `container system stop && container system start`.
set -eu

here=$(cd "$(dirname "$0")" && pwd)
ha_port=${HA_GO_TEST_HA_PORT:-18123}
mqtt_port=${HA_GO_TEST_MQTT_PORT:-11883}
mqtts_port=${HA_GO_TEST_MQTTS_PORT:-18883}
mqtts_cert_port=${HA_GO_TEST_MQTTS_CERT_PORT:-18884}
mqtt_ws_port=${HA_GO_TEST_MQTT_WS_PORT:-19001}
emqx_port=${HA_GO_TEST_EMQX_PORT:-11885}
emqx_sha512_port=${HA_GO_TEST_EMQX_SHA512_PORT:-11886}
emqx_api_port=${HA_GO_TEST_EMQX_API_PORT:-18093}
emqx_sha512_api_port=${HA_GO_TEST_EMQX_SHA512_API_PORT:-18094}
ha_tag=${HA_GO_TEST_HA_TAG:-2026.11.3}
state=${TMPDIR:-/tmp}/ha-go-container

down() {
	container rm -f ha-go-ha ha-go-mqtt ha-go-emqx ha-go-emqx-sha512 >/dev/null 2>&1 || true
	rm -rf "$state"
}

up() {
	down
	mkdir -p "$state/mosquitto" "$state/config"

	cp "$here/mosquitto/mosquitto.conf" "$here/mosquitto/password.txt" "$state/mosquitto/"
	cp -R "$here/mosquitto/certs" "$state/mosquitto/"
	chmod 0644 "$state/mosquitto/password.txt" "$state/mosquitto/certs/"*
	container run -d --name ha-go-mqtt -p "$mqtt_port:1883" \
		-p "$mqtts_port:8883" -p "$mqtts_cert_port:8884" -p "$mqtt_ws_port:9001" \
		-v "$state/mosquitto/mosquitto.conf:/mosquitto/config/mosquitto.conf" \
		-v "$state/mosquitto/password.txt:/mosquitto/config/password.txt" \
		-v "$state/mosquitto/certs:/mosquitto/config/certs" \
		docker.io/library/eclipse-mosquitto:2 >/dev/null

	# Keep in step with the emqx services of docker-compose.yaml.
	container run -d --name ha-go-emqx -p "$emqx_port:1883" -p "$emqx_api_port:18083" \
		-e 'EMQX_AUTHENTICATION=[{mechanism=scram,backend=built_in_database,algorithm=sha256}]' \
		docker.io/emqx/emqx:5.8.9 >/dev/null
	container run -d --name ha-go-emqx-sha512 -p "$emqx_sha512_port:1883" -p "$emqx_sha512_api_port:18083" \
		-e 'EMQX_AUTHENTICATION=[{mechanism=scram,backend=built_in_database,algorithm=sha512}]' \
		docker.io/emqx/emqx:5.8.9 >/dev/null

	broker_ip=$(container inspect ha-go-mqtt | sed -n 's/.*"ipv4Address" *: *"\([0-9.]*\)\/.*/\1/p' | head -n 1)
	[ -n "$broker_ip" ] || { echo "cannot find the broker address" >&2; exit 1; }

	# The shipped config entry names the broker "mqtt" (a compose service name).
	cp -R "$here/homeassistant/config/." "$state/config/"
	if [ -f "$state/config/.storage/core.config_entries" ]; then
		sed "s/\"broker\": \"mqtt\"/\"broker\": \"$broker_ip\"/" "$state/config/.storage/core.config_entries" >"$state/entries.json"
		mv "$state/entries.json" "$state/config/.storage/core.config_entries"
	fi
	container run -d --name ha-go-ha -p "$ha_port:8123" -e TZ=UTC -c 4 -m 2048M \
		-v "$state/config:/config" \
		"ghcr.io/home-assistant/home-assistant:$ha_tag" >/dev/null

	i=0
	until curl -fs "http://127.0.0.1:$ha_port/api/onboarding" >/dev/null 2>&1; do
		i=$((i + 1))
		[ "$i" -lt 120 ] || { echo "Home Assistant did not come up" >&2; exit 1; }
		sleep 3
	done
	echo "export HA_GO_TEST_URL=http://127.0.0.1:$ha_port/"
	echo "export HA_GO_TEST_BROKER=tcp://127.0.0.1:$mqtt_port"
}

case "${1:-}" in
up) up ;;
down) down ;;
*) echo "usage: $0 up|down" >&2; exit 2 ;;
esac
