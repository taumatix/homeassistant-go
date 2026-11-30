package ha

import (
	"context"
	"errors"
)

// Unsubscribe cancels an entity state subscription.
type Unsubscribe func(ctx context.Context) error

// ErrNotSupportedOverMQTT is returned by the Entity methods whose command has
// no MQTT representation (an action Home Assistant implements on its side).
var ErrNotSupportedOverMQTT = errors.New("not supported over MQTT")
