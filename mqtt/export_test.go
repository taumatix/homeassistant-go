package mqtt

// The domain packages import mqtt, so the tests that serve and control domains
// are in package mqtt_test. These give them the in-package test helpers.
var (
	ProtocolVersions = protocolVersions
	ProtocolName     = protocolName
	ConnectClient    = connectClient
	AwaitMessage     = awaitMessage
)
