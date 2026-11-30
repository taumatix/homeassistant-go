package ha

import (
	"fmt"
	"regexp"
)

var (
	checkID = regexp.MustCompile(`^[a-zA-Z0-9_-]*$`)
)

type Template string

type ObjectRef struct {
	Component string
	NodeID    string
	ObjectID  string
}

func (o *ObjectRef) ConfigTopic(discoveryPrefix string) (string, error) {
	if !checkID.MatchString(o.ObjectID) {
		return "", fmt.Errorf("invalid object ID: %s", o.ObjectID)
	}
	if o.NodeID == "" {
		return fmt.Sprintf("%s/%s/%s/config", discoveryPrefix, o.Component, o.ObjectID), nil
	}
	if !checkID.MatchString(o.NodeID) {
		return "", fmt.Errorf("invalid node ID: %s", o.NodeID)
	}
	return fmt.Sprintf("%s/%s/%s/%s/config", discoveryPrefix, o.Component, o.NodeID, o.ObjectID), nil
}

type MQTTDiscoverySchema interface {
	IsMQTTDiscoverySchema()
}

type DeviceDetails struct {
	Identifiers     []string `json:"identifiers"`
	Name            string   `json:"name"`
	Manufacturer    string   `json:"manufacturer"`
	Model           string   `json:"model,omitempty"`
	SwVersion       string   `json:"sw_version,omitempty"`
	SerialNumber    string   `json:"serial_number,omitempty"`
	HardwareVersion string   `json:"hw_version,omitempty"`
}

type MQTTDeviceDetails struct {
	// Identifiers are the device's unique IDs; Home Assistant groups
	// entities that share one. Mirrors DeviceDetails.Identifiers.
	Identifiers []string `json:"identifiers"`
	// Name is the device's name. Required.
	Name            string `json:"name"`
	Model           string `json:"model,omitempty"`
	Manufacturer    string `json:"manufacturer,omitempty"`
	SwVersion       string `json:"sw_version,omitempty"`
	SerialNumber    string `json:"serial_number,omitempty"`
	HardwareVersion string `json:"hw_version,omitempty"`
	// ConfigurationURL is a link to the device's own web UI.
	ConfigurationURL string `json:"configuration_url,omitempty"`
	// Connections are [type, id] pairs such as {"mac", "aa:bb:cc:00:11:22"} that
	// link this device to others known by the same connection.
	Connections [][2]string `json:"connections,omitempty"`
	// SuggestedArea is the area Home Assistant proposes when the device is first discovered.
	SuggestedArea string `json:"suggested_area,omitempty"`
	// ViaDevice is the identifier of the device this one connects through (a hub or bridge).
	ViaDevice string `json:"via_device,omitempty"`
}

// MQTTAvailability is one entry of an entity's availability list.
type MQTTAvailability struct {
	PayloadAvailable    string `json:"payload_available,omitempty"`
	PayloadNotAvailable string `json:"payload_not_available,omitempty"`
	Topic               string `json:"topic"`
	ValueTemplate       string `json:"value_template,omitempty"`
}

type DeviceOrigin struct {
	Name       string `json:"name"`
	SwVersion  string `json:"sw_version,omitempty"`
	SupportURL string `json:"support_url,omitempty"`
}
