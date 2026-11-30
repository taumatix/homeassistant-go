package domains_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/taumatix/homeassistant-go/domains/aitask"
	"github.com/taumatix/homeassistant-go/domains/assistsatellite"
	"github.com/taumatix/homeassistant-go/domains/calendar"
	"github.com/taumatix/homeassistant-go/domains/conversation"
	"github.com/taumatix/homeassistant-go/domains/mediaplayer"
	"github.com/taumatix/homeassistant-go/domains/remote"
	"github.com/taumatix/homeassistant-go/domains/todo"
	"github.com/taumatix/homeassistant-go/domains/weather"
)

// Source: ai_task/const.py AITaskEntityFeature.
func TestAITaskFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 1, aitask.FeatureGenerateData)
	assert.EqualValues(t, 2, aitask.FeatureSupportAttachments)
	assert.EqualValues(t, 4, aitask.FeatureGenerateImage)
	assert.EqualValues(t, 8, aitask.FeatureEvaluate)
}

// Source: assist_satellite/const.py AssistSatelliteEntityFeature.
func TestAssistSatelliteFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 1, assistsatellite.FeatureAnnounce)
	assert.EqualValues(t, 2, assistsatellite.FeatureStartConversation)
}

// Source: calendar/const.py CalendarEntityFeature.
func TestCalendarFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 1, calendar.FeatureCreateEvent)
	assert.EqualValues(t, 2, calendar.FeatureDeleteEvent)
	assert.EqualValues(t, 4, calendar.FeatureUpdateEvent)
}

// Source: conversation/const.py ConversationEntityFeature.
func TestConversationFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 1, conversation.FeatureControl)
}

// Source: media_player/const.py MediaPlayerEntityFeature. Bit 6 is unused.
func TestMediaPlayerFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 1, mediaplayer.FeaturePause)
	assert.EqualValues(t, 2, mediaplayer.FeatureSeek)
	assert.EqualValues(t, 4, mediaplayer.FeatureVolumeSet)
	assert.EqualValues(t, 8, mediaplayer.FeatureVolumeMute)
	assert.EqualValues(t, 16, mediaplayer.FeaturePreviousTrack)
	assert.EqualValues(t, 32, mediaplayer.FeatureNextTrack)
	assert.EqualValues(t, 128, mediaplayer.FeatureTurnOn)
	assert.EqualValues(t, 256, mediaplayer.FeatureTurnOff)
	assert.EqualValues(t, 512, mediaplayer.FeaturePlayMedia)
	assert.EqualValues(t, 1024, mediaplayer.FeatureVolumeStep)
	assert.EqualValues(t, 2048, mediaplayer.FeatureSelectSource)
	assert.EqualValues(t, 4096, mediaplayer.FeatureStop)
	assert.EqualValues(t, 8192, mediaplayer.FeatureClearPlaylist)
	assert.EqualValues(t, 16384, mediaplayer.FeaturePlay)
	assert.EqualValues(t, 32768, mediaplayer.FeatureShuffleSet)
	assert.EqualValues(t, 65536, mediaplayer.FeatureSelectSoundMode)
	assert.EqualValues(t, 131072, mediaplayer.FeatureBrowseMedia)
	assert.EqualValues(t, 262144, mediaplayer.FeatureRepeatSet)
	assert.EqualValues(t, 524288, mediaplayer.FeatureGrouping)
	assert.EqualValues(t, 1048576, mediaplayer.FeatureMediaAnnounce)
	assert.EqualValues(t, 2097152, mediaplayer.FeatureMediaEnqueue)
	assert.EqualValues(t, 4194304, mediaplayer.FeatureSearchMedia)
}

// Source: remote/const.py RemoteEntityFeature.
func TestRemoteFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 1, remote.FeatureLearnCommand)
	assert.EqualValues(t, 2, remote.FeatureDeleteCommand)
	assert.EqualValues(t, 4, remote.FeatureActivity)
}

// Source: todo/const.py TodoListEntityFeature.
func TestTodoFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 1, todo.FeatureCreateTodoItem)
	assert.EqualValues(t, 2, todo.FeatureDeleteTodoItem)
	assert.EqualValues(t, 4, todo.FeatureUpdateTodoItem)
	assert.EqualValues(t, 8, todo.FeatureMoveTodoItem)
	assert.EqualValues(t, 16, todo.FeatureSetDueDateOnItem)
	assert.EqualValues(t, 32, todo.FeatureSetDueDatetimeOnItem)
	assert.EqualValues(t, 64, todo.FeatureSetDescriptionOnItem)
}

// Source: weather/const.py WeatherEntityFeature.
func TestWeatherFeatureValuesMatchHomeAssistant(t *testing.T) {
	assert.EqualValues(t, 1, weather.FeatureForecastDaily)
	assert.EqualValues(t, 2, weather.FeatureForecastHourly)
	assert.EqualValues(t, 4, weather.FeatureForecastTwiceDaily)
}
