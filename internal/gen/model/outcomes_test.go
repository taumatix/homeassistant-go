package model

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/taumatix/homeassistant-go/internal/gen/spec"
)

// oneService is a source with one service and no MQTT platform.
func oneService() source {
	return source{kind: "pump", services: map[string]spec.Service{"prime": {}}, used: usage{}}
}

func accounted(derived interactions, omitted omissions) error {
	_, err := account(oneService(), omitted, reservations{}, nil, derived)
	return err
}

func TestAServiceNoStepReturnsFails(t *testing.T) {
	err := accounted(interactions{}, omissions{})

	assert.ErrorContains(t, err, "pump.prime has no method or reason")
}

func TestAServiceWithTwoOutcomesFails(t *testing.T) {
	err := accounted(
		interactions{actions: []action{{name: "Prime", service: "prime"}}},
		omissions{reasons: map[string]string{"prime": "not offered"}},
	)

	assert.ErrorContains(t, err, "prime is both left out (not offered) and an action (Prime)")
}

func TestAServiceLeftOutWithoutAReasonFails(t *testing.T) {
	err := accounted(interactions{}, omissions{reasons: map[string]string{"prime": ""}})

	assert.ErrorContains(t, err, "without saying why")
}

func TestOnlyACommandTopicMayBeSharedByMethods(t *testing.T) {
	l := newLedger("pump")

	l.topic("command_topic", asCommand, "TurnOn")
	l.topic("command_topic", asCommand, "TurnOff")
	assert.Empty(t, l.failures)

	l.topic("state_topic", asState, "State")
	l.topic("state_topic", asState, "Speed")
	assert.Len(t, l.failures, 1)
}
