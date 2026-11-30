package ha

// DeviceTrackerSourceType is how a device tracker learned its position.
type DeviceTrackerSourceType string

// The documented source types of a device tracker entity.
const (
	DeviceTrackerSourceTypeGPS         DeviceTrackerSourceType = "gps"
	DeviceTrackerSourceTypeRouter      DeviceTrackerSourceType = "router"
	DeviceTrackerSourceTypeBluetooth   DeviceTrackerSourceType = "bluetooth"
	DeviceTrackerSourceTypeBluetoothLE DeviceTrackerSourceType = "bluetooth_le"
)

// ToDoListTodoItemStatus is the status of one to-do item.
type ToDoListTodoItemStatus string

// The statuses a to-do item can have.
const (
	ToDoListTodoItemStatusNeedsAction ToDoListTodoItemStatus = "needs_action"
	ToDoListTodoItemStatusCompleted   ToDoListTodoItemStatus = "completed"
)

// MediaPlayerMediaClass is the class of a media item.
type MediaPlayerMediaClass string

// SpeechToTextAudioFormats is a supported audio container format.
type SpeechToTextAudioFormats string

// SpeechToTextAudioFormatWAV is the only container format Home Assistant defines.
const SpeechToTextAudioFormatWAV SpeechToTextAudioFormats = "wav"

// SpeechToTextAudioCodecs is a supported audio codec.
type SpeechToTextAudioCodecs string

// The audio codecs Home Assistant defines for speech to text.
const (
	SpeechToTextAudioCodecPCM  SpeechToTextAudioCodecs = "pcm"
	SpeechToTextAudioCodecOpus SpeechToTextAudioCodecs = "opus"
)

// SpeechToTextAudioBitRates is a supported sample size in bits.
type SpeechToTextAudioBitRates int

// The bit rates Home Assistant defines for speech to text.
const (
	SpeechToTextBitRate8  SpeechToTextAudioBitRates = 8
	SpeechToTextBitRate16 SpeechToTextAudioBitRates = 16
	SpeechToTextBitRate24 SpeechToTextAudioBitRates = 24
	SpeechToTextBitRate32 SpeechToTextAudioBitRates = 32
)

// SpeechToTextAudioSampleRates is a supported sample rate in Hz.
type SpeechToTextAudioSampleRates int

// The sample rates Home Assistant defines for speech to text.
const (
	SpeechToTextSampleRate8000  SpeechToTextAudioSampleRates = 8000
	SpeechToTextSampleRate11025 SpeechToTextAudioSampleRates = 11025
	SpeechToTextSampleRate16000 SpeechToTextAudioSampleRates = 16000
	SpeechToTextSampleRate18900 SpeechToTextAudioSampleRates = 18900
	SpeechToTextSampleRate22050 SpeechToTextAudioSampleRates = 22050
	SpeechToTextSampleRate32000 SpeechToTextAudioSampleRates = 32000
	SpeechToTextSampleRate37800 SpeechToTextAudioSampleRates = 37800
	SpeechToTextSampleRate44100 SpeechToTextAudioSampleRates = 44100
	SpeechToTextSampleRate48000 SpeechToTextAudioSampleRates = 48000
)

// SpeechToTextAudioChannels is a supported channel count.
type SpeechToTextAudioChannels int

// The channel layouts Home Assistant defines for speech to text.
const (
	SpeechToTextChannelMono   SpeechToTextAudioChannels = 1
	SpeechToTextChannelStereo SpeechToTextAudioChannels = 2
)

// Icon is a Home Assistant icon name such as "mdi:lightbulb". Any string
// converts to it; the icons package has a constant for every known one.
// see: https://www.home-assistant.io/integrations/homeassistant/#icon
type Icon string
