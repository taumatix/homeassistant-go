// Command docs builds the documentation site. Run it from the repository root.
// With -check-links it also fetches every page the site links to elsewhere.
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"time"

	"github.com/taumatix/homeassistant-go/internal/docsite"
)

func main() {
	out := flag.String("out", "_site", "directory to build the site into; it is emptied first")
	check := flag.Bool("check-links", false, "fetch every external link of the built site")
	flag.Parse()
	if err := docsite.Build(".", *out); err != nil {
		log.Fatalf("Failed to build the site: %v", err)
	}
	if !*check {
		return
	}
	links, err := docsite.ExternalLinks(*out)
	if err != nil {
		log.Fatalf("Failed to read the built site: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := docsite.CheckLinks(ctx, &http.Client{Timeout: 30 * time.Second}, links); err != nil {
		log.Fatalf("Broken links:\n%v", err)
	}
	log.Printf("%d external links checked", len(links))
}
