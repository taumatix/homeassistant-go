package mqtt

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

// logSink is a goroutine-safe buffer behind a text slog handler, which is what
// a test reads to learn what an embedder's handler would have received.
type logSink struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *logSink) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *logSink) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func newTestLogger() (*slog.Logger, *logSink) {
	sink := &logSink{}
	return slog.New(slog.NewTextHandler(sink, &slog.HandlerOptions{Level: slog.LevelDebug})), sink
}

// captureStdout returns what the program wrote to os.Stdout until stop runs,
// minus the in-process broker's own slog lines (which start "time="; mochi
// logs to stdout and cannot be silenced without exposing a race in its
// shutdown). The library must never write there: a CLI's own structured
// output shares it.
func captureStdout(t *testing.T) (stop func() string) {
	t.Helper()
	r, w, err := os.Pipe()
	require.NoError(t, err)
	original := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() {
		out, _ := io.ReadAll(r)
		done <- string(out)
	}()
	return func() string {
		os.Stdout = original
		require.NoError(t, w.Close())
		var lines []string
		for _, line := range strings.Split(<-done, "\n") {
			if line != "" && !strings.HasPrefix(line, "time=") {
				lines = append(lines, line)
			}
		}
		return strings.Join(lines, "\n")
	}
}

func TestRefusedSubscribeIsReturnedAndLogged(t *testing.T) {
	// A broker whose ACL permits CONNECT but not SUBSCRIBE answers with a
	// failure SUBACK. v5's library turns that into an error, v3.1.1's hands
	// back the code in a result map nobody read; either way the caller was
	// told the subscription worked.
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			stdout := captureStdout(t)
			broker := mqtttest.New(t)
			broker.DenySubscribe("forbidden/topic")
			logger, logs := newTestLogger()
			c := connectClient(t, broker, version, "ha-refused-"+protocolName(version), WithLogger(logger))

			_, err := c.Subscribe(context.Background(), "forbidden/topic", func(Message) error { return nil })

			var refused *SubscribeError
			require.ErrorAs(t, err, &refused, "a refused subscription must reach the caller")
			assert.Equal(t, []string{"forbidden/topic"}, refused.Topics)
			require.Len(t, refused.Codes, 1)
			assert.GreaterOrEqual(t, int(refused.Codes[0]), 0x80)
			assert.Contains(t, logs.String(), "forbidden/topic")
			assert.Contains(t, logs.String(), "level=ERROR")
			assert.Empty(t, c.snapshotSubscriptions(),
				"a callback for a topic the broker refused must not stay registered")
			assert.NoError(t, c.Err(), "the caller got the error; the client is not deaf")

			assert.Empty(t, stdout(), "library diagnostics must never go to stdout")
		})
	}
}

func TestFailedResubscribeAfterReconnectIsObservable(t *testing.T) {
	// docs/bugs/0001: after a reconnect the client resubscribes, the broker
	// refuses, and the client stays connected and silent for ever. The failure
	// must be logged, delivered to OnError, and visible through Err until a
	// later resubscribe succeeds.
	for _, version := range protocolVersions {
		t.Run(protocolName(version), func(t *testing.T) {
			stdout := captureStdout(t)
			broker := mqtttest.New(t)
			logger, logs := newTestLogger()
			errs := make(chan error, 8)
			ups := make(chan struct{}, 8)
			clientID := "ha-resub-" + protocolName(version)
			c := connectClient(t, broker, version, clientID,
				WithLogger(logger),
				WithOnError(func(err error) { errs <- err }),
				WithOnConnectionUp(func() { ups <- struct{}{} }),
			)

			_, err := c.Subscribe(context.Background(), "state/topic", func(Message) error { return nil })
			require.NoError(t, err)
			require.NoError(t, c.Err())
			awaitConnectionUp(t, ups, "the first connection")
			drainConnectionUps(ups)

			broker.DenySubscribe("state/topic")
			broker.KillConnection(t, clientID)

			select {
			case err := <-errs:
				var refused *SubscribeError
				require.ErrorAs(t, err, &refused)
				assert.Equal(t, []string{"state/topic"}, refused.Topics)
			case <-time.After(30 * time.Second):
				t.Fatal("OnError never heard about the refused resubscribe")
			}
			var refused *SubscribeError
			require.ErrorAs(t, c.Err(), &refused, "Err must expose the deaf state")
			assert.Contains(t, logs.String(), "state/topic")
			assert.Contains(t, logs.String(), "level=ERROR")

			// Recovery: the ACL is fixed, the next reconnect resubscribes
			// successfully, and the client reports healthy again.
			awaitConnectionUp(t, ups, "the reconnect")
			drainConnectionUps(ups)
			broker.AllowSubscribe("state/topic")
			broker.KillConnection(t, clientID)
			awaitConnectionUp(t, ups, "the second reconnect")
			require.Eventually(t, func() bool { return c.Err() == nil },
				10*time.Second, 10*time.Millisecond, "Err must clear once a resubscribe succeeds")

			assert.Empty(t, stdout(), "library diagnostics must never go to stdout")
		})
	}
}

func TestSubscribeErrorNamesItsTopics(t *testing.T) {
	err := &SubscribeError{Topics: []string{"a", "b"}, Codes: []ReasonCode{0x87, 0x80}}
	assert.True(t, strings.Contains(err.Error(), "a") && strings.Contains(err.Error(), "b"))
	cause := errors.New("boom")
	assert.ErrorIs(t, &SubscribeError{Topics: []string{"a"}, Err: cause}, cause)
}
