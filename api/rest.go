package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	ha "github.com/taumatix/homeassistant-go"
)

type APIStatus struct {
	Message string `json:"message"`
}

type UnitSystem struct {
	Length                   string `json:"length,omitempty"`
	Mass                     string `json:"mass,omitempty"`
	Speed                    string `json:"speed,omitempty"`
	Volume                   string `json:"volume,omitempty"`
	Pressure                 string `json:"pressure,omitempty"`
	WindSpeed                string `json:"wind_speed,omitempty"`
	AccumulatedPrecipitation string `json:"accumulated_precipitation,omitempty"`
	Area                     string `json:"area,omitempty"`
	Temperature              string `json:"temperature,omitempty"`
}

type Config struct {
	Components            []string   `json:"components"`
	ConfigDir             string     `json:"config_dir"`
	ConfigSource          string     `json:"config_source"`
	Currency              string     `json:"currency"`
	Debug                 bool       `json:"debug"`
	ExternalURL           *string    `json:"external_url"`
	InternalURL           *string    `json:"internal_url"`
	Country               *string    `json:"country"`
	SafeMode              bool       `json:"safe_mode"`
	State                 string     `json:"state"`
	RecoveryMode          bool       `json:"recovery_mode"`
	Language              string     `json:"language"`
	Elevation             int        `json:"elevation"`
	Latitude              float64    `json:"latitude"`
	Longitude             float64    `json:"longitude"`
	Radius                float64    `json:"radius"`
	LocationName          string     `json:"location_name"`
	Timezone              string     `json:"time_zone"`
	UnitSystem            UnitSystem `json:"unit_system"`
	Version               string     `json:"version"`
	AllowlistExternalURLs []string   `json:"allowlist_external_urls"`
	WhitelistExternalDirs []string   `json:"whitelist_external_dirs"`
	AllowlistExternalDirs []string   `json:"allowlist_external_dirs"`
	// Logging reports on Home Assistant's log file; nil before 2026.
	Logging *LoggingStatus `json:"logging,omitempty"`
}

// LoggingStatus is the state of Home Assistant's own logging.
type LoggingStatus struct {
	// LogFileDisabledReason says why no log file is written, nil when one is.
	LogFileDisabledReason *string `json:"log_file_disabled_reason"`
}

type Event struct {
	ListenerCount int    `json:"listener_count"`
	EventData     string `json:"event"`
}

// StringList unmarshals from either a single JSON string or a list of strings
// and marshals back to the original form.
type StringList struct {
	Values []string
	single bool
}

func (l *StringList) UnmarshalJSON(b []byte) error {
	var single string
	if err := json.Unmarshal(b, &single); err == nil {
		l.Values = []string{single}
		l.single = true
		return nil
	}
	l.single = false
	return json.Unmarshal(b, &l.Values)
}

func (l StringList) MarshalJSON() ([]byte, error) {
	if l.single && len(l.Values) == 1 {
		return json.Marshal(l.Values[0])
	}
	return json.Marshal(l.Values)
}

type ServiceFieldSelectorValue struct {
	MultiLine         *bool       `json:"multiline,omitempty"`
	Reorder           *bool       `json:"reorder,omitempty"`
	CustomValue       *bool       `json:"custom_value,omitempty"`
	Multiple          *bool       `json:"multiple,omitempty"`
	Options           []string    `json:"options,omitempty"`
	Sort              *bool       `json:"sort,omitempty"`
	TranslationKey    *string     `json:"translation_key,omitempty"`
	Domain            *StringList `json:"domain,omitempty"`
	Mode              *string     `json:"mode,omitempty"`
	Min               *float64    `json:"min,omitempty"`
	Max               *float64    `json:"max,omitempty"`
	Step              *any        `json:"step,omitempty"`
	Unit              *string     `json:"unit,omitempty"`
	UnitOfMeasurement *string     `json:"unit_of_measurement,omitempty"`
	IncludeDefault    *bool       `json:"include_default,omitempty"`
	Integration       *string     `json:"integration,omitempty"`
	HideStates        []string    `json:"hide_states,omitempty"`
	Label             *string     `json:"label,omitempty"`
	Value             *any        `json:"value,omitempty"`
	// Accept lists the media types a media selector takes.
	Accept *[]string `json:"accept,omitempty"`
	// Filter narrows the entities an entity selector offers.
	Filter *[]map[string]any `json:"filter,omitempty"`
	// Fields, LabelField and DescriptionField describe the objects an object
	// selector builds.
	Fields           *map[string]any `json:"fields,omitempty"`
	LabelField       *string         `json:"label_field,omitempty"`
	DescriptionField *string         `json:"description_field,omitempty"`
	// Attribute names the state attribute a state selector offers the values of.
	Attribute *string `json:"attribute,omitempty"`
	// EnableDay, EnableSecond and AllowNegative configure a duration selector.
	EnableDay     *bool `json:"enable_day,omitempty"`
	EnableSecond  *bool `json:"enable_second,omitempty"`
	AllowNegative *bool `json:"allow_negative,omitempty"`
	// ImageUpload lets a media selector upload an image.
	ImageUpload *bool `json:"image_upload,omitempty"`
}

