package api

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/internal/gen/spec"
)

// covered says how the library covers an endpoint or command: exactly one of
// method and unsupported is set.
type covered struct {
	// method is a method of the receiver the table is checked against.
	method string
	// unsupported is why there is no method.
	unsupported string
}

// restCoverage lists the HTTP views core registers for the REST API. The
// client also has a method for POST /api/intent/handle, which another
// component registers.
var restCoverage = map[string]covered{
	"DELETE /api/states/<entity_id>":        {method: "DeleteState"},
	"GET /api/":                             {method: "GetAPIStatus"},
	"GET /api/calendars":                    {method: "GetCalendars"},
	"GET /api/calendars/<entity_id>":        {method: "GetCalendarEvents"},
	"GET /api/camera_proxy/<entity_id>":     {method: "GetCameraImage"},
	"GET /api/components":                   {method: "GetComponents"},
	"GET /api/config":                       {method: "GetConfig"},
	"GET /api/core/state":                   {method: "GetCoreState"},
	"GET /api/error_log":                    {method: "GetErrorLog"},
	"GET /api/events":                       {method: "GetEvents"},
	"GET /api/history/period/<datetime>":    {method: "GetAPIHistory"},
	"GET /api/logbook/<datetime>":           {method: "GetLogbookEntries"},
	"GET /api/services":                     {method: "GetServices"},
	"GET /api/states":                       {method: "GetStates"},
	"GET /api/states/<entity_id>":           {method: "GetState"},
	"GET /api/stream":                       {method: "StreamEvents"},
	"POST /api/config/core/check_config":    {method: "CheckConfig"},
	"POST /api/events/<event_type>":         {method: "SendEvent"},
	"POST /api/services/<domain>/<service>": {method: "CallService"},
	"POST /api/states/<entity_id>":          {method: "SetState"},
	"POST /api/template":                    {method: "RenderTemplate"},

	"GET /api/camera_proxy_stream/<entity_id>": {unsupported: "an endless MJPEG stream; not offered yet"},
	"GET /api/history/period":                  {unsupported: "GetAPIHistory always names the start time"},
	"GET /api/logbook":                         {unsupported: "GetLogbookEntries always names the start time"},
}

// forTheFrontend is why the commands the web interface drives itself with have
// no method.
const forTheFrontend = "serves Home Assistant's own web interface; use WSConn.Call"

// websocketCoverage is checked against WSConn. It lists the commands core's
// websocket_api component registers.
var websocketCoverage = map[string]covered{
	"call_service":       {method: "CallService"},
	"fire_event":         {method: "FireEvent"},
	"get_config":         {method: "GetConfig"},
	"get_services":       {method: "GetServices"},
	"get_states":         {method: "GetStates"},
	"ping":               {method: "Ping"},
	"subscribe_events":   {method: "SubscribeEvents"},
	"unsubscribe_events": {method: "UnsubscribeEvents"},

	"render_template":     {unsupported: "a template subscription; api.Client.RenderTemplate renders once"},
	"subscribe_entities":  {unsupported: "a compressed state stream for the frontend; SubscribeEvents delivers state changes"},
	"subscribe_trigger":   {unsupported: "trigger subscriptions need their own callback types"},
	"supported_features":  {unsupported: "coalesced messages are not supported"},
	"validate_config":     {unsupported: "needs typed trigger, condition and action payloads"},
	"execute_script":      {unsupported: "needs typed script actions; use WSConn.Call"},
	"subscribe_condition": {unsupported: "needs typed conditions; use WSConn.Call"},
	"test_condition":      {unsupported: "needs typed conditions; use WSConn.Call"},

	"condition_platforms/subscribe":    {unsupported: forTheFrontend},
	"dismiss_system_state":             {unsupported: forTheFrontend},
	"entity/source":                    {unsupported: forTheFrontend},
	"explain_target":                   {unsupported: forTheFrontend},
	"extract_from_target":              {unsupported: forTheFrontend},
	"get_conditions_for_target":        {unsupported: forTheFrontend},
	"get_services_for_target":          {unsupported: forTheFrontend},
	"get_triggers_for_target":          {unsupported: forTheFrontend},
	"integration/descriptions":         {unsupported: forTheFrontend},
	"integration/setup_info":           {unsupported: forTheFrontend},
	"integration/wait":                 {unsupported: forTheFrontend},
	"manifest/get":                     {unsupported: forTheFrontend},
	"manifest/list":                    {unsupported: forTheFrontend},
	"slugify":                          {unsupported: forTheFrontend},
	"subscribe_bootstrap_integrations": {unsupported: forTheFrontend},
	"subscribe_bootstrap_progress":     {unsupported: forTheFrontend},
	"subscribe_system_state":           {unsupported: forTheFrontend},
	"trigger_platforms/subscribe":      {unsupported: forTheFrontend},
}

func coreAPI(t *testing.T) spec.API {
	t.Helper()
	documented, err := spec.Load("../" + spec.CoreDir)
	require.NoError(t, err)
	return documented.API
}

// assertCovers fails when documented and table disagree, or a method the table
// names does not exist.
func assertCovers(t *testing.T, documented []string, table map[string]covered, receiver any) {
	t.Helper()
	require.NotEmpty(t, documented)
	for _, name := range documented {
		assert.Contains(t, table, name, "registered by core but neither covered nor listed as unsupported with a reason")
	}
	for name, c := range table {
		assert.Contains(t, documented, name, "no longer registered by core: remove the entry")
		assert.NotEqual(t, c.method == "", c.unsupported == "", "%s must have exactly one of method and unsupported", name)
		if c.method == "" {
			continue
		}
		_, exists := reflect.TypeOf(receiver).MethodByName(c.method)
		assert.True(t, exists, "%s: %T has no method %s", name, receiver, c.method)
	}
}

func TestEveryRESTViewIsCovered(t *testing.T) {
	assertCovers(t, coreAPI(t).REST, restCoverage, &Client{})
}

func TestEveryWebSocketCommandIsCovered(t *testing.T) {
	assertCovers(t, coreAPI(t).WebSocket, websocketCoverage, &WSConn{})
}
