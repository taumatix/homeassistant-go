package mqtt

import (
	"fmt"
	"strings"
)

// SubscribeError reports a subscription the broker did not grant: a SUBACK
// carrying a failure reason code (0x80 and above; 0x87 "not authorized" is the
// usual cause, and a NATS gateway out of subscription slots answers 0x80), or
// a SUBSCRIBE that could not be completed at all.
//
// Subscribe returns it when the broker refuses a new filter, and it is what
// WithOnError and Client.Err deliver when the re-subscribe that follows a
// reconnect fails. Use errors.As to reach it.
type SubscribeError struct {
	// Topics are the filters that were refused, or every filter in the
	// request when the SUBSCRIBE failed without a SUBACK (Codes is then nil).
	Topics []string
	// Codes holds the SUBACK reason code for each entry of Topics, in order.
	Codes []ReasonCode
	// Err is the underlying error, if any.
	Err error
}

func (e *SubscribeError) Error() string {
	var b strings.Builder
	b.WriteString("mqtt: subscription not granted for ")
	for i, topic := range e.Topics {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "%q", topic)
		if i < len(e.Codes) {
			fmt.Fprintf(&b, " (%s %s)", e.Codes[i], e.Codes[i].Name())
		}
	}
	if e.Err != nil {
		fmt.Fprintf(&b, ": %v", e.Err)
	}
	return b.String()
}

func (e *SubscribeError) Unwrap() error { return e.Err }

// subackError builds the SubscribeError for a SUBACK. topics and codes are
// aligned as the protocol guarantees; a nil error means every code succeeded.
func subackError(topics []string, codes []byte, cause error) error {
	failed := &SubscribeError{Err: cause}
	for i, code := range codes {
		if code >= 0x80 && i < len(topics) {
			failed.Topics = append(failed.Topics, topics[i])
			failed.Codes = append(failed.Codes, ReasonCode(code))
		}
	}
	if len(failed.Topics) == 0 {
		if cause == nil {
			return nil
		}
		// No usable SUBACK (timeout, lost connection): blame every filter.
		failed.Topics = topics
	}
	return failed
}

// refusedForGood reports whether retrying a filter the broker answered with
// code is pointless. v5 reason codes that say the filter (or this client)
// will never be accepted: 0x87 not authorized, 0x8E session taken over, 0x8F
// topic filter invalid, 0x9E shared subscriptions, 0xA1 subscription
// identifiers and 0xA2 wildcard subscriptions not supported. 0x80 is not on
// the list: v3.1.1 uses it for every refusal, a NATS gateway out of slots
// answers it and may free one, so it is only slowed (see refusedAmbiguously).
func refusedForGood(code ReasonCode) bool {
	switch code {
	case 0x87, 0x8E, 0x8F, 0x9E, 0xA1, 0xA2:
		return true
	}
	return false
}

// refusedAmbiguously reports whether code is the unspecified failure 0x80,
// which may be permanent or transient: the retry keeps going at the capped
// backoff rather than hammering the broker.
func refusedAmbiguously(code ReasonCode) bool { return code == 0x80 }

// splitRefusals separates the filters of a SubscribeError into those worth
// retrying and those refused for good. A SubscribeError without codes (a
// timeout, a lost connection) has nothing to split: every filter is retryable.
func splitRefusals(failed *SubscribeError) (retry []string, refused *SubscribeError, ambiguous bool) {
	refused = &SubscribeError{Err: failed.Err}
	for i, topic := range failed.Topics {
		if i >= len(failed.Codes) {
			retry = append(retry, topic)
			continue
		}
		code := failed.Codes[i]
		if refusedForGood(code) {
			refused.Topics = append(refused.Topics, topic)
			refused.Codes = append(refused.Codes, code)
			continue
		}
		retry = append(retry, topic)
		ambiguous = ambiguous || refusedAmbiguously(code)
	}
	return retry, refused, ambiguous
}
