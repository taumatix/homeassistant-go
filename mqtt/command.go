package mqtt

import (
	"context"
	"fmt"
	"strconv"
	"sync"
)

// Callback holds the function a served device calls for one command. The zero
// value is ready and ignores commands until Set. It is safe for concurrent use.
type Callback[T any] struct {
	m  sync.Mutex
	fn func(ctx context.Context, value T) error
}

// Set installs fn, replacing any earlier one.
func (c *Callback[T]) Set(fn func(ctx context.Context, value T) error) {
	c.m.Lock()
	defer c.m.Unlock()
	c.fn = fn
}

func (c *Callback[T]) get() func(ctx context.Context, value T) error {
	c.m.Lock()
	defer c.m.Unlock()
	return c.fn
}

// Handle returns the command handler that parses a payload and calls the
// installed function. Without one the payload is not even parsed.
func (c *Callback[T]) Handle(parse func(payload string) (T, error)) func(context.Context, string) error {
	return func(ctx context.Context, payload string) error {
		fn := c.get()
		if fn == nil {
			return nil
		}
		value, err := parse(payload)
		if err != nil {
			return err
		}
		return fn(ctx, value)
	}
}

// ParseText accepts any payload.
func ParseText(payload string) (string, error) { return payload, nil }

// ParseNumber parses a numeric command payload.
func ParseNumber(payload string) (float64, error) {
	value, err := strconv.ParseFloat(payload, 64)
	if err != nil {
		return 0, fmt.Errorf("unexpected numeric payload %q", payload)
	}
	return value, nil
}

// ParseEnum adapts an enum's FromString function, which maps unrecognised
// payloads to its unknown value.
func ParseEnum[T any](fromString func(string) T) func(string) (T, error) {
	return func(payload string) (T, error) { return fromString(payload), nil }
}

// ParsePower parses the payloads of an on/off command topic.
func ParsePower(on, off string) func(string) (bool, error) {
	return func(payload string) (bool, error) {
		switch payload {
		case on:
			return true, nil
		case off:
			return false, nil
		}
		return false, fmt.Errorf("unexpected power payload %q", payload)
	}
}

// Trigger holds the function a served device calls for a command without a
// value (a button press, "lock"). The zero value is ready. It is safe for
// concurrent use.
type Trigger struct {
	m  sync.Mutex
	fn func(ctx context.Context) error
}

// Set installs fn, replacing any earlier one.
func (t *Trigger) Set(fn func(ctx context.Context) error) {
	t.m.Lock()
	defer t.m.Unlock()
	t.fn = fn
}

// When returns the command handler that calls the installed function for the
// payload want and ignores every other one: the actions of an entity may share
// a command topic.
func (t *Trigger) When(want string) func(context.Context, string) error {
	return func(ctx context.Context, payload string) error {
		t.m.Lock()
		fn := t.fn
		t.m.Unlock()
		if fn == nil || payload != want {
			return nil
		}
		return fn(ctx)
	}
}

// OnOff picks the payload for a boolean state.
func OnOff(on bool, payloadOn, payloadOff string) string {
	if on {
		return payloadOn
	}
	return payloadOff
}

// SetDefault sets *field to value when it holds the zero value, which is how
// an unset option of a discovery config reads.
func SetDefault[T comparable](field *T, value T) {
	var zero T
	if *field == zero {
		*field = value
	}
}

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
