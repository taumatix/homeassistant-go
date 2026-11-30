package mqtt_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ha "github.com/taumatix/homeassistant-go"
	"github.com/taumatix/homeassistant-go/domains/camera"
	"github.com/taumatix/homeassistant-go/domains/event"
	"github.com/taumatix/homeassistant-go/domains/image"
	"github.com/taumatix/homeassistant-go/domains/notify"
)

// Home Assistant rejects these four configs without a topic the controller
// ignores or no capability binds (found by integration_discovery_test.go),
// so the defaults must fill it.
func TestRequiredTopicsDefault(t *testing.T) {
	_, client := served(t)

	cameraDevice, err := camera.NewDevice(t.Context(), client, "c")
	require.NoError(t, err)
	assert.Equal(t, "homeassistant-go/camera/c/image", cameraDevice.Config().Topic)

	notifyDevice, err := notify.NewDevice(t.Context(), client, "n")
	require.NoError(t, err)
	assert.Equal(t, "homeassistant-go/notify/n/set", notifyDevice.Config().CommandTopic)

	eventDevice, err := event.NewDevice(t.Context(), client, "e")
	require.NoError(t, err)
	assert.Equal(t, "homeassistant-go/event/e/state", eventDevice.Config().StateTopic)

	imageDevice, err := image.NewDevice(t.Context(), client, "i")
	require.NoError(t, err)
	require.NotNil(t, imageDevice.Config().UrlTopic)
	assert.Equal(t, "homeassistant-go/image/i/url", *imageDevice.Config().UrlTopic)
	assert.Nil(t, imageDevice.Config().ImageTopic)
}

func TestImageTopicSuppressesURLTopicDefault(t *testing.T) {
	_, client := served(t)

	device, err := image.NewDevice(t.Context(), client, "i", image.WithConfig(func(c *image.Config) {
		c.ImageTopic = ha.P("custom/bytes")
	}))

	require.NoError(t, err)
	assert.Nil(t, device.Config().UrlTopic, "image_topic and url_topic must not both be set")
}
