package ha

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTimeStringTime(t *testing.T) {
	parsed, err := TimeString("2026-07-19T01:02:03.456789+00:00").Time()
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 7, 19, 1, 2, 3, 456789000, time.UTC), parsed.UTC())

	_, err = TimeString("not a time").Time()
	assert.Error(t, err)
}

func TestDateJSONRoundTrip(t *testing.T) {
	d := &Date{}
	require.NoError(t, json.Unmarshal([]byte(`"2026-07-19"`), d))
	assert.Equal(t, time.Date(2026, 7, 19, 0, 0, 0, 0, time.UTC), d.Time)

	encoded, err := json.Marshal(d)
	require.NoError(t, err)
	assert.Equal(t, `"2026-07-19"`, string(encoded))
}

func TestDateTimeJSONRoundTrip(t *testing.T) {
	d := &DateTime{}
	require.NoError(t, json.Unmarshal([]byte(`"2026-07-19T10:11:12Z"`), d))
	assert.Equal(t, time.Date(2026, 7, 19, 10, 11, 12, 0, time.UTC), d.Time)

	encoded, err := json.Marshal(d)
	require.NoError(t, err)
	assert.Equal(t, `"2026-07-19T10:11:12Z"`, string(encoded))
}
