// Package test provides a shared integration test harness that runs a real
// Home Assistant instance together with a Mosquitto MQTT broker using docker
// compose.
//
// The package intentionally only depends on the standard library so that
// in-package tests of the root homeassistant-go package can import it without creating an
// import cycle.
package test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

const (
	// Username and Password are the Home Assistant owner credentials created
	// by the harness during onboarding.
	Username = "homeassistant-go"
	Password = "ha-integration"

	// MQTTUsername and MQTTPassword authenticate against the Mosquitto broker
	// (anonymous access is allowed as well).
	MQTTUsername = "ha_user"
	MQTTPassword = "ha_pass"

	composeProject = "ha-test"

	defaultHAPort   = "18123"
	defaultMQTTPort = "11883"
)

// Harness describes the running integration environment.
type Harness struct {
	// BaseURL is the Home Assistant HTTP base URL, e.g. "http://localhost:18123/".
	BaseURL string
	// WSURL is the Home Assistant WebSocket API URL.
	WSURL string
	// BrokerURL is the MQTT broker URL, e.g. "tcp://localhost:11883".
	BrokerURL string
	// MTLSPasswordBrokerURL is the same Mosquitto's listener requiring a
	// client certificate and MQTTUsername's password, e.g.
	// "mqtts://localhost:18883".
	MTLSPasswordBrokerURL string
	// MTLSBrokerURL is its listener requiring a client certificate alone,
	// whose common name becomes the user name, e.g. "mqtts://localhost:18884".
	MTLSBrokerURL string
	// WebSocketBrokerURL is its MQTT-over-WebSocket listener, which like
	// BrokerURL admits anonymous clients, e.g. "ws://localhost:19001".
	WebSocketBrokerURL string
	// Token is a Home Assistant access token for the harness user.
	Token string
}

var (
	once     sync.Once
	harness  *Harness
	startErr error
)

// Start boots (or reuses) the docker compose environment and returns the
// harness. It is safe to call from multiple tests; the environment is started
// at most once per test binary.
func Start(t testing.TB) *Harness {
	t.Helper()
	once.Do(func() {
		harness, startErr = start()
	})
	if startErr != nil {
		t.Fatalf("failed to start integration environment: %v", startErr)
	}
	return harness
}

// Stop tears down the docker compose environment. It is intended to be called
// from TestMain after m.Run(). Set HA_GO_TEST_KEEP=1 to keep the environment
// running for inspection and faster local iterations.
func Stop() {
	if external() {
		return
	}
	if os.Getenv("HA_GO_TEST_KEEP") != "" {
		fmt.Println("HA_GO_TEST_KEEP set, keeping integration environment running")
		return
	}
	if err := compose(context.Background(), "down", "--volumes", "--remove-orphans"); err != nil {
		fmt.Printf("failed to stop integration environment: %v\n", err)
	}
}

func start() (*Harness, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	var h *Harness
	if external() {
		var err error
		if h, err = externalHarness(); err != nil {
			return nil, err
		}
	} else {
		// The root and api test binaries run one after the other; the second must reuse the
		// stack the first left up, since `up --build` can recreate both containers.
		if !stackUp() {
			if err := compose(ctx, "up", "--build", "--detach", "--wait"); err != nil {
				return nil, fmt.Errorf("docker compose up: %w", err)
			}
		}
		host, err := resolveDockerHost(ctx)
		if err != nil {
			return nil, err
		}
		h = &Harness{
			BaseURL:   fmt.Sprintf("http://%s/", net.JoinHostPort(host, haPort())),
			WSURL:     fmt.Sprintf("ws://%s/api/websocket", net.JoinHostPort(host, haPort())),
			BrokerURL: fmt.Sprintf("tcp://%s", net.JoinHostPort(host, mqttPort())),
		}
	}

	if err := h.addTLSBrokers(); err != nil {
		return nil, err
	}

	if err := waitForHTTP(ctx, h.BaseURL); err != nil {
		return nil, err
	}

	token, err := createToken(ctx, h.BaseURL)
	if err != nil {
		return nil, err
	}
	h.Token = token

	if err := waitForEntities(ctx, h,
		"sensor.test_temperature",
		"binary_sensor.test_motion",
		"light.test_light",
		"switch.test_switch",
		"cover.test_cover",
		"climate.test_thermostat",
	); err != nil {
		return nil, err
	}

	return h, nil
}

// Environment variables that point the harness at a Home Assistant and a broker started by
// something other than docker compose (for example testdata/container.sh). Both must be set;
// the harness then neither starts nor stops anything.
const (
	envURL    = "HA_GO_TEST_URL"
	envBroker = "HA_GO_TEST_BROKER"
)

func external() bool { return os.Getenv(envURL) != "" || os.Getenv(envBroker) != "" }

