package apitest_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/taumatix/homeassistant-go/api/apitest"
)

func Example() {
	t := &testing.T{} // in a real test, use the *testing.T you are given
	server := apitest.New(t)
	server.HandleJSON(t, "GET", "/api/states", []map[string]any{{"entity_id": "switch.lamp", "state": "off"}})

	states, err := server.Client().GetStates(context.Background())
	if err != nil {
		panic(err)
	}
	fmt.Println(states[0].EntityID, states[0].State)
	// Output: switch.lamp off
}
