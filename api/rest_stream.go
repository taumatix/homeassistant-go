package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// CoreState is the answer to GET /api/core/state, a fast health check.
type CoreState struct {
	// State is "RUNNING" once Home Assistant core has started.
	State         string        `json:"state"`
	RecorderState RecorderState `json:"recorder_state"`
}

// RecorderState reports whether the recorder is migrating its database.
type RecorderState struct {
	MigrationInProgress bool `json:"migration_in_progress"`
	MigrationIsLive     bool `json:"migration_is_live"`
}

// EventStream reads the server-sent events of GET /api/stream. It is not safe
// for concurrent use; Close it when done.
type EventStream struct {
	body   io.ReadCloser
	reader *bufio.Reader
}

// StreamEvents opens GET /api/stream, an admin-only stream of Home Assistant
// events. A non-empty restrict limits it to those event types (for example
// "state_changed"). The request is bound to ctx: cancelling it ends the stream,
// and the caller must Close the returned EventStream. Prefer the WebSocket
// subscriptions for new code, as the Home Assistant documentation advises.
func (c *Client) StreamEvents(ctx context.Context, restrict ...string) (*EventStream, error) {
	target := c.baseURL + "/api/stream"
	if len(restrict) > 0 {
		target += "?" + url.Values{"restrict": {strings.Join(restrict, ",")}}.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		defer func() { _ = resp.Body.Close() }()
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return nil, &StatusError{Code: resp.StatusCode, Body: string(bytes.TrimSpace(detail))}
	}
	return &EventStream{body: resp.Body, reader: bufio.NewReader(resp.Body)}, nil
}

// Next blocks until the next event and returns it. Keep-alive pings are
// skipped. It returns io.EOF when the server ends the stream, and the context
// error once the StreamEvents ctx is cancelled.
func (s *EventStream) Next() (*WSEvent, error) {
	for {
		line, err := s.reader.ReadString('\n')
		line = strings.TrimSpace(line)
		if payload, ok := strings.CutPrefix(line, "data:"); ok {
			payload = strings.TrimSpace(payload)
			if payload != "" && payload != "ping" {
				event := &WSEvent{}
				if uerr := json.Unmarshal([]byte(payload), event); uerr != nil {
					return nil, fmt.Errorf("homeassistant: bad stream event %q: %w", payload, uerr)
				}
				return event, nil
			}
		}
		if err != nil {
			return nil, err
		}
	}
}

// Close ends the stream and releases the connection.
func (s *EventStream) Close() error {
	return s.body.Close()
}
