package mqtt_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ha "github.com/taumatix/homeassistant-go"
	"github.com/taumatix/homeassistant-go/domains/alarmcontrolpanel"
	"github.com/taumatix/homeassistant-go/domains/cover"
	"github.com/taumatix/homeassistant-go/domains/lawnmower"
	"github.com/taumatix/homeassistant-go/mqtt"
	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

// fired records which callbacks ran, in order.
type fired struct {
	mu    sync.Mutex
	names []string
}

func (f *fired) callback(name string) func(context.Context) error {
	return func(context.Context) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.names = append(f.names, name)
		return nil
	}
}

func (f *fired) snapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.names...)
}

// publishAndSettle publishes payload as Home Assistant would, waits a fixed
// 300ms for the broker to deliver it to every dispatcher, and returns what
// fired. The wait is a bound, not a proof: a callback that fires later than
// that is missed, which can only hide an over-firing bug, not invent one.
func publishAndSettle(t *testing.T, homeAssistant *mqtt.Client, topic, payload string, f *fired) []string {
	t.Helper()
	before := len(f.snapshot())
	require.NoError(t, homeAssistant.Publish(context.Background(), topic, []byte(payload), 1, false))
	time.Sleep(300 * time.Millisecond)
	return f.snapshot()[before:]
}

// TestAlarmControlPanelCommandFiresExactlyOneCallback is the security case: all
// seven actions share one command topic, so a DISARM used to fire arm-away,
// arm-home, ..., trigger as well.
func TestAlarmControlPanelCommandFiresExactlyOneCallback(t *testing.T) {
	for _, version := range mqtt.ProtocolVersions {
		t.Run(mqtt.ProtocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			client := mqtt.ConnectClient(t, broker, version, "device")
			homeAssistant := mqtt.ConnectClient(t, broker, version, "homeassistant")

			f := &fired{}
			panel, err := alarmcontrolpanel.NewDevice(context.Background(), client, "house")
			require.NoError(t, err)
			panel.OnAlarmArmAwayCommand(f.callback("arm_away"))
			panel.OnAlarmArmCustomBypassCommand(f.callback("arm_custom_bypass"))
			panel.OnAlarmArmHomeCommand(f.callback("arm_home"))
			panel.OnAlarmArmNightCommand(f.callback("arm_night"))
			panel.OnAlarmArmVacationCommand(f.callback("arm_vacation"))
			panel.OnAlarmDisarmCommand(f.callback("disarm"))
			panel.OnAlarmTriggerCommand(f.callback("trigger"))

			topic := panel.Config().CommandTopic
			for payload, want := range map[string]string{
				"ARM_AWAY":          "arm_away",
				"ARM_CUSTOM_BYPASS": "arm_custom_bypass",
				"ARM_HOME":          "arm_home",
				"ARM_NIGHT":         "arm_night",
				"ARM_VACATION":      "arm_vacation",
				"DISARM":            "disarm",
				"TRIGGER":           "trigger",
			} {
				got := publishAndSettle(t, homeAssistant, topic, payload, f)
				assert.Equal(t, []string{want}, got, "payload %q", payload)
			}

			got := publishAndSettle(t, homeAssistant, topic, "SELF_DESTRUCT", f)
			assert.Empty(t, got, "an unknown payload must fire nothing")
		})
	}
}

// TestAlarmControlPanelCommandHonoursConfiguredPayloads: a deployment that
// renames a payload in the discovery config is dispatched by the new value, and
// the old default no longer fires anything.
func TestAlarmControlPanelCommandHonoursConfiguredPayloads(t *testing.T) {
	broker := mqtttest.New(t)
	client := mqtt.ConnectClient(t, broker, mqtt.V5, "device")
	homeAssistant := mqtt.ConnectClient(t, broker, mqtt.V5, "homeassistant")

	f := &fired{}
	panel, err := alarmcontrolpanel.NewDevice(context.Background(), client, "house",
		alarmcontrolpanel.WithConfig(func(config *alarmcontrolpanel.Config) {
			config.PayloadDisarm = ha.P("OFF")
		}))
	require.NoError(t, err)
	panel.OnAlarmDisarmCommand(f.callback("disarm"))
	panel.OnAlarmTriggerCommand(f.callback("trigger"))

	topic := panel.Config().CommandTopic
	assert.Equal(t, []string{"disarm"}, publishAndSettle(t, homeAssistant, topic, "OFF", f))
	assert.Empty(t, publishAndSettle(t, homeAssistant, topic, "DISARM", f))
	assert.Equal(t, []string{"trigger"}, publishAndSettle(t, homeAssistant, topic, "TRIGGER", f))
}

// TestCoverCommandFiresExactlyOneCallback covers a second domain through the
// real wire: open, close and stop share a command topic too.
func TestCoverCommandFiresExactlyOneCallback(t *testing.T) {
	broker := mqtttest.New(t)
	client := mqtt.ConnectClient(t, broker, mqtt.V5, "device")
	homeAssistant := mqtt.ConnectClient(t, broker, mqtt.V5, "homeassistant")

	f := &fired{}
	shutter, err := cover.NewDevice(context.Background(), client, "shutter")
	require.NoError(t, err)
	shutter.OnOpenCoverCommand(f.callback("open"))
	shutter.OnCloseCoverCommand(f.callback("close"))
	shutter.OnStopCoverCommand(f.callback("stop"))

	topic := *shutter.Config().CommandTopic
	assert.Equal(t, []string{"open"}, publishAndSettle(t, homeAssistant, topic, "OPEN", f))
	assert.Equal(t, []string{"close"}, publishAndSettle(t, homeAssistant, topic, "CLOSE", f))
	assert.Equal(t, []string{"stop"}, publishAndSettle(t, homeAssistant, topic, "STOP", f))
}

// Each lawn_mower action has its own topic with one fixed payload, so a message
// fires its own callback and no other, and a wrong payload fires nothing.
func TestLawnMowerCommandsFireOwnCallbackOnly(t *testing.T) {
	broker := mqtttest.New(t)
	client := mqtt.ConnectClient(t, broker, mqtt.V5, "device")
	homeAssistant := mqtt.ConnectClient(t, broker, mqtt.V5, "homeassistant")

	f := &fired{}
	mower, err := lawnmower.NewDevice(context.Background(), client, "mower")
	require.NoError(t, err)
	mower.OnStartMowingCommand(f.callback("start"))
	mower.OnPauseCommand(f.callback("pause"))
	mower.OnDockCommand(f.callback("dock"))

	cfg := mower.Config()
	assert.Equal(t, []string{"start"}, publishAndSettle(t, homeAssistant, *cfg.StartMowingCommandTopic, "start_mowing", f))
	assert.Equal(t, []string{"pause"}, publishAndSettle(t, homeAssistant, *cfg.PauseCommandTopic, "pause", f))
	assert.Equal(t, []string{"dock"}, publishAndSettle(t, homeAssistant, *cfg.DockCommandTopic, "dock", f))
	assert.Empty(t, publishAndSettle(t, homeAssistant, *cfg.DockCommandTopic, "pause", f))
}
