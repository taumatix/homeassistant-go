package ha

import (
	"encoding/json"
	"time"
)

type Time interface {
	implementsTime()
	String() string
	Start() time.Time
	End() time.Time
}

// Date is a simple date without time.
//
// As the Time of a period, Start is the first instant of the day and End the
// last second of it.
type Date struct {
	time.Time
}

func (d *Date) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return err
	}
	d.Time = t
	return nil
}

func (d *Date) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.Format("2006-01-02"))
}

func (d *Date) String() string {
	return d.Format("2006-01-02")
}

func (d *Date) implementsTime() {}

func (d *Date) Start() time.Time {
	return d.Truncate(24 * time.Hour)
}

func (d *Date) End() time.Time {
	return d.Time.Truncate(24 * time.Hour).Add(24*time.Hour - 1*time.Second)
}

// DateTime is a date and time.
//
// The same time is used for both start and end
type DateTime struct {
	time.Time
}

func (d *DateTime) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return err
	}
	d.Time = t
	return nil
}

func (d *DateTime) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.Format(time.RFC3339))
}

func (d *DateTime) String() string {
	return d.Format(time.RFC3339)
}

func (d *DateTime) implementsTime() {}

func (d *DateTime) Start() time.Time {
	return d.Time
}

func (d *DateTime) End() time.Time {
	return d.Truncate(time.Second)
}

// TimeString is a timestamp kept verbatim as returned by the API so that
// values round-trip byte for byte. Use Time to parse it.
type TimeString string

// Time parses the value as an RFC3339 timestamp.
func (t TimeString) Time() (time.Time, error) {
	return time.Parse(time.RFC3339, string(t))
}
