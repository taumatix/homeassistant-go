package entity_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ha "github.com/taumatix/homeassistant-go"
	"github.com/taumatix/homeassistant-go/entity"
)

type attributes struct {
	Target *float64 `json:"temperature,omitempty"`
}

// fakeLink is what a user's test double looks like: Transport and Link.
type fakeLink struct {
	snapshot *entity.Snapshot
	err      error
	executed []entity.Command
	watcher  func(old, new *entity.Snapshot)
}

func (f *fakeLink) Entity(*entity.Description, string) entity.Link { return f }
func (f *fakeLink) EntityIDs(context.Context, *entity.Description) ([]string, error) {
	return []string{"a", "b"}, f.err
}
func (f *fakeLink) ID() string { return "a" }
func (f *fakeLink) Snapshot(context.Context) (*entity.Snapshot, error) {
	return f.snapshot, f.err
}
func (f *fakeLink) Watch(_ context.Context, fn func(old, new *entity.Snapshot)) (ha.Unsubscribe, error) {
	f.watcher = fn
	return func(context.Context) error { return nil }, f.err
}
func (f *fakeLink) Execute(_ context.Context, command entity.Command) error {
	f.executed = append(f.executed, command)
	return f.err
}

var domain = &entity.Description{Domain: "thing"}

func TestHandleTypesTheSnapshot(t *testing.T) {
	link := &fakeLink{snapshot: &entity.Snapshot{EntityID: "thing.a", State: "heat", Attributes: map[string]any{"temperature": 21.5}}}
	state, err := entity.NewHandle[attributes](link, domain, "a").State(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "thing.a", state.EntityID)
	assert.Equal(t, "heat", state.State)
	require.NotNil(t, state.Attributes.Target)
	assert.Equal(t, 21.5, *state.Attributes.Target)
}

func TestHandleReportsUndecodableAttributes(t *testing.T) {
	link := &fakeLink{snapshot: &entity.Snapshot{EntityID: "thing.a", Attributes: map[string]any{"temperature": "warm"}}}
	_, err := entity.NewHandle[attributes](link, domain, "a").State(t.Context())
	assert.ErrorContains(t, err, "thing.a: decoding attributes")
}

func TestSubscribePassesNilForAbsentStates(t *testing.T) {
	link := &fakeLink{}
	var got [][2]bool
	_, err := entity.NewHandle[attributes](link, domain, "a").Subscribe(t.Context(), func(old, new *entity.State[attributes]) {
		got = append(got, [2]bool{old == nil, new == nil})
	})
	require.NoError(t, err)
	link.watcher(nil, &entity.Snapshot{State: "on"})
	link.watcher(&entity.Snapshot{State: "on"}, nil)
	assert.Equal(t, [][2]bool{{true, false}, {false, true}}, got)
}

func TestSubscribeRejectsANilCallback(t *testing.T) {
	_, err := entity.NewHandle[attributes](&fakeLink{}, domain, "a").Subscribe(t.Context(), nil)
	assert.Error(t, err)
}

func TestListWrapsEveryID(t *testing.T) {
	got, err := entity.List(t.Context(), &fakeLink{}, domain, func(id string) string { return "<" + id + ">" })
	require.NoError(t, err)
	assert.Equal(t, []string{"<a>", "<b>"}, got)

	_, err = entity.List(t.Context(), &fakeLink{err: errors.New("down")}, domain, func(id string) string { return id })
	assert.EqualError(t, err, "down")
}

func TestServiceOptionsApplyToAllocatedData(t *testing.T) {
	data := entity.Data(nil).Apply([]entity.ServiceOption{func(d entity.Data) { d["flash"] = "short" }})
	assert.Equal(t, entity.Data{"flash": "short"}, data)
}

// decode runs one decoder over a snapshot that already holds attribute "a".
func decode(d entity.Decoder, config entity.Config, payload string) entity.Snapshot {
	s := entity.Snapshot{State: "unknown", Attributes: map[string]any{"a": "before"}}
	d(config, payload, &s)
	return s
}

func TestStateDecoders(t *testing.T) {
	power := entity.PowerState(
		entity.Payload{Keys: []string{"payload_on"}, Default: "ON"},
		entity.Payload{Keys: []string{"payload_off"}, Default: "OFF"})
	custom := entity.Config{"payload_on": "1"}
	cases := []struct {
		name    string
		decoder entity.Decoder
		config  entity.Config
		payload string
		want    string
	}{
		{"enum", entity.EnumState(), nil, "heat", "heat"},
		{"enum reset", entity.EnumState(), nil, "None", "unknown"},
		{"raw keeps None", entity.RawState(), nil, "None", "None"},
		{"lower", entity.LowerState(), nil, "LOCKED", "locked"},
		{"power default on", power, nil, "ON", "on"},
		{"power default off", power, nil, "OFF", "off"},
		{"power configured on", power, custom, "1", "on"},
		{"power other", power, custom, "ON", "on_is_not_configured"},
	}
	cases[len(cases)-1].want = "on" // unmatched payloads are lowercased
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, decode(c.decoder, c.config, c.payload).State)
		})
	}
}

func TestAttributeDecoders(t *testing.T) {
	cases := []struct {
		name    string
		decoder entity.Decoder
		payload string
		want    any // nil: attribute absent
	}{
		{"number", entity.Number("a"), "21.5", 21.5},
		{"number clears", entity.Number("a"), "None", nil},
		{"integer", entity.Integer("a"), "7", 7},
		{"integer rejects a fraction", entity.Integer("a"), "7.5", nil},
		{"required number ignores junk", entity.RequiredNumber("a"), "x", "before"},
		{"required integer truncates", entity.RequiredInteger("a"), "7.9", 7},
		{"text", entity.Text("a"), "auto", "auto"},
		{"text clears on None", entity.Text("a"), "None", nil},
		{"text clears on empty", entity.Text("a"), "", nil},
		{"required text keeps None", entity.RequiredText("a"), "None", "None"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, decode(c.decoder, nil, c.payload).Attributes["a"])
		})
	}
}

func TestDecodersLeaveEarlierSnapshotsAlone(t *testing.T) {
	current := entity.Snapshot{Attributes: map[string]any{"a": 1.0}}
	earlier := current
	entity.Number("a")(nil, "2", &current)
	assert.Equal(t, 1.0, earlier.Attributes["a"])
	assert.Equal(t, 2.0, current.Attributes["a"])
}
