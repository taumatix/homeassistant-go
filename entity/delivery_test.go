package entity_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/entity"
)

// reportingLink is a fakeLink which is also an entity.DeliveryReporter.
type reportingLink struct {
	fakeLink
	reported []error
}

func (r *reportingLink) Entity(*entity.Description, string) entity.Link { return r }
func (r *reportingLink) ReportDeliveryError(err error)                  { r.reported = append(r.reported, err) }

func TestAChangeWhichDoesNotDecodeIsReported(t *testing.T) {
	link := &reportingLink{}
	delivered := 0
	_, err := entity.NewHandle[attributes](link, domain, "a").Subscribe(t.Context(), func(_, _ *entity.State[attributes]) {
		delivered++
	})
	require.NoError(t, err)

	link.watcher(nil, &entity.Snapshot{EntityID: "a", Attributes: map[string]any{"temperature": "warm"}})

	assert.Zero(t, delivered)
	require.Len(t, link.reported, 1)
	assert.ErrorContains(t, link.reported[0], "state change not delivered: a: decoding attributes")
}

func TestSeedsAreCoercedAsCoresValidatorsDo(t *testing.T) {
	cases := []struct {
		kind   entity.SeedType
		option any
		want   any // nil: skipped
	}{
		{entity.SeedText, true, "True"},
		{entity.SeedText, 2.5, "2.5"},
		{entity.SeedText, []any{"a"}, nil},
		{entity.SeedNumber, " 7.5 ", 7.5},
		{entity.SeedNumber, true, 1.0},
		{entity.SeedNumber, "NaN", nil},
		{entity.SeedInteger, "7", 7},
		{entity.SeedInteger, "7.5", nil},
		{entity.SeedInteger, 7.9, 7},
		{entity.SeedBool, "Off", false},
		{entity.SeedBool, 2.0, true},
		{entity.SeedBool, "maybe", nil},
		{entity.SeedTextList, "eco", []string{"eco"}},
		{entity.SeedTextList, []any{1.0, "b"}, []string{"1", "b"}},
		{entity.SeedTextList, []any{map[string]any{}}, nil},
		{entity.SeedIntegerList, []any{0.0, "100"}, []int{0, 100}},
		{entity.SeedIntegerList, 50.0, []int{50}},
		{entity.SeedIntegerList, []any{"x"}, nil},
		{entity.SeedVerbatim, []any{"a"}, []any{"a"}},
		{entity.SeedText, nil, nil},
	}
	for _, c := range cases {
		got, ok := entity.Seed{ConfigKey: "o", Type: c.kind}.Value(entity.Config{"o": c.option})

		assert.Equal(t, c.want != nil, ok, "%v as %d", c.option, c.kind)
		if ok {
			assert.Equal(t, c.want, got, "%v as %d", c.option, c.kind)
		}
	}
}