type ServiceFieldFilter struct {
	SupportedFeatures []any `json:"supported_features,omitempty"`
}

type ServiceAdvancedFields struct {
	Collapsed *bool                    `json:"collapsed,omitempty"`
	Fields    *map[string]ServiceField `json:"fields,omitempty"`
}

type ServiceField struct {
	Name        *string                                `json:"name,omitempty"`
	Description *string                                `json:"description,omitempty"`
	Required    *bool                                  `json:"required,omitempty"`
	Example     *any                                   `json:"example,omitempty"`
	Selector    *map[string]*ServiceFieldSelectorValue `json:"selector,omitempty"`
	Advanced    *bool                                  `json:"advanced,omitempty"`
	Default     *any                                   `json:"default,omitempty"`
	Filter      *map[string]any                        `json:"filter,omitempty"`

	Collapsed *bool                    `json:"collapsed,omitempty"`
	Fields    *map[string]ServiceField `json:"fields,omitempty"`
}

type ServiceEntity struct {
	Integration       *string     `json:"integration,omitempty"`
	Domain            *StringList `json:"domain,omitempty"`
	SupportedFeatures *[]int      `json:"supported_features,omitempty"`
}

type ServiceResponse struct {
	Optional *bool `json:"optional,omitempty"`
}

type ServiceDescription struct {
	Name        *string                     `json:"name,omitempty"`
	Description *string                     `json:"description,omitempty"`
	Fields      *map[string]ServiceField    `json:"fields,omitempty"`
	Target      *map[string][]ServiceEntity `json:"target,omitempty"`
	Response    *ServiceResponse            `json:"response,omitempty"`
}

type Service struct {
	Domain   *string                       `json:"domain,omitempty"`
	Services map[string]ServiceDescription `json:"services"`
}

type APIHistory struct {
	Attributes  map[string]any `json:"attributes"`
	EntityID    string         `json:"entity_id"`
	LastChanged ha.TimeString  `json:"last_changed"`
	LastUpdated ha.TimeString  `json:"last_updated"`
	State       string         `json:"state"`
}

type APIParam func(params *url.Values)

// WithEndTime sets where the requested period ends (the end_time query
// parameter). Without it Home Assistant picks the length of the period.
func WithEndTime(endTime time.Time) APIParam {
	return func(params *url.Values) {
		params.Set("end_time", endTime.Format(time.RFC3339))
	}
}

// WithFilterEntityIDs limits the history to these entities
// (filter_entity_id).
func WithFilterEntityIDs(entityIDs ...string) APIParam {
	return func(params *url.Values) {
		params.Set("filter_entity_id", strings.Join(entityIDs, ","))
	}
}

// WithMinimalResponse sends minimal_response: the entries between the first
// and the last of each entity are trimmed down, which makes a smaller answer.
func WithMinimalResponse(minimalResponse bool) APIParam {
	return func(params *url.Values) {
		if minimalResponse {
			params.Set("minimal_response", "true")
		} else {
			params.Del("minimal_response")
		}
	}
}

// WithNoAttributes sends no_attributes, leaving attributes out of the answer.
func WithNoAttributes(noAttributes bool) APIParam {
	return func(params *url.Values) {
		if noAttributes {
			params.Set("no_attributes", "true")
		} else {
			params.Del("no_attributes")
		}
	}
}

// WithSignificantChangesOnly sends significant_changes_only, so that minor
// updates are left out.
func WithSignificantChangesOnly(significantChangesOnly bool) APIParam {
	return func(params *url.Values) {
		if significantChangesOnly {
			params.Set("significant_changes_only", "true")
		} else {
			params.Del("significant_changes_only")
		}
	}
}

