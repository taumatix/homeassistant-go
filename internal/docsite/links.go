package docsite

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

var anchorTarget = regexp.MustCompile(`<a\s[^>]*href="([^"]+)"`)

// ExternalLinks are the pages elsewhere that the built site at out links to.
func ExternalLinks(out string) ([]string, error) {
	found := map[string]bool{}
	err := filepath.WalkDir(out, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(file, ".html") {
			return err
		}
		content, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		for _, match := range anchorTarget.FindAllStringSubmatch(string(content), -1) {
			if target := html.UnescapeString(match[1]); strings.HasPrefix(target, "https://") {
				found[target] = true
			}
		}
		return nil
	})
	links := []string{}
	for link := range found {
		links = append(links, link)
	}
	slices.Sort(links)
	return links, err
}

// unchecked are hosts a link check cannot judge: both limit automated requests,
// and every URL on them is built from the module path.
var unchecked = []string{"pkg.go.dev", "github.com"}

// CheckLinks fetches every link and reports each one which does not lead where
// it says: a failure status, a redirect to another page, or a fragment the page
// does not have.
func CheckLinks(ctx context.Context, client *http.Client, links []string) error {
	var (
		mutex    sync.Mutex
		failures []error
		group    sync.WaitGroup
	)
	slots := make(chan struct{}, 6)
	for _, link := range links {
		parsed, err := url.Parse(link)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if slices.Contains(unchecked, parsed.Host) {
			continue
		}
		group.Add(1)
		go func() {
			defer group.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			if err := checkLink(ctx, client, parsed); err != nil {
				mutex.Lock()
				defer mutex.Unlock()
				failures = append(failures, fmt.Errorf("%s: %w", link, err))
			}
		}()
	}
	group.Wait()
	slices.SortFunc(failures, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return errors.Join(failures...)
}

func checkLink(ctx context.Context, client *http.Client, link *url.URL) error {
	var err error
	// One retry: a single failed request says little about a link.
	for attempt := range 2 {
		if attempt > 0 {
			time.Sleep(2 * time.Second)
		}
		if err = fetch(ctx, client, link); err == nil {
			return nil
		}
	}
	return err
}

func fetch(ctx context.Context, client *http.Client, link *url.URL) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, link.String(), nil)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", "docs-link-check")
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", response.StatusCode)
	}
	// A moved page often answers 200 somewhere unrelated, so a link must name
	// where it ends up.
	if final := response.Request.URL; final.Host != link.Host || strings.Trim(final.Path, "/") != strings.Trim(link.Path, "/") {
		return fmt.Errorf("redirects to %s", final)
	}
	if link.Fragment == "" {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return err
	}
	if !regexp.MustCompile(`\s(?:id|name)=["']?` + regexp.QuoteMeta(link.Fragment) + `["'\s>]`).Match(body) {
		return fmt.Errorf("the page has no #%s", link.Fragment)
	}
	return nil
}
