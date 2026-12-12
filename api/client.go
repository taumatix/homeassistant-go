package api

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"
)

// authTransport adds the bearer token to every request.
type authTransport struct {
	AuthToken string
	Transport http.RoundTripper
}

func (t *authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req.Header.Set("Authorization", "Bearer "+t.AuthToken)
	if t.Transport == nil {
		return http.DefaultTransport.RoundTrip(req)
	}
	return t.Transport.RoundTrip(req)
}

// Client talks to Home Assistant over its HTTP APIs: REST for reads and
// service calls, WebSocket for real-time event subscriptions. For the MQTT
// transport (acting as a device or controlling MQTT-discovered entities), see
// package mqtt.
type Client struct {
	client    *http.Client
	baseURL   string
	authToken string
	onError   func(error)

	// keepAliveInterval and keepAliveTimeout drive the WebSocket ping; an interval of zero sends none.
	keepAliveInterval, keepAliveTimeout time.Duration

	wsM sync.Mutex
	ws  *WSConn

	watchM    sync.Mutex
	watches   map[*entityWatch]struct{}
	restoring bool
	closed    chan struct{} // closed by Close to wake the restore loop
}

// sharedWS returns the WebSocket connection shared by the high-level entity
// subscriptions, dialing it on first use or again after it terminated.
func (c *Client) sharedWS(ctx context.Context) (*WSConn, error) {
	c.wsM.Lock()
	defer c.wsM.Unlock()
	return c.sharedWSLocked(ctx)
}

func (c *Client) sharedWSLocked(ctx context.Context) (*WSConn, error) {
	if c.ws != nil {
		select {
		case <-c.ws.Done():
			c.ws = nil
		default:
			return c.ws, nil
		}
	}
	ws, err := c.ConnectWebSocket(ctx)
	if err != nil {
		return nil, err
	}
	c.ws = ws
	go c.connectionEnded(ws)
	return ws, nil
}

// Close terminates the shared WebSocket connection, if any. Active entity
// subscriptions end and are not made again.
func (c *Client) Close() error {
	c.wsM.Lock()
	defer c.wsM.Unlock()
	c.forgetWatches()
	if c.ws == nil {
		return nil
	}
	err := c.ws.Close()
	c.ws = nil
	return err
}

type ClientOption func(*Client)

func WithAuthToken(authToken string) ClientOption {
	return func(c *Client) {
		if c.client == nil {
			c.client = c.httpClient()
		}
		c.authToken = authToken
		c.client.Transport = &authTransport{AuthToken: authToken, Transport: c.client.Transport}
	}
}

// WithOnError registers a callback for failures that have no caller to return
// to: a state change an entity subscription cannot deliver, because its
// attributes do not decode. Without it such a change is dropped in silence. The
// callback runs on its own goroutine.
func WithOnError(fn func(error)) ClientOption {
	return func(c *Client) {
		c.onError = fn
	}
}

// WithWebSocketKeepAlive sets how often a WebSocket connection pings Home Assistant and how long it
// waits for the answer before closing the connection. A connection whose network path has been
// dropped without a close (a NAT timeout, say) otherwise stays open and silent for ever; closing it
// ends Done and lets a Client restore its entity watches. The default is a ping every 30 seconds
// with 10 seconds to answer; an interval of zero turns it off.
func WithWebSocketKeepAlive(interval, timeout time.Duration) ClientOption {
	return func(c *Client) {
		c.keepAliveInterval, c.keepAliveTimeout = interval, timeout
	}
}

func WithBaseURL(baseURL string) ClientOption {
	return func(c *Client) {
		c.baseURL = strings.TrimSuffix(baseURL, "/")
	}
}

func WithTransport(transport http.RoundTripper) ClientOption {
	return func(c *Client) {
		if c.client == nil {
			c.client = c.httpClient()
		}
		c.client.Transport = transport
	}
}

func WithClient(client *http.Client) ClientOption {
	return func(c *Client) {
		c.client = client
	}
}

func (c *Client) httpClient() *http.Client {
	if c.client == nil {
		client := *http.DefaultClient
		return &client
	}
	return c.client
}

func NewClient(options ...ClientOption) *Client {
	c := &Client{keepAliveInterval: defaultKeepAliveInterval, keepAliveTimeout: defaultKeepAliveTimeout}
	// Always start with the default client
	c.client = c.httpClient()
	for _, option := range options {
		option(c)
	}
	return c
}
