package test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"testing"
	"time"
)

// EMQX is the pair of EMQX brokers of the integration environment, there for
// MQTT 5.0 enhanced authentication: EMQX implements the broker side of SCRAM,
// which Mosquitto does not without a plugin. One checks SCRAM-SHA-256 and the
// other SCRAM-SHA-512, because a chain holds a single SCRAM authenticator and
// EMQX 5.8 has no REST API for the users of a listener's own chain
// (testdata/docker-compose.yaml, testdata/container.sh).
type EMQX struct {
	// SHA256URL and SHA512URL are the two brokers, e.g. "tcp://localhost:11885".
	SHA256URL, SHA512URL string
	apis                 map[string]string // by algorithm
}

// StartEMQX returns the EMQX brokers on the host of the Mosquitto broker,
// waiting for their APIs. Ports follow HA_GO_TEST_EMQX_PORT (11885),
// HA_GO_TEST_EMQX_API_PORT (18093), HA_GO_TEST_EMQX_SHA512_PORT (11886) and
// HA_GO_TEST_EMQX_SHA512_API_PORT (18094).
func StartEMQX(t testing.TB) *EMQX {
	t.Helper()
	u, err := url.Parse(Start(t).BrokerURL)
	if err != nil {
		t.Fatalf("broker URL: %v", err)
	}
	host := u.Hostname()
	address := func(env, port string) string { return net.JoinHostPort(host, envOr(env, port)) }
	e := &EMQX{
		SHA256URL: "tcp://" + address("HA_GO_TEST_EMQX_PORT", "11885"),
		SHA512URL: "tcp://" + address("HA_GO_TEST_EMQX_SHA512_PORT", "11886"),
		apis: map[string]string{
			"sha256": "http://" + address("HA_GO_TEST_EMQX_API_PORT", "18093"),
			"sha512": "http://" + address("HA_GO_TEST_EMQX_SHA512_API_PORT", "18094"),
		},
	}
	for _, api := range e.apis {
		waitForStatus(t, api)
	}
	return e
}

func waitForStatus(t testing.TB, api string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	for {
		resp, err := http.Get(api + "/api/v5/status")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("EMQX's API at %s did not come up: %v", api, err)
		case <-time.After(2 * time.Second):
		}
	}
}

// AddSCRAMUser creates a user on the broker checking algorithm ("sha256" or
// "sha512"); one that exists already is kept.
func (e *EMQX) AddSCRAMUser(t testing.TB, algorithm, username, password string) {
	t.Helper()
	api := e.apis[algorithm]
	if api == "" {
		t.Fatalf("no EMQX broker checks SCRAM with %q", algorithm)
	}
	token := emqxLogin(t, api)
	body, _ := json.Marshal(map[string]any{"user_id": username, "password": password})
	req, _ := http.NewRequest(http.MethodPost, api+"/api/v5/authentication/scram%3Abuilt_in_database/users", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("EMQX add user: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	answer, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusConflict {
		t.Fatalf("EMQX add user: %s: %s", resp.Status, answer)
	}
}

// emqxLogin uses the dashboard's initial account, which a fresh EMQX 5.8 has.
func emqxLogin(t testing.TB, api string) string {
	t.Helper()
	resp, err := http.Post(api+"/api/v5/login", "application/json",
		bytes.NewReader([]byte(`{"username":"admin","password":"public"}`)))
	if err != nil {
		t.Fatalf("EMQX login: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var answer struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil || answer.Token == "" {
		t.Fatalf("EMQX login: %s, %v", resp.Status, err)
	}
	return answer.Token
}
