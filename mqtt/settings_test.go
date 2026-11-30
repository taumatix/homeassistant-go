package mqtt

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

func TestConnectReportsAnInvalidBrokerURL(t *testing.T) {
	// WithBroker used to swallow the parse error and leave a nil URL that
	// panicked inside Connect.
	c := NewClient(WithBroker("tcp://bad host:1883"))

	err := c.Connect(context.Background(), nil)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid broker URL")
}

func TestConnectWithoutABrokerIsAnError(t *testing.T) {
	require.Error(t, NewClient().Connect(context.Background(), nil))
}

func TestSetLoggerTakesEffectOnALiveConnection(t *testing.T) {
	// The connection is built with the default (discarding) logger; the
	// logger set afterwards must receive the refusal it logs.
	broker := mqtttest.New(t)
	broker.DenySubscribe("forbidden/topic")
	c := connectClient(t, broker, V5, "ha-live-logger")
	logger, logs := newTestLogger()

	c.SetLogger(logger)
	_, err := c.Subscribe(context.Background(), "forbidden/topic", func(Message) error { return nil })

	require.Error(t, err)
	assert.Contains(t, logs.String(), "forbidden/topic")
}

func TestSetOnErrorTakesEffectOnALiveClient(t *testing.T) {
	c := NewClient()
	got := make(chan error, 1)

	c.SetOnError(func(err error) { got <- err })
	c.setHealth(assert.AnError)

	select {
	case err := <-got:
		assert.Equal(t, assert.AnError, err)
	case <-time.After(5 * time.Second):
		t.Fatal("the callback set after NewClient never fired")
	}
}

func TestSettingsDefaultsAndSetters(t *testing.T) {
	c := NewClient()
	s := c.Settings()
	assert.Equal(t, DefaultTopicRoot, s.TopicRoot)
	assert.Equal(t, DefaultSubscribeTimeout, s.SubscribeTimeout)
	assert.Equal(t, byte(1), s.StateQoS)
	assert.True(t, s.StateRetain)
	assert.NotNil(t, s.Logger)
	assert.Equal(t, DefaultDiscoveryPrefix, c.DiscoveryPrefix())

	c.SetDiscoveryPrefix("ha/")
	c.SetStateQoS(0)
	c.SetStateQoS(7) // ignored
	c.SetStateRetain(false)
	c.SetSubscribeTimeout(time.Second)
	c.SetTopicRoot("/myapp/")

	s = c.Settings()
	assert.Equal(t, "ha", c.DiscoveryPrefix())
	assert.Equal(t, byte(0), s.StateQoS)
	assert.False(t, s.StateRetain)
	assert.Equal(t, time.Second, s.SubscribeTimeout)
	assert.Equal(t, "myapp", s.TopicRoot)

	c.SetSubscribeTimeout(0)
	c.SetTopicRoot("")
	assert.Equal(t, DefaultSubscribeTimeout, c.Settings().SubscribeTimeout)
	assert.Equal(t, DefaultTopicRoot, c.Settings().TopicRoot)
}

func TestSettersAreSafeConcurrently(t *testing.T) {
	c := NewClient()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				c.SetDiscoveryPrefix("a")
				c.SetStateQoS(1)
				_ = c.Settings()
				_ = c.DiscoveryPrefix()
			}
		}()
	}
	wg.Wait()
}
