# Test image: Mosquitto with the homeassistant-go test configuration baked in.
# certs/ is written by `go run ./internal/testpki/cmd/gen`; its keys protect
# nothing outside this image.
FROM eclipse-mosquitto:2
COPY mosquitto.conf /mosquitto/config/mosquitto.conf
COPY password.txt /mosquitto/config/password.txt
COPY certs/ /mosquitto/config/certs/
RUN chown -R mosquitto:mosquitto /mosquitto/config/password.txt /mosquitto/config/certs && \
    chmod 0640 /mosquitto/config/password.txt