// GetAPIHistory calls GET /api/history/period/<start> and returns one list of
// states per entity. It takes WithEndTime, WithFilterEntityIDs,
// WithMinimalResponse, WithNoAttributes and WithSignificantChangesOnly.
func (c *Client) GetAPIHistory(ctx context.Context, start time.Time, params ...APIParam) ([][]APIHistory, error) {
	values := url.Values{}
	for _, param := range params {
		param(&values)
	}
	if values["filter_entity_id"] == nil {
		return nil, fmt.Errorf("filter_entity_id is required")
	}
	return sendJSON[[][]APIHistory](ctx, c, http.MethodGet, "/api/history/period/"+start.Format(time.RFC3339), values, nil)
}

type LogbookEntry struct {
	ContextID           *string       `json:"context_id,omitempty"`
	ContextDomain       *string       `json:"context_domain,omitempty"`
	ContextUserID       *string       `json:"context_user_id,omitempty"`
	ContextEntityID     *string       `json:"context_entity_id,omitempty"`
	ContextEntityIDName *string       `json:"context_entity_id_name,omitempty"`
	ContextService      *string       `json:"context_service,omitempty"`
	ContextEventType    *string       `json:"context_event_type,omitempty"`
	ContextMessage      string        `json:"context_message,omitempty"`
	ContextName         string        `json:"context_name,omitempty"`
	ContextState        string        `json:"context_state,omitempty"`
	ContextSource       string        `json:"context_source,omitempty"`
	Source              string        `json:"source,omitempty"`
	Domain              string        `json:"domain,omitempty"`
	EntityID            string        `json:"entity_id,omitempty"`
	Message             string        `json:"message,omitempty"`
	Name                string        `json:"name,omitempty"`
	Icon                ha.Icon       `json:"icon,omitempty"`
	State               string        `json:"state,omitempty"`
	When                ha.TimeString `json:"when,omitempty"`
	// Attributes carries extra details of some entries (an event's type).
	Attributes map[string]any `json:"attributes,omitempty"`
}

// WithEntityID limits the logbook to one entity. Home Assistant reads it from
// the "entity" query parameter (logbook/rest_api.py) and ignores any other.
func WithEntityID(entityID string) APIParam {
	return func(params *url.Values) {
		params.Set("entity", entityID)
	}
}

// GetLogbookEntries calls GET /api/logbook/<start>. It takes WithEntityID and
// WithEndTime.
func (c *Client) GetLogbookEntries(ctx context.Context, start time.Time, params ...APIParam) ([]LogbookEntry, error) {
	values := url.Values{}
	for _, param := range params {
		param(&values)
	}
	return sendJSON[[]LogbookEntry](ctx, c, http.MethodGet, "/api/logbook/"+start.Format(time.RFC3339), values, nil)
}

// StateContext identifies what caused a state change.
type StateContext struct {
	ID       string  `json:"id"`
	ParentID *string `json:"parent_id"`
	UserID   *string `json:"user_id"`
}

type StateEntry struct {
	Attributes   map[string]any `json:"attributes"`
	Context      StateContext   `json:"context"`
	EntityID     string         `json:"entity_id"`
	LastChanged  ha.TimeString  `json:"last_changed"`
	LastReported ha.TimeString  `json:"last_reported"`
	LastUpdated  ha.TimeString  `json:"last_updated"`
	State        string         `json:"state"`
}

type CameraImageData struct {
	ContentType string `json:"content_type"`
	Data        []byte `json:"data"`
}

// GetCameraImage calls GET /api/camera_proxy/<entityID> for a camera's current
// picture.
func (c *Client) GetCameraImage(ctx context.Context, entityID string) (*CameraImageData, error) {
	body, header, err := c.do(ctx, http.MethodGet, "/api/camera_proxy/"+entityID, nil, nil)
	if err != nil {
		return nil, err
	}
	return &CameraImageData{ContentType: header.Get("Content-Type"), Data: body}, nil
}

type Calendar struct {
	EntityID string `json:"entity_id"`
	Name     string `json:"name"`
}

func WithStart[T ha.Time](start T) APIParam {
	return func(params *url.Values) {
		params.Set("start", start.String())
	}
}

func WithEnd[T ha.Time](end T) APIParam {
	return func(params *url.Values) {
		params.Set("end", end.String())
	}
}

// EventTime is either a whole day date or a precise timestamp. Values are kept verbatim; use the Date and DateTime types to interpret them.
type EventTime struct {
	Date     *string `json:"date,omitempty"`
	DateTime *string `json:"dateTime,omitempty"`
}