func externalHarness() (*Harness, error) {
	return externalHarnessFrom(os.Getenv(envURL), os.Getenv(envBroker))
}

// externalHarnessFrom builds a Harness from a Home Assistant base URL such as
// "http://127.0.0.1:18123/" and a broker URL such as "tcp://127.0.0.1:11883".
func externalHarnessFrom(haURL, broker string) (*Harness, error) {
	if haURL == "" || broker == "" {
		return nil, fmt.Errorf("%s and %s must both be set to use an external environment", envURL, envBroker)
	}
	u, err := url.Parse(haURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("%s=%q is not an http(s) URL", envURL, haURL)
	}
	ws := "ws"
	if u.Scheme == "https" {
		ws = "wss"
	}
	return &Harness{
		BaseURL:   fmt.Sprintf("%s://%s/", u.Scheme, u.Host),
		WSURL:     fmt.Sprintf("%s://%s/api/websocket", ws, u.Host),
		BrokerURL: broker,
	}, nil
}

// addTLSBrokers derives the TLS listeners' URLs from BrokerURL's host: compose
// and container.sh publish all three ports of the one Mosquitto.
func (h *Harness) addTLSBrokers() error {
	u, err := url.Parse(h.BrokerURL)
	if err != nil || u.Hostname() == "" {
		return fmt.Errorf("broker URL %q has no host", h.BrokerURL)
	}
	h.MTLSPasswordBrokerURL = "mqtts://" + net.JoinHostPort(u.Hostname(), envOr("HA_GO_TEST_MQTTS_PORT", "18883"))
	h.MTLSBrokerURL = "mqtts://" + net.JoinHostPort(u.Hostname(), envOr("HA_GO_TEST_MQTTS_CERT_PORT", "18884"))
	h.WebSocketBrokerURL = "ws://" + net.JoinHostPort(u.Hostname(), envOr("HA_GO_TEST_MQTT_WS_PORT", "19001"))
	return nil
}

// CertsDir holds the test PKI the TLS listeners use: ca.crt, client.crt,
// client.key, and untrusted.crt and untrusted.key from an authority the broker
// does not trust. Their certificate is for localhost.
func CertsDir() string { return filepath.Join(testdataDir(), "mosquitto", "certs") }

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func haPort() string {
	if p := os.Getenv("HA_GO_TEST_HA_PORT"); p != "" {
		return p
	}
	return defaultHAPort
}

func mqttPort() string {
	if p := os.Getenv("HA_GO_TEST_MQTT_PORT"); p != "" {
		return p
	}
	return defaultMQTTPort
}

func testdataDir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "testdata")
}

func compose(ctx context.Context, args ...string) error {
	cmd := exec.CommandContext(ctx, "docker", append([]string{
		"compose",
		"--project-name", composeProject,
		"--file", filepath.Join(testdataDir(), "docker-compose.yaml"),
	}, args...)...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// stackUp reports whether Home Assistant and the broker already accept connections on localhost.
func stackUp() bool {
	for _, port := range []string{haPort(), mqttPort()} {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("localhost", port), time.Second)
		if err != nil {
			return false
		}
		_ = conn.Close()
	}
	return true
}

// resolveDockerHost figures out on which host the published container ports
// are reachable. On a plain docker host this is localhost; from inside a
// devcontainer talking to a Docker Desktop daemon it is host.docker.internal.
// The Mosquitto port is used as probe because the broker is healthy (and thus
// accepting connections) as soon as compose up --wait returns.
func resolveDockerHost(ctx context.Context) (string, error) {
	if host := os.Getenv("HA_GO_TEST_HOST"); host != "" {
		return host, nil
	}
	candidates := []string{"localhost", "host.docker.internal"}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		for _, host := range candidates {
			conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, mqttPort()), 2*time.Second)
			if err == nil {
				// This connection only probes reachability; a close error
				// here has no bearing on the result we just obtained.
				_ = conn.Close()
				return host, nil
			}
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return "", fmt.Errorf("cannot reach the MQTT broker port %s on any of %v; set HA_GO_TEST_HOST to override", mqttPort(), candidates)
}

func waitForHTTP(ctx context.Context, baseURL string) error {
	var lastErr error
	for {
		resp, err := http.Get(baseURL)
		lastErr = err
		if err == nil {
			// The body is never read here, only the status code matters; a
			// close error would not change whether Home Assistant is up.
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			lastErr = fmt.Errorf("unexpected status code %d", resp.StatusCode)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("timed out waiting for Home Assistant at %s: %w (last error: %v)", baseURL, ctx.Err(), lastErr)
		case <-time.After(time.Second):
		}
	}
}

