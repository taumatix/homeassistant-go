package test

import "testing"

func TestExternalHarnessFrom(t *testing.T) {
	h, err := externalHarnessFrom("http://127.0.0.1:18123", "tcp://127.0.0.1:11883")
	if err != nil {
		t.Fatal(err)
	}
	if h.BaseURL != "http://127.0.0.1:18123/" || h.WSURL != "ws://127.0.0.1:18123/api/websocket" ||
		h.BrokerURL != "tcp://127.0.0.1:11883" {
		t.Fatalf("unexpected harness %+v", h)
	}
}

func TestExternalHarnessFromRejectsHalfConfigured(t *testing.T) {
	if _, err := externalHarnessFrom("http://127.0.0.1:18123/", ""); err == nil {
		t.Fatal("want error when the broker is missing")
	}
	if _, err := externalHarnessFrom("127.0.0.1:18123", "tcp://x:1"); err == nil {
		t.Fatal("want error for a URL without a scheme")
	}
}
