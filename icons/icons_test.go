package icons_test

import (
	"testing"

	"github.com/taumatix/homeassistant-go/icons"
)

func TestConstantsAreMDINames(t *testing.T) {
	got := icons.Lightbulb
	if got != "mdi:lightbulb" {
		t.Fatalf("icons.Lightbulb = %q", got)
	}
}