// createToken retrieves an access token for the harness user. On a fresh
// instance it creates the owner through the onboarding API; on an already
// onboarded instance (e.g. reused environment with HA_GO_TEST_KEEP=1) it logs
// in through the regular login flow.
func createToken(ctx context.Context, baseURL string) (string, error) {
	authCode, err := onboardUser(ctx, baseURL)
	if err != nil {
		var alreadyOnboarded *alreadyOnboardedError
		if !errors.As(err, &alreadyOnboarded) {
			return "", err
		}
		authCode, err = login(ctx, baseURL)
		if err != nil {
			return "", err
		}
	}
	return exchangeAuthCode(ctx, baseURL, authCode)
}

type alreadyOnboardedError struct{ status int }

func (e *alreadyOnboardedError) Error() string {
	return fmt.Sprintf("onboarding already completed (status %d)", e.status)
}

func onboardUser(ctx context.Context, baseURL string) (string, error) {
	payload := map[string]string{
		"client_id": baseURL,
		"language":  "en",
		"name":      "homeassistant-go",
		"username":  Username,
		"password":  Password,
	}
	result := map[string]any{}
	status, err := postJSON(ctx, baseURL+"api/onboarding/users", payload, &result)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		if status == http.StatusForbidden || status == http.StatusBadRequest {
			return "", &alreadyOnboardedError{status: status}
		}
		return "", fmt.Errorf("onboarding user failed with status %d: %v", status, result)
	}
	authCode, ok := result["auth_code"].(string)
	if !ok {
		return "", fmt.Errorf("onboarding response has no auth_code: %v", result)
	}
	return authCode, nil
}

func login(ctx context.Context, baseURL string) (string, error) {
	flow := map[string]any{}
	status, err := postJSON(ctx, baseURL+"auth/login_flow", map[string]any{
		"client_id":    baseURL,
		"redirect_uri": baseURL,
		"handler":      []any{"homeassistant", nil},
	}, &flow)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("starting login flow failed with status %d: %v", status, flow)
	}
	flowID, ok := flow["flow_id"].(string)
	if !ok {
		return "", fmt.Errorf("login flow response has no flow_id: %v", flow)
	}

	result := map[string]any{}
	status, err = postJSON(ctx, baseURL+"auth/login_flow/"+flowID, map[string]any{
		"client_id": baseURL,
		"username":  Username,
		"password":  Password,
	}, &result)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("login flow step failed with status %d: %v", status, result)
	}
	authCode, ok := result["result"].(string)
	if !ok {
		return "", fmt.Errorf("login flow did not return an auth code: %v", result)
	}
	return authCode, nil
}

func exchangeAuthCode(ctx context.Context, baseURL, authCode string) (out string, err error) {
	form := &bytes.Buffer{}
	writer := multipart.NewWriter(form)
	if err := writer.WriteField("client_id", baseURL); err != nil {
		return "", err
	}
	if err := writer.WriteField("code", authCode); err != nil {
		return "", err
	}
	if err := writer.WriteField("grant_type", "authorization_code"); err != nil {
		return "", err
	}
	if err := writer.Close(); err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"auth/token", form)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("token exchange failed with status %d: %s", resp.StatusCode, body)
	}
	token := map[string]any{}
	if err := json.Unmarshal(body, &token); err != nil {
		return "", err
	}
	accessToken, ok := token["access_token"].(string)
	if !ok {
		return "", fmt.Errorf("token response has no access_token: %s", body)
	}
	return accessToken, nil
}

func postJSON(ctx context.Context, url string, payload any, result any) (status int, err error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, err
	}
	if len(respBody) > 0 {
		// Some endpoints answer with plain text on errors; the status code is
		// the source of truth, so decoding failures are ignored on purpose.
		_ = json.Unmarshal(respBody, result)
	}
	return resp.StatusCode, nil
}

// waitForEntities polls the states API until all given entities exist.
func waitForEntities(ctx context.Context, h *Harness, entityIDs ...string) error {
	missing := []string{}
	var lastErr error
	for {
		states, err := getStateEntityIDs(ctx, h)
		lastErr = err
		if err == nil {
			present := map[string]bool{}
			for _, s := range states {
				present[s] = true
			}
			missing = missing[:0]
			for _, id := range entityIDs {
				if !present[id] {
					missing = append(missing, id)
				}
			}
			if len(missing) == 0 {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("timed out waiting for entities %v: %w (last error: %v)", missing, ctx.Err(), lastErr)
		case <-time.After(time.Second):
		}
	}
}

func getStateEntityIDs(ctx context.Context, h *Harness) (out []string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.BaseURL+"api/states", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+h.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET /api/states returned status %d", resp.StatusCode)
	}
	var states []struct {
		EntityID string `json:"entity_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&states); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(states))
	for _, s := range states {
		ids = append(ids, s.EntityID)
	}
	return ids, nil
}
