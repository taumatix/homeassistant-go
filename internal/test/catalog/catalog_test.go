//go:build integration

// Package catalog_test takes the generator's service catalog from the real
// pinned Home Assistant. Run it through `make services-catalog`.
package catalog_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/domains/image"
	"github.com/taumatix/homeassistant-go/domains/lawnmower"
	hatest "github.com/taumatix/homeassistant-go/internal/test"
	"github.com/taumatix/homeassistant-go/mqtt"
)

// outputVariable names the file to write; without it nothing is dumped.
const outputVariable = "HA_GO_DUMP_SERVICES"

func TestMain(m *testing.M) {
	code := m.Run()
	hatest.Stop()
	os.Exit(code)
}

type domainServices struct {
	Domain   string                     `json:"domain"`
	Services map[string]json.RawMessage `json:"services"`
}

func services(t *testing.T, h *hatest.Harness) []domainServices {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, h.BaseURL+"api/services", nil)
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer "+h.Token)
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	defer func() { assert.NoError(t, response.Body.Close()) }()
	require.Equal(t, http.StatusOK, response.StatusCode)
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	var all []domainServices
	require.NoError(t, json.Unmarshal(body, &all))
	return all
}

func TestDumpServiceCatalog(t *testing.T) {
	output := os.Getenv(outputVariable)
	if output == "" {
		t.Skipf("set %s to dump the service catalog", outputVariable)
	}
	h := hatest.Start(t)
	ctx := context.Background()

	// Some integrations register their services only once an entity exists.
	client := mqtt.NewClient(mqtt.WithBroker(h.BrokerURL))
	require.NoError(t, client.Connect(ctx, nil))
	t.Cleanup(func() { assert.NoError(t, client.Close(context.Background())) })
	mower, err := lawnmower.NewDevice(ctx, client, "catalog_mower")
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, mower.Delete(context.Background())) })
	picture, err := image.NewDevice(ctx, client, "catalog_image")
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, picture.Delete(context.Background())) })

	var all []domainServices
	require.Eventually(t, func() bool {
		all = services(t, h)
		present := map[string]bool{}
		for _, d := range all {
			present[d.Domain] = true
		}
		return present[lawnmower.Domain] && present[image.Domain]
	}, time.Minute, time.Second)
	// Integrations load one after the other: let the last ones finish.
	time.Sleep(15 * time.Second)
	all = services(t, h)
	slices.SortFunc(all, func(a, b domainServices) int { return strings.Compare(a.Domain, b.Domain) })

	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	require.NoError(t, encoder.Encode(all))
	require.NoError(t, os.WriteFile(output, out.Bytes(), 0o644))
}
