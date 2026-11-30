// Command docs fetches every page the committed documentation site (docs/, which
// `go generate ./...` writes) links to elsewhere. It needs the network, which is
// why generating does not do it. Run it from the repository root.
package main

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/taumatix/homeassistant-go/internal/docsite"
)

func main() {
	links, err := docsite.ExternalLinks(docsite.Directory)
	if err != nil {
		log.Fatalf("Failed to read the site: %v", err)
	}
	if len(links) == 0 {
		log.Fatalf("No links under %s: run from the repository root, after go generate", docsite.Directory)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := docsite.CheckLinks(ctx, &http.Client{Timeout: 30 * time.Second}, links); err != nil {
		log.Fatalf("Broken links:\n%v", err)
	}
	log.Printf("%d external links checked", len(links))
}
