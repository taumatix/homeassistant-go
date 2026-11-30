package mqtttest_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/taumatix/homeassistant-go/domains/switches"
	"github.com/taumatix/homeassistant-go/mqtt"
	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

// Example fakes Home Assistant at the broker: a real mqtt.Client serves a switch,
// and the test reads what reached the broker and sends a command back.
func Example() {
	t := &testing.T{} // in a real test, use the *testing.T you are given
	broker := mqtttest.New(t)
	defer broker.Stop() // a real *testing.T would do this for you

	ctx := context.Background()
	client := mqtt.NewClient(mqtt.WithBroker(broker.URL()), mqtt.WithClientID("lamp-service"))
	if err := client.Connect(ctx, nil); err != nil {
		panic(err)
	}
	defer func() { _ = client.Close(ctx) }()

	lamp, err := switches.NewDevice(ctx, client, "lamp")
	if err != nil {
		panic(err)
	}
	if err := lamp.ReportState(ctx, true); err != nil {
		panic(err)
	}

	// The broker records a publish just after acknowledging it, so wait for it
	// (in a real test, broker.AwaitPayload does this).
	var state string
	for deadline := time.Now().Add(5 * time.Second); state == "" && time.Now().Before(deadline); {
		state, _ = broker.Published(*lamp.Config().StateTopic)
		time.Sleep(5 * time.Millisecond)
	}
	fmt.Println(state)
	// Output: ON
}