type CalendarEvent struct {
	Summary      string    `json:"summary"`
	Description  *string   `json:"description,omitempty"`
	Start        EventTime `json:"start"`
	End          EventTime `json:"end"`
	Location     *string   `json:"location,omitempty"`
	UID          *string   `json:"uid"`
	RecurrenceID *string   `json:"recurrence_id"`
	RRule        *string   `json:"rrule"`
	// Status is "confirmed" or "tentative", nil when the calendar says neither.
	Status *string `json:"status"`
}

// GetCalendarEvents calls GET /api/calendars/<calendarID> for the events from
// start up to, not including, end. An all-day event's start and end hold a
// date, any other's a dateTime; see EventTime.
//
// See: https://www.home-assistant.io/integrations/calendar/
func (c *Client) GetCalendarEvents(ctx context.Context, calendarID string, start ha.Time, end ha.Time, params ...APIParam) ([]CalendarEvent, error) {
	values := url.Values{}
	for _, param := range params {
		param(&values)
	}
	values.Set("start", start.String())
	values.Set("end", end.String())
	return sendJSON[[]CalendarEvent](ctx, c, http.MethodGet, "/api/calendars/"+calendarID, values, nil)
}

type SetStateRequest struct {
	State      string         `json:"state"`
	Attributes map[string]any `json:"attributes"`
}

// SetStateResponse is the full state object returned when setting a state.
type SetStateResponse = StateEntry

// SetState calls POST /api/states/<entityID>. It writes to the state machine
// only: no entity needs to exist under the id, and no device is told.
func (c *Client) SetState(ctx context.Context, entityID string, request SetStateRequest) (*SetStateResponse, error) {
	return sendJSON[*SetStateResponse](ctx, c, http.MethodPost, "/api/states/"+entityID, nil, request)
}

// SendEvent calls POST /api/events/<event>, firing the event with eventData as
// its data.
func (c *Client) SendEvent(ctx context.Context, event string, eventData any) (*APIStatus, error) {
	return sendJSON[*APIStatus](ctx, c, http.MethodPost, "/api/events/"+event, nil, eventData)
}

// CallService calls POST /api/services/<domain>/<service> with serviceData,
// which may be nil, and returns the states that changed while it ran.
func (c *Client) CallService(ctx context.Context, domain string, service string, serviceData any) ([]StateEntry, error) {
	return sendJSON[[]StateEntry](ctx, c, http.MethodPost, "/api/services/"+domain+"/"+service, nil, serviceData)
}

// ServiceCallResponse is returned by CallServiceForResponse: the states that
// changed while the service was executing plus the response data returned by
// the service itself.
type ServiceCallResponse struct {
	ChangedStates   []StateEntry   `json:"changed_states"`
	ServiceResponse map[string]any `json:"service_response"`
}

// CallServiceForResponse calls a service that supports response data (e.g.
// calendar.get_events) and returns both the changed states and the service
// response.
func (c *Client) CallServiceForResponse(ctx context.Context, domain string, service string, serviceData any) (*ServiceCallResponse, error) {
	return sendJSON[*ServiceCallResponse](ctx, c, http.MethodPost, "/api/services/"+domain+"/"+service+"?return_response", nil, serviceData)
}

// RenderTemplate calls POST /api/template and returns what Home Assistant
// renders template to.
//
// See: https://www.home-assistant.io/docs/configuration/templating/
func (c *Client) RenderTemplate(ctx context.Context, template string) (string, error) {
	data, err := json.Marshal(map[string]any{"template": template})
	if err != nil {
		return "", err
	}
	out, _, err := c.do(ctx, http.MethodPost, "/api/template", nil, data)
	return string(out), err
}

type CheckConfigResult string

const (
	CheckConfigResultValid   = CheckConfigResult("valid")
	CheckConfigResultInvalid = CheckConfigResult("invalid")
)

type CheckConfigResponse struct {
	Errors *string           `json:"errors,omitempty"`
	Result CheckConfigResult `json:"result"`
}

func (c *Client) CheckConfig(ctx context.Context) (*CheckConfigResponse, error) {
	return sendJSON[*CheckConfigResponse](ctx, c, http.MethodPost, "/api/config/core/check_config", nil, nil)
}

// HandleIntent calls POST /api/intent/handle. The endpoint exists only when the
// intent integration is loaded.
//
// See: https://www.home-assistant.io/integrations/intent/
func (c *Client) HandleIntent(ctx context.Context, intentData any) error {
	data, err := json.Marshal(intentData)
	if err != nil {
		return err
	}
	_, _, err = c.do(ctx, http.MethodPost, "/api/intent/handle", nil, data)
	return err
}
