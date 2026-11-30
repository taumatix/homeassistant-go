package mqtt

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

func TestFailedResubscribeIsRetriedUntilItWorks(t *testing.T) {
	// A refused resubscribe left the client connected and deaf until the next
	// reconnect. It must now retry on its own and clear Err once the broker
	// grants the filter -- here, after the ACL that refused it is lifted.
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			broker := mqtttest.New(t)
			errs := make(chan error, 8)
			c := connectClient(t, broker, version, "ha-resub-retry-"+protocolName(version),
				func(c *Client) {
					c.resubscribeBackoff = 50 * time.Millisecond
					c.resubscribeMaxBackoff = 50 * time.Millisecond
				},
				WithOnError(func(err error) { errs <- err }))
			received := make(chan Message, 4)
			_, err := c.Subscribe(context.Background(), "retry/topic", func(m Message) error {
				received <- m
				return nil
			})
			require.NoError(t, err)

			broker.DenySubscribeWith("retry/topic", 0x97) // quota exceeded: transient on v5, 0x80 on v3.1.1
			broker.KillConnection(t, "ha-resub-retry-"+protocolName(version))

			select {
			case err := <-errs:
				var failed *SubscribeError
				require.ErrorAs(t, err, &failed)
			case <-time.After(30 * time.Second):
				t.Fatal("the failed resubscribe was never reported")
			}
			require.Error(t, c.Err(), "deaf until the retry succeeds")

			broker.AllowSubscribe("retry/topic")

			require.Eventually(t, func() bool { return c.Err() == nil }, 30*time.Second, 20*time.Millisecond,
				"the retry never repaired the subscription")
			publisher := connectClient(t, broker, V5, "ha-resub-retry-publisher-"+protocolName(version))
			require.NoError(t, publisher.Publish(context.Background(), "retry/topic", []byte("hello"), 1, false))
			assert.Equal(t, "hello", string(awaitMessage(t, received, "a message after the retry").Payload))
		})
	}
}

// subscribeAll registers a callback per filter and returns the channel they
// all deliver into.
func subscribeAll(t *testing.T, c *Client, filters ...string) chan Message {
	t.Helper()
	received := make(chan Message, 16)
	for _, filter := range filters {
		_, err := c.Subscribe(context.Background(), filter, func(m Message) error {
			received <- m
			return nil
		})
		require.NoError(t, err)
	}
	return received
}

func TestRefusedFilterStopsRetryingAndOthersStaySubscribed(t *testing.T) {
	// A filter refused for good (0x87 here, 0x8F below) must not be retried
	// forever; the filters of the same SUBSCRIBE that were granted stay in
	// place and Err keeps the *SubscribeError naming only the refused one.
	// The broker's subscribe counter shows the retry stopping.
	cases := []struct {
		name string
		deny func(b *mqtttest.Broker, filter string)
		code ReasonCode
	}{
		{"not-authorized", func(b *mqtttest.Broker, f string) { b.DenySubscribe(f) }, 0x87},
		{"filter-invalid", func(b *mqtttest.Broker, f string) { b.DenySubscribeWith(f, 0x8F) }, 0x8F},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			broker := mqtttest.New(t)
			id := "ha-refused-" + tc.name
			errs := make(chan error, 32)
			c := connectClient(t, broker, V5, id,
				func(c *Client) { c.resubscribeBackoff = 20 * time.Millisecond },
				WithOnError(func(err error) { errs <- err }))
			received := subscribeAll(t, c, "refused/a", "refused/ok1", "refused/ok2")

			tc.deny(broker, "refused/a")
			broker.KillConnection(t, id)

			require.Eventually(t, func() bool { return c.Err() != nil }, 30*time.Second, 10*time.Millisecond)
			// Err ends as exactly the refused filter, with the code per filter.
			require.Eventually(t, func() bool {
				var failed *SubscribeError
				return errors.As(c.Err(), &failed) && len(failed.Topics) == 1
			}, 30*time.Second, 10*time.Millisecond, "Err should settle on the one refused filter")
			var failed *SubscribeError
			require.ErrorAs(t, c.Err(), &failed)
			assert.Equal(t, []string{"refused/a"}, failed.Topics)
			assert.Equal(t, []ReasonCode{tc.code}, failed.Codes)

			// The loop gave up: no further errors arrive and Err stays set.
			time.Sleep(300 * time.Millisecond)
			for len(errs) > 0 {
				drained := <-errs
				assert.Error(t, drained)
			}
			time.Sleep(300 * time.Millisecond)
			assert.Empty(t, errs, "a refused filter must not be retried or re-reported")
			require.Error(t, c.Err())

			publisher := connectClient(t, broker, V5, id+"-pub")
			require.NoError(t, publisher.Publish(context.Background(), "refused/ok1", []byte("one"), 1, false))
			require.NoError(t, publisher.Publish(context.Background(), "refused/ok2", []byte("two"), 1, false))
			got := map[string]bool{}
			for range 2 {
				got[string(awaitMessage(t, received, "a granted filter").Payload)] = true
			}
			assert.Equal(t, map[string]bool{"one": true, "two": true}, got)
		})
	}
}

func TestRetryableFailureThenSuccessClearsErr(t *testing.T) {
	// 0x97 (quota exceeded) is transient on v5, and 0x80 is what every
	// refusal looks like on v3.1.1: both are retried (0x80 at the capped
	// backoff, shortened here) and Err clears once the broker grants.
	cases := []struct {
		name    string
		version ProtocolVersion
		code    byte
	}{
		{"v5-quota-exceeded", V5, 0x97},
		{"v5-unspecified", V5, 0x80},
		{"v311-unspecified", V311, 0x80},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			broker := mqtttest.New(t)
			id := "ha-retryable-" + tc.name
			c := connectClient(t, broker, tc.version, id, func(c *Client) {
				c.resubscribeBackoff = 20 * time.Millisecond
				c.resubscribeMaxBackoff = 50 * time.Millisecond
			})
			received := subscribeAll(t, c, "transient/a", "transient/b")

			broker.DenySubscribeWith("transient/a", tc.code)
			broker.KillConnection(t, id)
			require.Eventually(t, func() bool { return c.Err() != nil }, 30*time.Second, 10*time.Millisecond)

			// Only the failing filter is named, so only it is retried.
			var failed *SubscribeError
			require.ErrorAs(t, c.Err(), &failed)
			assert.Equal(t, []string{"transient/a"}, failed.Topics)

			time.Sleep(200 * time.Millisecond)
			require.Error(t, c.Err(), "still refused, so still retrying and still reporting")
			broker.AllowSubscribe("transient/a")
			require.Eventually(t, func() bool { return c.Err() == nil }, 30*time.Second, 10*time.Millisecond)

			publisher := connectClient(t, broker, V5, id+"-pub")
			require.NoError(t, publisher.Publish(context.Background(), "transient/a", []byte("a"), 1, false))
			assert.Equal(t, "a", string(awaitMessage(t, received, "the retried filter").Payload))
		})
	}
}
