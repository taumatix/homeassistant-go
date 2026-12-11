package curate

// Domains is every decision, by domain. A domain without an entry is generated
// from the spec alone.
var Domains = map[string]Domain{
	// ---- Attributes core does not annotate ----

	"camera": {
		Attributes: map[string]Field{"access_token": accessToken},
		// Core requires `topic`; the image bytes published there have no state
		// representation.
		IgnoredTopics: because("carries image bytes, which have no state representation", "topic"),
		DefaultTopics: []DefaultTopic{{Option: "topic", Suffix: "image"}},
		SkipServices:  because("needs required parameters; not offered yet", "snapshot", "play_stream", "record"),
		Notes:         []string{"snapshot, play_stream and record need required parameters and have no method yet."},
	},
	"image": {
		Attributes:    map[string]Field{"access_token": accessToken},
		IgnoredTopics: because("carries image bytes or their URL, which have no state representation", "image_topic", "url_topic"),
		// Core requires url_topic or image_topic (a check across options);
		// url_topic is the default unless the caller set image_topic.
		DefaultTopics: []DefaultTopic{{Option: "url_topic", Suffix: "url", UnlessSet: []string{"image_topic"}}},
	},
	"image_processing": {
		Attributes: map[string]Field{
			"faces":       forced(Any.List(), "a list of FaceInformation dicts; the legacy class annotates no property"),
			"total_faces": forced(Int.Opt(), "a count; the legacy class annotates no property"),
		},
		NoDeveloperPage: noEntityPage,
	},
	"scene": {
		Attributes: map[string]Field{
			"entity_id": forced(String.List(), "set by the homeassistant integration's scene platform, not by the scene component"),
			"id":        forced(String.Opt(), "set by the homeassistant integration's scene platform, not by the scene component"),
		},
		PayloadDefaults: map[string]string{"payload_on": "ON"},
	},

	// ---- Service fields whose selector has no value type ----

	"assist_satellite": {ServiceFields: map[string]Field{
		"announce.media_id":                       assistMedia,
		"announce.preannounce_media_id":           assistMedia,
		"start_conversation.preannounce_media_id": assistMedia,
		"start_conversation.start_media_id":       assistMedia,
	}},
	"calendar": {ServiceFields: map[string]Field{
		"create_event.in": forced(Any.Dict(), "a relative start such as {days: 2}; the catalog gives it no selector"),
	}},
	"media_player": {
		ServiceFields: map[string]Field{
			"play_media.media": forced(Any.Dict(), "a media selector: media_content_id, media_content_type and metadata"),
		},
		SkipStructs: skipped(pythonOnly, "SearchMedia"),
		Retired:     map[string][]RetiredMember{"MediaPlayerState": {{Name: "STANDBY", Value: "standby", Since: "2026.12"}}},
	},
	"remote": {ServiceFields: map[string]Field{
		"send_command.command":   remoteCommand,
		"learn_command.command":  remoteCommand,
		"delete_command.command": remoteCommand,
	}},
	"tts": {
		ServiceFields: map[string]Field{
			"speak.options": forced(Any.Dict(), "options of the engine, of any shape"),
		},
		SkipStructs: skipped(pythonOnly, "TTSAudioResponse"),
	},

	"device_tracker": {
		Attributes: map[string]Field{"tracking_type": forced(Local("TrackingType"), "set from a constant in a class level mapping")},
	},

	// ---- Payloads core gives no default ----

	"lock": {PayloadDefaults: map[string]string{"payload_open": "OPEN"}},
	"update": {
		PayloadDefaults: map[string]string{"payload_install": "install"},
		IgnoredTopics:   because("the latest version is reported in the state document", "latest_version_topic"),
		Notes:           []string{"The MQTT update state topic carries a JSON document and is not decoded yet."},
	},
	"valve": {
		PayloadDefaults: map[string]string{"payload_open": "OPEN", "payload_close": "CLOSE", "payload_stop": "STOP"},
	},

	// ---- Topics and services which need a decision ----

	"climate": {
		// climate.set_temperature has a second shape driving the heat_cool
		// range; core publishes low and high from the one method.
		Setters: []Setter{{
			Name:    "TemperatureRange",
			Service: "set_temperature",
			Params: []SetterParam{
				{Name: "low", Key: "target_temp_low", CommandTopic: "temperature_low_command_topic"},
				{Name: "high", Key: "target_temp_high", CommandTopic: "temperature_high_command_topic"},
			},
		}},
		ReplacedTopics: []string{"temperature_low_command_topic", "temperature_high_command_topic"},
		// Humidity topics are served only when the device declares bounds: core
		// requires the two bounds to make sense together with the topics.
		DeviceGates: map[string][]string{
			"Humidity":        {"min_humidity", "max_humidity"},
			"CurrentHumidity": {"min_humidity", "max_humidity"},
		},
		// hvac_action reporting is opt-in through WithConfig.
		DeviceSkip: []string{"Action"},
		DeviceOptions: []DeviceOption{
			{Name: "TemperatureLimits", Options: []string{"min_temp", "max_temp"}},
			{Name: "Humidity", Options: []string{"min_humidity", "max_humidity"}},
		},
		ServiceFields: omitted("SetHVACMode sets the mode", "set_temperature.hvac_mode"),
	},
	"cover": {
		ServiceFields: omitted("SetPosition takes the position only; a speed is not offered yet", "set_cover_position.speed"),
	},
	"infrared": {
		NoServices:    "infrared defines no services: other integrations send through its Python helpers",
		IgnoredTopics: because("carries the command document an emitter sends, which is not offered yet", "command_topic"),
		// The emitter variant requires command_topic.
		DefaultTopics: []DefaultTopic{{Option: "command_topic", Suffix: "set"}},
	},
	"light": {
		IgnoredTopics: because("the color subsystems publish compound payloads, not offered yet",
			"hs_command_topic", "hs_state_topic", "rgb_command_topic", "rgb_state_topic", "rgbw_command_topic",
			"rgbw_state_topic", "rgbww_command_topic", "rgbww_state_topic", "xy_command_topic", "xy_state_topic",
			"white_command_topic"),
		ServiceFields: omitted("a color or white parameter whose selector has no Go type; not offered yet",
			"turn_on.hs_color", "turn_on.rgbw_color", "turn_on.rgbww_color", "turn_on.white", "turn_on.xy_color",
			"toggle.hs_color", "toggle.rgbw_color", "toggle.rgbww_color", "toggle.white", "toggle.xy_color"),
		Notes: []string{
			"MQTT support covers the basic (default) schema only; the json and template",
			"schemas and the color subsystems are reachable through WithConfig on the",
			"device side.",
		},
	},
	"notify": {
		IgnoredTopics: because("carries the free-text message; not offered yet", "command_topic"),
		Notes:         []string{"Sending over MQTT is not offered yet; use SendMessage over HTTP."},
	},
	"vacuum": {
		IgnoredTopics: merged(
			because("carries a JSON document, which is not decoded yet", "state_topic"),
			because("not offered yet", "clean_segments_command_topic", "send_command_topic"),
		),
		SkipServices: because("needs required parameters; not offered yet", "send_command"),
		Notes:        []string{"The MQTT vacuum state topic carries a JSON document and is not decoded yet."},
	},
	"event": {
		NoServices: "an event entity is read-only; Home Assistant defines no event services",
		Notes:      []string{"The MQTT event payload is a JSON document and is not decoded yet."},
	},

	"water_heater": {
		ServiceFields: omitted("SetOperationMode sets the mode", "set_temperature.operation_mode"),
		SkipServices:  because(needsParameters, "set_away_mode"),
	},
	"fan": {SkipServices: because(needsParameters, "oscillate")},

	// ---- Structures which never travel ----

	"ai_task":      {SkipStructs: skipped(pythonOnly, "GenImageTaskResult")},
	"conversation": {SkipStructs: skipped(pythonOnly, "ConversationResult")},
	"timer_list": {
		SkipStructs: skipped("holds a duration, which has no Go type yet", "TimerItem"),
		// Checked 2026-12-11: contributors.home-assistant.io answers 404.
		NoDeveloperPage: "new in 2026.12; not published yet",
		ServiceFields: omitted("a duration has no Go type yet; use CallService",
			"add_time.duration", "create_timer.duration", "subtract_time.duration"),
	},
	"wake_word": {
		NoServices:      "wake word engines define no services",
		SkipStructs:     skipped(pythonOnly, "DetectionResult"),
		NoDeveloperPage: noEntityPage,
	},

	// ---- Why a domain has no services ----

	"air_quality":     {NoServices: "Home Assistant defines no air_quality services"},
	"binary_sensor":   {NoServices: "a binary sensor is read-only; Home Assistant defines no binary_sensor services"},
	"geo_location":    {NoServices: "Home Assistant defines no geo_location services"},
	"radio_frequency": {NoServices: "radio_frequency defines no services: other integrations send through its Python helpers"},
	"sensor":          {NoServices: "a sensor is read-only; Home Assistant defines no sensor services"},
	"stt":             {NoServices: "speech-to-text engines define no services; audio is streamed to POST /api/stt/<entity_id>"},

	// ---- Not entities ----

	"device_trigger": {
		NoDevice:          "not an entity: Home Assistant only reads trigger events from the configured topic",
		NoIntegrationPage: "only the MQTT page exists; /integrations/device_trigger/ answered 404 on 2026-11-30",
	},
	"tag": {NoDevice: "not an entity: Home Assistant only reads scans from the configured topic"},
}

const noEntityPage = "its developer documentation URL redirected to the site root on 2026-11-30"

var assistMedia = forced(Any, "a media id, or the object a media selector produces")

var remoteCommand = forced(Any, "a command or a list of commands")

// needsParameters is why a service with required fields and no parameter for
// them has no method: its options could all be left out.
const needsParameters = "needs required parameters; not offered yet"

// pythonOnly is why a structure holding bytes or a Python object is left out.
const pythonOnly = "what an integration returns inside Home Assistant; it holds bytes or a Python object, so clients never see it"

var accessToken = forced(String, "a token from a deque the class does not annotate")

// Unsupported maps domains the spec lists that the library does not generate
// to the reason. It is empty: every listed domain is generated.
var Unsupported = map[string]string{}
