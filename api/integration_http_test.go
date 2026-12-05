//go:build integration

package api

import (
	"context"
	ha "github.com/taumatix/homeassistant-go"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	hatest "github.com/taumatix/homeassistant-go/internal/test"
)

func TestHTTP(t *testing.T) {
	h := hatest.Start(t)
	options := []ClientOption{WithAuthToken(h.Token), WithBaseURL(h.BaseURL)}
	client := NewClient(options...)

	t.Run("APIStatus", func(t *testing.T) {
		testApiCallAnswerIsComplete(t, func(c *Client) (any, error) {
			return c.GetAPIStatus(context.Background())
		}, options...)
	})

	t.Run("Config", func(t *testing.T) {
		testApiCallAnswerIsComplete(t, func(c *Client) (any, error) {
			return c.GetConfig(context.Background())
		}, options...)
	})

	t.Run("Components", func(t *testing.T) {
		testApiCallAnswerIsComplete(t, func(c *Client) (any, error) {
			return c.GetComponents(context.Background())
		}, options...)
	})

	t.Run("Events", func(t *testing.T) {
		testApiCallAnswerIsComplete(t, func(c *Client) (any, error) {
			return c.GetEvents(context.Background())
		}, options...)
	})

	t.Run("Services", func(t *testing.T) {
		testApiCallAnswerIsComplete(t, func(c *Client) (any, error) {
			return c.GetServices(context.Background())
		}, options...)
	})

	t.Run("States", func(t *testing.T) {
		testApiCallAnswerIsComplete(t, func(c *Client) (any, error) {
			return c.GetStates(context.Background())
		}, options...)
	})

	t.Run("State", func(t *testing.T) {
		testApiCallAnswerIsComplete(t, func(c *Client) (any, error) {
			return c.GetState(context.Background(), "switch.test_switch")
		}, options...)

		state, err := client.GetState(context.Background(), "switch.test_switch")
		require.NoError(t, err)
		assert.Equal(t, "switch.test_switch", state.EntityID)
		_, err = state.LastChanged.Time()
		assert.NoError(t, err, "last_changed should be parseable")
	})

	t.Run("SetDeleteState", func(t *testing.T) {
		testApiCallAnswerIsComplete(t, func(c *Client) (any, error) {
			return c.SetState(context.Background(), "sensor.ha_virtual", SetStateRequest{
				State:      "42",
				Attributes: map[string]any{"unit_of_measurement": "homeassistant-go"},
			})
		}, options...)

		state, err := client.GetState(context.Background(), "sensor.ha_virtual")
		require.NoError(t, err)
		assert.Equal(t, "42", state.State)
		assert.Equal(t, "homeassistant-go", state.Attributes["unit_of_measurement"])

		require.NoError(t, client.DeleteState(context.Background(), "sensor.ha_virtual"))
		_, err = client.GetState(context.Background(), "sensor.ha_virtual")
		assert.Error(t, err)
	})

	t.Run("CallService", func(t *testing.T) {
		testApiCallAnswerIsComplete(t, func(c *Client) (any, error) {
			return c.CallService(context.Background(), "input_boolean", "turn_on", map[string]any{
				"entity_id": "input_boolean.switch_state",
			})
		}, options...)

		require.Eventually(t, func() bool {
			state, err := client.GetState(context.Background(), "switch.test_switch")
			return err == nil && state.State == "on"
		}, 10*time.Second, 200*time.Millisecond, "template switch should follow the input boolean")

		_, err := client.CallService(context.Background(), "input_boolean", "turn_off", map[string]any{
			"entity_id": "input_boolean.switch_state",
		})
		require.NoError(t, err)
	})

	t.Run("CallServiceForResponse", func(t *testing.T) {
		start := time.Now().Format(time.RFC3339)
		end := time.Now().Add(14 * 24 * time.Hour).Format(time.RFC3339)
		response, err := client.CallServiceForResponse(context.Background(), "calendar", "get_events", map[string]any{
			"entity_id":       "calendar.calendar_1",
			"start_date_time": start,
			"end_date_time":   end,
		})
		require.NoError(t, err)
		require.Contains(t, response.ServiceResponse, "calendar.calendar_1")
	})

	t.Run("SendEvent", func(t *testing.T) {
		status, err := client.SendEvent(context.Background(), "ha_test_event", map[string]any{"origin": "homeassistant-go"})
		require.NoError(t, err)
		assert.Equal(t, "Event ha_test_event fired.", status.Message)
	})

	t.Run("Template", func(t *testing.T) {
		state, err := client.GetState(context.Background(), "switch.test_switch")
		require.NoError(t, err)

		rendered, err := client.RenderTemplate(context.Background(), "{{ states('switch.test_switch') }}")
		require.NoError(t, err)
		assert.Equal(t, state.State, rendered)
	})

	t.Run("CheckConfig", func(t *testing.T) {
		response, err := client.CheckConfig(context.Background())
		require.NoError(t, err)
		assert.Equal(t, CheckConfigResultValid, response.Result)
	})

	t.Run("ErrorLog", func(t *testing.T) {
		_, err := client.GetErrorLog(context.Background())
		require.NoError(t, err)
	})

	t.Run("CameraImage", func(t *testing.T) {
		image, err := client.GetCameraImage(context.Background(), "camera.demo_camera")
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(image.ContentType, "image/"), "content type %q", image.ContentType)
		assert.NotEmpty(t, image.Data)
	})

	t.Run("Calendars", func(t *testing.T) {
		testApiCallAnswerIsComplete(t, func(c *Client) (any, error) {
			return c.GetCalendars(context.Background())
		}, options...)

		calendars, err := client.GetCalendars(context.Background())
		require.NoError(t, err)
		ids := []string{}
		for _, calendar := range calendars {
			ids = append(ids, calendar.EntityID)
		}
		assert.Contains(t, ids, "calendar.calendar_1")
	})

	t.Run("CalendarEvents", func(t *testing.T) {
		start := &ha.DateTime{Time: time.Now()}
		end := &ha.DateTime{Time: time.Now().Add(14 * 24 * time.Hour)}
		testApiCallAnswerIsComplete(t, func(c *Client) (any, error) {
			return c.GetCalendarEvents(context.Background(), "calendar.calendar_1", start, end)
		}, options...)
	})

	t.Run("Intent", func(t *testing.T) {
		require.NoError(t, client.HandleIntent(context.Background(), map[string]any{
			"name": "HassTurnOn",
			"data": map[string]any{"name": "Test Light"},
		}))

		require.Eventually(t, func() bool {
			state, err := client.GetState(context.Background(), "light.test_light")
			return err == nil && state.State == "on"
		}, 10*time.Second, 200*time.Millisecond, "intent should turn the template light on")

		_, err := client.CallService(context.Background(), "light", "turn_off", map[string]any{
			"entity_id": "light.test_light",
		})
		require.NoError(t, err)
	})

	t.Run("History", func(t *testing.T) {
		testApiCallAnswerIsComplete(t, func(c *Client) (any, error) {
			return c.GetAPIHistory(context.Background(), time.Now().Add(-24*time.Hour), WithFilterEntityIDs("switch.test_switch"))
		}, options...)
	})

	t.Run("Logbook", func(t *testing.T) {
		testApiCallAnswerIsComplete(t, func(c *Client) (any, error) {
			return c.GetLogbookEntries(context.Background(), time.Now().Add(-24*time.Hour), WithEntityID("switch.test_switch"))
		}, options...)
	})

	// Home Assistant reads the filter from "entity" (logbook/rest_api.py);
	// under any other name it returns every entity's entries.
	t.Run("LogbookFilter", func(t *testing.T) {
		client := NewClient(options...)
		entries, err := client.GetLogbookEntries(context.Background(), time.Now().Add(-24*time.Hour), WithEntityID("switch.test_switch"))
		require.NoError(t, err)
		require.NotEmpty(t, entries, "the switch was toggled above")
		for _, entry := range entries {
			require.Equal(t, "switch.test_switch", entry.EntityID, "an entry of another entity came back")
		}
	})
}
