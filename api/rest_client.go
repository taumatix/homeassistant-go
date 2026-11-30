package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// StatusError is returned by every REST method when Home Assistant answers
// with a non-2xx status. Match it with errors.As:
//
//	var status *api.StatusError
//	if errors.As(err, &status) && status.Code == http.StatusNotFound { ... }
type StatusError struct {
	// Code is the HTTP status code.
	Code int
	// Body is the start of the response body (at most 4 KiB), which Home
	// Assistant fills with the reason for the refusal.
	Body string
}

func (e *StatusError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("homeassistant: unexpected status code %d", e.Code)
	}
	return fmt.Sprintf("homeassistant: unexpected status code %d: %s", e.Code, e.Body)
}

// maxErrorBody bounds how much of a failed response a StatusError keeps.
const maxErrorBody = 4 << 10

// getJSON performs a GET request and decodes the JSON response into T.
func getJSON[T any](ctx context.Context, c *Client, path string) (T, error) {
	var result T
	body, _, err := c.do(ctx, http.MethodGet, path, nil, nil)
	if err != nil {
		return result, err
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return result, err
	}
	return result, nil
}

// getText performs a GET request and returns the plain-text response.
func getText(ctx context.Context, c *Client, path string) (string, error) {
	body, _, err := c.do(ctx, http.MethodGet, path, nil, nil)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// deleteResource performs a DELETE request.
func deleteResource(ctx context.Context, c *Client, path string) error {
	_, _, err := c.do(ctx, http.MethodDelete, path, nil, nil)
	return err
}

// sendJSON performs a request with a JSON body (when in is not nil) and
// decodes a JSON response into T.
func sendJSON[T any](ctx context.Context, c *Client, method, path string, query url.Values, in any) (T, error) {
	var result T
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return result, err
		}
	}
	out, _, err := c.do(ctx, method, path, query, body)
	if err != nil {
		return result, err
	}
	if err := json.Unmarshal(out, &result); err != nil {
		return result, err
	}
	return result, nil
}

// closeBody closes an HTTP response body, surfacing a close error through err
// when the caller has not already produced one of its own. It must be
// deferred after the response's error has been checked (resp is non-nil).
func closeBody(resp *http.Response, err *error) {
	if cerr := resp.Body.Close(); cerr != nil && *err == nil {
		*err = cerr
	}
}

// do sends one request bound to ctx and returns the body and headers of a 2xx
// response. A non-2xx answer becomes a *StatusError. A non-nil body is sent
// as application/json.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, body []byte) (out []byte, header http.Header, err error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return nil, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if query != nil {
		req.URL.RawQuery = query.Encode()
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer closeBody(resp, &err)
	if resp.StatusCode/100 != 2 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return nil, nil, &StatusError{Code: resp.StatusCode, Body: string(bytes.TrimSpace(detail))}
	}
	out, err = io.ReadAll(resp.Body)
	return out, resp.Header, err
}
