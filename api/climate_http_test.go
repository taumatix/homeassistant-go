package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/domains/climate"
)

// fakeResponse builds a client whose transport records every request and
// answers each with the provided JSON body.
func fakeResponse(body string, requests *[]*http.Request) *Client {
	return NewClient(WithBaseURL("http://ha.test"), WithTransport(RoundTripperFunc(func(req *http.Request) (*http.Response, error) {
		*requests = append(*requests, req)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(bytes.NewReader([]byte(body))),
			Header:     http.Header{"Content-Type": []string{"application/json"}},
		}, nil
	})))
}

func TestGetClimateNormalizesEntityID(t *testing.T) {
	c := NewClient()
	assert.Equal(t, "climate.living_room", climate.Get(c, "living_room").ID())
	assert.Equal(t, "climate.living_room", climate.Get(c, "climate.living_room").ID())
}

func TestListClimates(t *testing.T) {
	requests := []*http.Request{}
	c := fakeResponse(`[
		{"entity_id": "climate.living_room", "state": "heat", "attributes": {}},
		{"entity_id": "light.kitchen", "state": "on", "attributes": {}},
		{"entity_id": "climate.bedroom", "state": "off", "attributes": {}}
	]`, &requests)

	climates, err := climate.List(context.Background(), c)
	require.NoError(t, err)
	require.Len(t, climates, 2)
	assert.Equal(t, "climate.living_room", climates[0].ID())
	assert.Equal(t, "climate.bedroom", climates[1].ID())
	require.Len(t, requests, 1)
	assert.Equal(t, "/api/states", requests[0].URL.Path)
}

func TestHTTPClimateState(t *testing.T) {
	requests := []*http.Request{}
	c := fakeResponse(`{
		"entity_id": "climate.living_room",
		"state": "heat",
		"attributes": {
			"hvac_modes": ["off", "heat"],
			"fan_mode": "low",
			"current_temperature": 19.5,
			"temperature": 21.0
		}
	}`, &requests)

	state, err := climate.Get(c, "living_room").State(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "/api/states/climate.living_room", requests[0].URL.Path)
	assert.Equal(t, "heat", state.State)
	assert.Equal(t, climate.HVACModeHeat, climate.HVACModeOf(state))
	assert.Equal(t, []climate.HVACMode{climate.HVACModeOff, climate.HVACModeHeat}, state.Attributes.HVACModes)
	require.NotNil(t, state.Attributes.FanMode)
	assert.Equal(t, "low", *state.Attributes.FanMode)
	require.NotNil(t, state.Attributes.CurrentTemperature)
	assert.Equal(t, 19.5, *state.Attributes.CurrentTemperature)
}

func TestHTTPClimateServiceCalls(t *testing.T) {
	ctx := context.Background()
	for _, test := range []struct {
		name    string
		call    func(c *climate.Entity) error
		service string
		data    map[string]any
	}{
		{
			name:    "SetHVACMode",
			call:    func(c *climate.Entity) error { return c.SetHVACMode(ctx, climate.HVACModeHeat) },
			service: "set_hvac_mode",
			data:    map[string]any{"hvac_mode": "heat"},
		},
		{
			name:    "SetFanMode",
			call:    func(c *climate.Entity) error { return c.SetFanMode(ctx, climate.FanModeLow) },
			service: "set_fan_mode",
			data:    map[string]any{"fan_mode": "low"},
		},
		{
			name:    "SetPresetMode",
			call:    func(c *climate.Entity) error { return c.SetPresetMode(ctx, "eco") },
			service: "set_preset_mode",
			data:    map[string]any{"preset_mode": "eco"},
		},
		{
			name:    "SetSwingMode",
			call:    func(c *climate.Entity) error { return c.SetSwingMode(ctx, climate.SwingModeOn) },
			service: "set_swing_mode",
			data:    map[string]any{"swing_mode": "on"},
		},
		{
			name:    "SetTemperature",
			call:    func(c *climate.Entity) error { return c.SetTemperature(ctx, 21.5) },
			service: "set_temperature",
			data:    map[string]any{"temperature": 21.5},
		},
		{
			name:    "SetTemperatureRange",
			call:    func(c *climate.Entity) error { return c.SetTemperatureRange(ctx, 18, 23) },
			service: "set_temperature",
			data:    map[string]any{"target_temp_low": 18.0, "target_temp_high": 23.0},
		},
		{
			name:    "SetHumidity",
			call:    func(c *climate.Entity) error { return c.SetHumidity(ctx, 45) },
			service: "set_humidity",
			data:    map[string]any{"humidity": 45.0},
		},
		{
			name:    "TurnOn",
			call:    func(c *climate.Entity) error { return c.TurnOn(ctx) },
			service: "turn_on",
			data:    map[string]any{},
		},
		{
			name:    "TurnOff",
			call:    func(c *climate.Entity) error { return c.TurnOff(ctx) },
			service: "turn_off",
			data:    map[string]any{},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			requests := []*http.Request{}
			c := fakeResponse(`[]`, &requests)

			require.NoError(t, test.call(climate.Get(c, "living_room")))

			require.Len(t, requests, 1)
			assert.Equal(t, http.MethodPost, requests[0].Method)
			assert.Equal(t, "/api/services/climate/"+test.service, requests[0].URL.Path)
			body, err := io.ReadAll(requests[0].Body)
			require.NoError(t, err)
			payload := map[string]any{}
			require.NoError(t, json.Unmarshal(body, &payload))
			expected := map[string]any{"entity_id": "climate.living_room"}
			for key, value := range test.data {
				expected[key] = value
			}
			assert.Equal(t, expected, payload)
		})
	}
}

// The set points have wire names of their own: temperature,
// target_temp_low/high/step and humidity.
func TestClimateStateDecodesWireNames(t *testing.T) {
	requests := []*http.Request{}
	c := fakeResponse(`{
		"entity_id": "climate.living_room",
		"state": "heat_cool",
		"attributes": {
			"temperature": 21.5, "target_temp_low": 18.0, "target_temp_high": 23.0,
			"target_temp_step": 0.5, "humidity": 45.0
		}
	}`, &requests)

	state, err := climate.Get(c, "living_room").State(context.Background())

	require.NoError(t, err)
	require.NotNil(t, state.Attributes.TargetTemperature)
	assert.Equal(t, 21.5, *state.Attributes.TargetTemperature)
	assert.Equal(t, 18.0, *state.Attributes.TargetTemperatureLow)
	assert.Equal(t, 23.0, *state.Attributes.TargetTemperatureHigh)
	assert.Equal(t, 0.5, *state.Attributes.TargetTemperatureStep)
	assert.Equal(t, 45.0, *state.Attributes.TargetHumidity)
}
