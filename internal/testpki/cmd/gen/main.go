// Command gen writes a test PKI for the Mosquitto image of `make integration`:
//
//	go run ./internal/testpki/cmd/gen -out internal/test/testdata/mosquitto/certs
//
// The keys protect nothing outside the test broker. Run it again when the
// certificates near the end of their validity, then rebuild the image.
package main

import (
	"flag"
	"log"
	"os"
	"time"

	"github.com/taumatix/homeassistant-go/internal/testpki"
)

func main() {
	out := flag.String("out", "", "directory to write the certificates and keys into")
	years := flag.Int("years", 20, "validity, in years")
	flag.Parse()
	if *out == "" {
		log.Fatal("gen: -out is required")
	}
	p, err := testpki.Generate(time.Duration(*years) * 365 * 24 * time.Hour)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	if err := p.WriteFiles(*out); err != nil {
		log.Fatal(err)
	}
}
