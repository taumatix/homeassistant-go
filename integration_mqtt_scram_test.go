//go:build integration

package ha_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/mqtt"

	hatest "github.com/taumatix/homeassistant-go/internal/test"
)

// SCRAM over MQTT 5.0 enhanced authentication against EMQX, an independent
// broker implementation: it sends the challenge, checks the client's proof,
// and returns its own proof in the CONNACK, which the client verifies. A
// message then makes the round trip through the authenticated session.
func TestSCRAMAgainstEMQX(t *testing.T) {
	emqx := hatest.StartEMQX(t)
	cases := []struct {
		algorithm string
		broker    string
		auth      func(user, password string) mqtt.EnhancedAuthenticator
	}{
		{"sha256", emqx.SHA256URL, mqtt.SCRAMSHA256},
		{"sha512", emqx.SHA512URL, mqtt.SCRAMSHA512},
	}
	for _, c := range cases {
		t.Run(c.algorithm, func(t *testing.T) {
			user := "ha-go-" + uuid.NewString()[:8]
			emqx.AddSCRAMUser(t, c.algorithm, user, "s3cret")

			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			client, err := connectTo(t, ctx, c.broker, mqtt.V5, nil, mqtt.WithEnhancedAuth(c.auth(user, "s3cret")))
			require.NoError(t, err)

			topic := "homeassistant-go/scram/" + user
			received := make(chan string, 1)
			_, err = client.Subscribe(ctx, topic, func(m mqtt.Message) error {
				received <- string(m.Payload)
				return nil
			})
			require.NoError(t, err)
			require.NoError(t, client.Publish(ctx, topic, []byte("authenticated"), 1, false))
			select {
			case got := <-received:
				assert.Equal(t, "authenticated", got)
			case <-ctx.Done():
				t.Fatal("the message did not come back through the SCRAM session")
			}
		})
	}
}

// distrustful runs SCRAM but refuses the broker's final message, standing in
// for a broker that accepts the client without knowing its password.
type distrustful struct{ mqtt.EnhancedAuthenticator }

type distrustfulExchange struct{ mqtt.EnhancedAuthExchange }

func (d distrustful) Start(ctx context.Context) (mqtt.EnhancedAuthExchange, []byte, error) {
	exchange, first, err := d.EnhancedAuthenticator.Start(ctx)
	return distrustfulExchange{exchange}, first, err
}

func (distrustfulExchange) Finish([]byte) error { return errors.New("not the broker we know") }

// A broker that accepted the client but did not prove itself is refused:
// Connect fails with the reason, and the session is gone.
func TestEMQXThatDoesNotProveItselfIsRefused(t *testing.T) {
	emqx := hatest.StartEMQX(t)
	user := "ha-go-" + uuid.NewString()[:8]
	emqx.AddSCRAMUser(t, "sha256", user, "s3cret")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := connectTo(t, ctx, emqx.SHA256URL, mqtt.V5, nil, mqtt.WithEnhancedAuth(distrustful{mqtt.SCRAMSHA256(user, "s3cret")}))
	require.ErrorContains(t, err, "not the broker we know")

	publishCtx, cancelPublish := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelPublish()
	assert.Error(t, client.Publish(publishCtx, "homeassistant-go/scram/unproven", []byte("x"), 1, false), "no session is left to publish on")
}

func TestSCRAMRefusalsFromEMQX(t *testing.T) {
	emqx := hatest.StartEMQX(t)
	user := "ha-go-" + uuid.NewString()[:8]
	emqx.AddSCRAMUser(t, "sha256", user, "s3cret")

	cases := map[string]mqtt.EnhancedAuthenticator{
		"wrong password": mqtt.SCRAMSHA256(user, "wrong"),
		"unknown user":   mqtt.SCRAMSHA256("nobody-"+user, "s3cret"),
		// The listener checks SCRAM-SHA-256 only.
		"other method": mqtt.SCRAMSHA512(user, "s3cret"),
	}
	for name, auth := range cases {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_, err := connectTo(t, ctx, emqx.SHA256URL, mqtt.V5, nil, mqtt.WithEnhancedAuth(auth))
			require.Error(t, err)
			assert.ErrorContains(t, err, "last attempt:", "Connect should carry the broker's reason")
			t.Log(err)
		})
	}
}
