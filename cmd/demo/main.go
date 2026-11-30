// Command demo announces two sensors and a switch to a local broker and feeds
// them simulated values.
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
	fmt.Println("🚀 MQTT-HA Integration Demo")
	fmt.Println("===========================")

	// Create a client with MQTT broker configuration
	c := mqtt.NewClient(
		mqtt.WithBroker("tcp://localhost:1883"),
	)

	// Start the MQTT event stream
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	fmt.Println("🔌 Connecting to MQTT broker...")
	err := c.Connect(ctx, nil)
	if err != nil {
		log.Fatalf("Failed to start MQTT stream: %v", err)
	}

	// Wait for connection to be established
	time.Sleep(2 * time.Second)
	fmt.Println("✅ Connected to MQTT broker")

	// Create device details (shared across entities)
	device := &ha.MQTTDeviceDetails{
		Identifiers:  []string{"demo_device_001"},
		Name:         "MQTT-HA Demo Device",
		Manufacturer: "homeassistant-go",
		Model:        "Demo Device v1.0",
		SwVersion:    "1.0.0",
	}

	// 1. Create and publish temperature sensor
	fmt.Println("\n🌡️  Creating temperature sensor...")
	tempSensor := sensor.Config{
		Name:              &[]string{"Demo Temperature"}[0],
		StateTopic:        "demo/sensor/temperature/state",
		UnitOfMeasurement: &[]string{"°C"}[0],
		DeviceClass:       sensor.DeviceClassTemperature,
		Device:            device,
		UniqueId:          &[]string{"demo_temp_001"}[0],
		StateClass:        &[]string{"measurement"}[0],
	}

	tempRef := ha.ObjectRef{
		Component: "sensor",
		NodeID:    "demo",
		ObjectID:  "temperature",
	}

	err = c.PublishDiscovery(ctx, tempRef, &tempSensor, "homeassistant")
	if err != nil {
		log.Fatalf("Failed to publish temperature discovery: %v", err)
	}
	fmt.Println("📡 Published temperature sensor discovery")

	// 2. Create and publish humidity sensor
	fmt.Println("💧 Creating humidity sensor...")
	humiditySensor := sensor.Config{
		Name:              &[]string{"Demo Humidity"}[0],
		StateTopic:        "demo/sensor/humidity/state",
		UnitOfMeasurement: &[]string{"%"}[0],
		DeviceClass:       sensor.DeviceClassHumidity,
		Device:            device,
		UniqueId:          &[]string{"demo_humidity_001"}[0],
		StateClass:        &[]string{"measurement"}[0],
	}

	humidityRef := ha.ObjectRef{
		Component: "sensor",
		NodeID:    "demo",
		ObjectID:  "humidity",
	}

	err = c.PublishDiscovery(ctx, humidityRef, &humiditySensor, "homeassistant")
	if err != nil {
		log.Fatalf("Failed to publish humidity discovery: %v", err)
	}
	fmt.Println("📡 Published humidity sensor discovery")

	// 3. Create and publish controllable switch
	fmt.Println("💡 Creating controllable switch...")
	demoSwitch := switches.Config{
		Name:         &[]string{"Demo Switch"}[0],
		CommandTopic: "demo/switch/power/set",
		StateTopic:   &[]string{"demo/switch/power/state"}[0],
		PayloadOn:    &[]string{"ON"}[0],
		PayloadOff:   &[]string{"OFF"}[0],
		Device:       device,
		UniqueId:     &[]string{"demo_switch_001"}[0],
	}

	switchRef := ha.ObjectRef{
		Component: "switch",
		NodeID:    "demo",
		ObjectID:  "power",
	}

	err = c.PublishDiscovery(ctx, switchRef, &demoSwitch, "homeassistant")
	if err != nil {
		log.Fatalf("Failed to publish switch discovery: %v", err)
	}
	fmt.Println("📡 Published switch discovery")

	// Subscribe to switch commands
	switchState := "OFF"
	switchSubscription, err := c.Subscribe(ctx, "demo/switch/power/set", func(message mqtt.Message) error {
		command := string(message.Payload)

		if command == "ON" || command == "OFF" {
			switchState = command
			fmt.Printf("🔄 Switch command received: %s\n", command)

			// Publish the new state back
			err := c.Publish(ctx, "demo/switch/power/state", []byte(command), 1, true)
			if err != nil {
				fmt.Printf("❌ Failed to publish switch state: %v\n", err)
			} else {
				fmt.Printf("✅ Published switch state: %s\n", command)
			}
		}
		return nil
	})
	if err != nil {
		log.Fatalf("Failed to subscribe to switch commands: %v", err)
	}
	defer func() {
		if err := c.Unsubscribe(ctx, switchSubscription); err != nil {
			fmt.Printf("❌ Failed to unsubscribe from switch commands: %v\n", err)
		}
	}()

	// Set initial switch state
	err = c.Publish(ctx, "demo/switch/power/state", []byte("OFF"), 1, true)
	if err != nil {
		fmt.Printf("❌ Failed to publish initial switch state: %v\n", err)
	}

	// 4. Start publishing sensor data periodically
	fmt.Println("\n📊 Starting sensor data simulation...")
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()

		temperature := 20.0
		humidity := 45.0

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				// Simulate realistic sensor variations
				temperature += (float64(time.Now().Unix()%7) - 3) * 0.5 // -1.5°C to +1.5°C variation
				humidity += (float64(time.Now().Unix()%5) - 2) * 2.0    // -4% to +4% variation

				// Keep values in realistic ranges
				if temperature < 15 {
					temperature = 15
				}
				if temperature > 35 {
					temperature = 35
				}
				if humidity < 20 {
					humidity = 20
				}
				if humidity > 80 {
					humidity = 80
				}

				// Publish temperature
				tempPayload := fmt.Sprintf("%.1f", temperature)
				err := c.Publish(ctx, "demo/sensor/temperature/state", []byte(tempPayload), 1, false)
				if err != nil {
					fmt.Printf("❌ Failed to publish temperature: %v\n", err)
				} else {
					fmt.Printf("🌡️  Temperature: %s°C\n", tempPayload)
				}

				// Publish humidity
				humidityPayload := fmt.Sprintf("%.0f", humidity)
				err = c.Publish(ctx, "demo/sensor/humidity/state", []byte(humidityPayload), 1, false)
				if err != nil {
					fmt.Printf("❌ Failed to publish humidity: %v\n", err)
				} else {
					fmt.Printf("💧 Humidity: %s%%\n", humidityPayload)
				}

				fmt.Printf("💡 Switch State: %s\n", switchState)
				fmt.Println("---")
			}
		}
	}()

	fmt.Println("\n🎉 Demo running!")
	fmt.Println("📋 What to do next:")
	fmt.Println("   1. Open Home Assistant: http://localhost:8123")
	fmt.Println("   2. Go to Settings > Devices & Services")
	fmt.Println("   3. Add MQTT integration (broker: mqtt, port: 1883)")
	fmt.Println("   4. Check for the 'MQTT-HA Demo Device' in your devices")
	fmt.Println("   5. View the temperature and humidity sensors")
	fmt.Println("   6. Try controlling the demo switch")
	fmt.Println("\n🛑 Press Ctrl+C to exit...")

	// Wait for signal
	<-ctx.Done()
	// Connect's ctx no longer owns the connection; end it explicitly.
	closeCtx, closeCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer closeCancel()
	if err := c.Close(closeCtx); err != nil {
		log.Printf("close: %v", err)
	}
	fmt.Println("\n👋 Shutting down demo...")
}
