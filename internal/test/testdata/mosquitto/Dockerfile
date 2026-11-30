# Test image: Mosquitto with the homeassistant-go test configuration baked in.
FROM eclipse-mosquitto:2
COPY mosquitto.conf /mosquitto/config/mosquitto.conf
COPY password.txt /mosquitto/config/password.txt
RUN chown mosquitto:mosquitto /mosquitto/config/password.txt && \
    chmod 0640 /mosquitto/config/password.txt
