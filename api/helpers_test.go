package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type RoundTripperFunc func(req *http.Request) (*http.Response, error)

func (f RoundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// testApiCallAnswerIsComplete calls fn with a client whose transport captures
// the raw response body, then asserts that re-marshaling the parsed result
// produces the exact same JSON. This proves the Go types cover every field the
// API returns.
func testApiCallAnswerIsComplete(t *testing.T, fn func(c *Client) (any, error), options ...ClientOption) {
	t.Helper()

	responseBody := []byte{}

	transport := RoundTripperFunc(func(req *http.Request) (*http.Response, error) {
		resp, err := http.DefaultTransport.RoundTrip(req)
		if resp != nil && resp.Body != nil {
			defer func() { assert.NoError(t, resp.Body.Close()) }()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				return nil, err
			}
			responseBody = body
			resp.Body = io.NopCloser(bytes.NewReader(body))
		}

		return resp, err
	})
	options = append([]ClientOption{WithTransport(transport)}, options...)

	c := NewClient(options...)
	result, err := fn(c)
	require.NoError(t, err)

	encodedResponseBody, err := json.Marshal(result)
	require.NoError(t, err)
	assert.JSONEq(t, string(responseBody), string(encodedResponseBody))
}
