# 0001 — MQTT connection failures cannot be reported to the embedding program

**Status:** mostly fixed: `WithLogger`, `WithOnError`, `Client.Err()` and `*SubscribeError` exist; the failed resubscribe is still not retried (ROADMAP 12)
**Found:** 2026-08-19, at commit `183074c`
**Affects:** `mqtt/client.go`
**Severity:** one variant silently loses messages indefinitely

## Summary

`mqtt.Client` has no way to report connection-layer problems to the program
embedding it. Every failure below the API surface is written to **stdout** with
`fmt.Printf` and then discarded.

That is a nuisance on its own. It becomes a real defect in one place: if
re-subscribing fails after a reconnect, the client goes **permanently deaf** —
it stays connected, reports no error, and never delivers another message on
those topics.

## The serious variant

`handlePahoConnectionUp` (`mqtt/client.go:480`) re-subscribes when a connection
comes back up:

```go
func (m *streamingManager) handlePahoConnectionUp(cm *autopaho.ConnectionManager, connAck *paho.Connack) {
	subscribe := &paho.Subscribe{}
	for topic := range m.subscriptions {
		subscribe.Subscriptions = append(subscribe.Subscriptions, paho.SubscribeOptions{Topic: topic, QoS: 1})
	}
	if subscribe.Subscriptions != nil {
		if _, err := cm.Subscribe(m.ctx, subscribe); err != nil {
			fmt.Printf("failed to subscribe to topics: %s\n", err)
		}
	}
}
```

The callback returns nothing, so the error has nowhere to go. After it fires:

- the connection is up and `Client.Done()` is not closed, so the client looks healthy;
- `m.subscriptions` still lists the topics, so the client believes it is subscribed;
- no callback ever fires again for those topics;
- nothing retries, because a subsequent `handlePahoConnectionUp` only runs on the
  *next* reconnect.

A caller relying on this for state — which is the point of the discovery
registry — silently stops receiving updates and has no way to detect it. Any
freshness logic built on top will conclude the *device* went quiet, not the
client.

An ACL that permits `CONNECT` but denies `SUBSCRIBE` on some topic reproduces
this on the first connection.

## The general problem

Seven call sites print and discard:

| Line | Function | Consequence |
|---|---|---|
| 403, 405 | `handlePahoServerDisconnect` | Broker's stated reason is unavailable to the caller |
| 413 | `handlePahoConnectError` | Connection attempts fail invisibly |
| 421 | `onPahoClientError` | Protocol/transport errors invisible |
| 458 | `updateSubscriptions` unsubscribe | Returned as an error too, so this one is only noise |
| 470 | `updateSubscriptions` subscribe | Returned as an error too, so this one is only noise |
| 487 | `handlePahoConnectionUp` | **Silent permanent deafness — see above** |

Because it is stdout and not stderr, it also interleaves with a CLI's own
output. A program that prints structured data to stdout has it corrupted by
library diagnostics it cannot turn off, and any embedder using `log/slog` finds
these lines bypass its handler, its level and its formatting entirely.

## Reproducing

1. Configure a broker ACL that allows `CONNECT` but denies `SUBSCRIBE` on the
   topic of interest.
2. `NewClient`, `Subscribe(ctx, topic, cb)`, `Connect(ctx, nil)`.
3. `Connect` returns nil, `Done()` stays open, and `failed to subscribe to
   topics: ...` appears on stdout.
4. No callback ever fires. Nothing in the API reflects this.

## Suggested fix

Two parts, the first being the one that matters.

**Make the failure reachable.** At minimum, `handlePahoConnectionUp` must not
swallow it. Options, roughly in order of preference:

- an `OnError func(error)` option, called for every connection-layer failure;
- or an `Errors() <-chan error` channel on the client;
- or, narrowest: treat a failed re-subscribe as fatal — tear the connection
  down so autopaho retries and `Done()` eventually reflects reality. Better a
  loud reconnect loop than a quiet deaf client.

**Make the diagnostics injectable.** A `WithLogger(*slog.Logger)` option,
defaulting to `slog.Default()`, replacing all seven `fmt.Printf` calls. That
alone fixes the stdout pollution and the bypassed log level. It does *not* fix
the deafness — a logged error is still not an error the caller can act on —
which is why the two parts are separate.

Whatever is chosen, `fmt.Printf` to stdout from library code should go.

## Workaround for callers

None that is reliable. A caller can watch `Done()`, but that does not close in
the deafness case. Watching for an absence of expected messages is the only
detection available, and it cannot distinguish a deaf client from a quiet
device.

## Related, same file, lower severity

- **`Connect` blocks until the broker accepts.** It calls
  `autopaho.AwaitConnection(ctx)`, so an unreachable broker blocks rather than
  failing fast, and returns `context.Canceled` on shutdown. Defensible for a
  daemon, but undocumented, and it forces every caller to connect under a
  cancellable context and to treat a signal-driven cancellation as success.
- **`Subscribe` before `Connect` always succeeds**, because it only registers the
  callback. Callers who subscribe first — necessary if retained messages must not
  be missed — get no error from either call when the broker later refuses.
- **`AuthenticationData.ExpiresAt` converts to `uint32`** via
  `uint32(time.Until(ExpiresAt).Seconds())`. A zero or past instant converts a
  negative float to an unsigned integer, which is implementation-defined in Go.
  Worth clamping at zero, or documenting that the field is mandatory.
