// Command mqtt-test announces a sensor and a switch to a local broker and logs
// what Home Assistant sends back.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"time"

	ha "github.com/taumatix/homeassistant-go"
	"github.com/taumatix/homeassistant-go/domains/sensor"
	"github.com/taumatix/homeassistant-go/domains/switches"
	"github.com/taumatix/homeassistant-go/mqtt"
)

func main() {
	// Create a client with MQTT broker configuration
	c := mqtt.NewClient(
		mqtt.WithBroker("tcp://localhost:1883"),
	)

	// Start the MQTT event stream
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	err := c.Connect(ctx, nil)
	if err != nil {
		log.Fatalf("Failed to start MQTT stream: %v", err)
	}

	// Wait for connection to be established
	time.Sleep(2 * time.Second)

	// Create a test sensor discovery message
	sensorConfig := sensor.Config{
		Name:              &[]string{"Test Temperature Sensor"}[0],
		StateTopic:        "homeassistant/sensor/test_temp/state",
		UnitOfMeasurement: &[]string{"°C"}[0],
		DeviceClass:       sensor.DeviceClassTemperature,
		Device: &ha.MQTTDeviceDetails{
			Identifiers:  []string{"test_device_001"},
			Name:         "Test MQTT Device",
			Manufacturer: "homeassistant-go",
			Model:        "Test Sensor v1.0",
			SwVersion:    "1.0.0",
		},
		UniqueId: &[]string{"test_temp_sensor_001"}[0],
	}

	// Publish discovery message
	ref := ha.ObjectRef{
		Component: "sensor",
		NodeID:    "test_node",
		ObjectID:  "test_temp",
	}

	err = c.PublishDiscovery(ctx, ref, &sensorConfig, "homeassistant")
	if err != nil {
		log.Fatalf("Failed to publish discovery: %v", err)
	}

	fmt.Println("Published discovery message for test temperature sensor")

	// Publish some test data periodically
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()

		temperature := 20.0
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				// Simulate temperature changes
				temperature += (float64(time.Now().Unix()%3) - 1) * 2 // -2, 0, or +2

				payload := fmt.Sprintf("%.1f", temperature)
				err := c.Publish(ctx, "homeassistant/sensor/test_temp/state", []byte(payload), 1, false)
				if err != nil {
					fmt.Printf("Failed to publish state: %v\n", err)
				} else {
					fmt.Printf("Published temperature: %s°C\n", payload)
				}
			}
		}
	}()

	// Subscribe to Home Assistant status topic
	subscription, err := c.Subscribe(ctx, "homeassistant/status", func(message mqtt.Message) error {
		fmt.Printf("Home Assistant status: %s\n", message.Payload)
		return nil
	})
	if err != nil {
		log.Fatalf("Failed to subscribe to HA status: %v", err)
	}
	defer func() {
		if err := c.Unsubscribe(ctx, subscription); err != nil {
			fmt.Printf("Failed to unsubscribe from HA status: %v\n", err)
		}
	}()

	// Subscribe to discovery acknowledgment (if any)
	discoverySubscription, err := c.Subscribe(ctx, "homeassistant/+/+/+/config", func(message mqtt.Message) error {
		fmt.Printf("Discovery message received on %s: %s\n", message.Topic, message.Payload)
		return nil
	})
	if err != nil {
		log.Fatalf("Failed to subscribe to discovery: %v", err)
	}
	defer func() {
		if err := c.Unsubscribe(ctx, discoverySubscription); err != nil {
			fmt.Printf("Failed to unsubscribe from discovery: %v\n", err)
		}
	}()

	// Create a switch for testing commands
	switchConfig := switches.Config{
		Name:         &[]string{"Test Switch"}[0],
		CommandTopic: "homeassistant/switch/test_switch/set",
		StateTopic:   &[]string{"homeassistant/switch/test_switch/state"}[0],
		PayloadOn:    &[]string{"ON"}[0],
		PayloadOff:   &[]string{"OFF"}[0],
		Device: &ha.MQTTDeviceDetails{
			Identifiers:  []string{"test_device_001"}, // Same device as sensor
			Name:         "Test MQTT Device",
			Manufacturer: "homeassistant-go",
			Model:        "Test Sensor v1.0",
			SwVersion:    "1.0.0",
		},
		UniqueId: &[]string{"test_switch_001"}[0],
	}

	switchRef := ha.ObjectRef{
		Component: "switch",
		NodeID:    "test_node",
		ObjectID:  "test_switch",
	}

	err = c.PublishDiscovery(ctx, switchRef, &switchConfig, "homeassistant")
	if err != nil {
		log.Fatalf("Failed to publish switch discovery: %v", err)
	}

	fmt.Println("Published discovery message for test switch")

	// Subscribe to switch commands
	switchSubscription, err := c.Subscribe(ctx, "homeassistant/switch/test_switch/set", func(message mqtt.Message) error {
		command := string(message.Payload)

		fmt.Printf("Switch command received: %s\n", command)

		// Echo the command back as state
		err := c.Publish(ctx, "homeassistant/switch/test_switch/state", []byte(command), 1, true)
		if err != nil {
			fmt.Printf("Failed to publish switch state: %v\n", err)
		} else {
			fmt.Printf("Published switch state: %s\n", command)
		}
		return nil
	})
	if err != nil {
		log.Fatalf("Failed to subscribe to switch commands: %v", err)
	}
	defer func() {
		if err := c.Unsubscribe(ctx, switchSubscription); err != nil {
			fmt.Printf("Failed to unsubscribe from switch commands: %v\n", err)
		}
	}()

	// Set initial switch state
	err = c.Publish(ctx, "homeassistant/switch/test_switch/state", []byte("OFF"), 1, true)
	if err != nil {
		fmt.Printf("Failed to publish initial switch state: %v\n", err)
	}

	fmt.Println("MQTT test client running. Press Ctrl+C to exit...")
	fmt.Println("Check Home Assistant for new devices in Settings > Devices & Services")

	// Wait for signal
	<-ctx.Done()
	// Connect's ctx no longer owns the connection; end it explicitly.
	closeCtx, closeCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer closeCancel()
	if err := c.Close(closeCtx); err != nil {
		log.Printf("close: %v", err)
	}
	fmt.Println("Shutting down...")
}
