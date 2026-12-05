package mqtt

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/eclipse/paho.golang/paho"
	"github.com/xdg-go/scram"
)

// EnhancedAuthenticator runs MQTT 5.0 enhanced authentication (MQTT 5.0
// §4.12): a challenge and response carried by the CONNECT, AUTH and CONNACK
// packets, such as SCRAM. SCRAMSHA256 and SCRAMSHA512 implement it; pass one
// to WithEnhancedAuth.
//
// It needs MQTT 5.0: Connect refuses it with WithProtocolVersion(V311).
type EnhancedAuthenticator interface {
	// Method is the Authentication Method the CONNECT names, such as
	// "SCRAM-SHA-256".
	Method() string
	// Start begins the exchange of one connection attempt, and returns it
	// with the Authentication Data the CONNECT carries (nil for none). It is
	// called again on every reconnect.
	Start(ctx context.Context) (EnhancedAuthExchange, []byte, error)
}

// EnhancedAuthExchange is one connection attempt's enhanced authentication.
type EnhancedAuthExchange interface {
	// Continue answers the Authentication Data of an AUTH packet the broker
	// sent with reason 0x18, Continue authentication, with the data of the
	// client's next AUTH packet. An error abandons the attempt.
	Continue(challenge []byte) ([]byte, error)
	// Finish is given the Authentication Data of the successful CONNACK, nil
	// when it carried none. An error means the broker did not prove itself:
	// the connection is closed and not retried.
	Finish(final []byte) error
}

// WithEnhancedAuth authenticates with MQTT 5.0 enhanced authentication. The
// authenticator passed to Connect still applies: its user name and password
// are sent too, for a broker that asks for both.
func WithEnhancedAuth(a EnhancedAuthenticator) Option {
	return func(c *Client) {
		c.enhancedAuth = a
	}
}

// SCRAMSHA256 authenticates with SCRAM-SHA-256 (RFC 7677) as MQTT 5.0
// enhanced authentication. The client checks the broker's final message, so
// a broker that does not know the password cannot pass for one that does.
func SCRAMSHA256(username, password string) EnhancedAuthenticator {
	return newSCRAM("SCRAM-SHA-256", scram.SHA256, username, password, nil)
}

// SCRAMSHA512 authenticates with SCRAM-SHA-512 as MQTT 5.0 enhanced
// authentication; see SCRAMSHA256.
func SCRAMSHA512(username, password string) EnhancedAuthenticator {
	return newSCRAM("SCRAM-SHA-512", scram.SHA512, username, password, nil)
}

type scramAuthenticator struct {
	method string
	client *scram.Client
	err    error // a user name or password SASLprep refuses
}

// newSCRAM takes a nonce generator so a test can replay a published
// exchange; nil uses a random nonce.
func newSCRAM(method string, hash scram.HashGeneratorFcn, username, password string, nonce scram.NonceGeneratorFcn) *scramAuthenticator {
	client, err := hash.NewClient(username, password, "")
	if err != nil {
		return &scramAuthenticator{method: method, err: fmt.Errorf("mqtt: %s: %w", method, err)}
	}
	if nonce != nil {
		client = client.WithNonceGenerator(nonce)
	}
	return &scramAuthenticator{method: method, client: client}
}

func (s *scramAuthenticator) Method() string { return s.method }

func (s *scramAuthenticator) Start(context.Context) (EnhancedAuthExchange, []byte, error) {
	if s.err != nil {
		return nil, nil, s.err
	}
	conversation := s.client.NewConversation()
	first, err := conversation.Step("")
	if err != nil {
		return nil, nil, fmt.Errorf("mqtt: %s: %w", s.method, err)
	}
	return &scramExchange{method: s.method, conversation: conversation}, []byte(first), nil
}

// String names the method and hides the credentials.
func (s *scramAuthenticator) String() string { return "mqtt." + s.method + "{[redacted]}" }

type scramExchange struct {
	method       string
	conversation *scram.ClientConversation
}

func (e *scramExchange) Continue(challenge []byte) ([]byte, error) {
	final, err := e.conversation.Step(string(challenge))
	if err != nil {
		return nil, fmt.Errorf("mqtt: %s: %w", e.method, err)
	}
	return []byte(final), nil
}

func (e *scramExchange) Finish(final []byte) error {
	if final == nil {
		return fmt.Errorf("mqtt: %s: the broker sent no final message, so it did not prove it knows the password", e.method)
	}
	if _, err := e.conversation.Step(string(final)); err != nil {
		return fmt.Errorf("mqtt: %s: the broker's final message does not verify: %w", e.method, err)
	}
	if !e.conversation.Valid() {
		return fmt.Errorf("mqtt: %s: the broker's final message does not verify", e.method)
	}
	return nil
}

// errEnhancedAuthNeedsV5 is returned by Connect for WithEnhancedAuth with V311.
var errEnhancedAuthNeedsV5 = errors.New("mqtt: enhanced authentication needs MQTT 5.0; it does not exist in 3.1.1")

// enhancedAuth drives an EnhancedAuthenticator from paho: it is the
// paho.Auther, and it holds the exchange of the current connection attempt,
// which buildPahoConnectPacket starts.
type enhancedAuth struct {
	authenticator EnhancedAuthenticator
	attempts      *lastAttempt

	mu       sync.Mutex
	exchange EnhancedAuthExchange
}

// start begins a connection attempt's exchange and fills the CONNECT.
func (a *enhancedAuth) start(ctx context.Context, connect *paho.Connect) error {
	exchange, data, err := a.authenticator.Start(ctx)
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.exchange = exchange
	a.mu.Unlock()
	if connect.Properties == nil {
		connect.Properties = &paho.ConnectProperties{}
	}
	connect.Properties.AuthMethod = a.authenticator.Method()
	connect.Properties.AuthData = data
	return nil
}

func (a *enhancedAuth) current() EnhancedAuthExchange {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.exchange
}

// Authenticate answers the broker's AUTH. paho writes whatever it returns, so
// a failure answers with no data, which the broker refuses, and the reason is
// kept for Connect's error.
func (a *enhancedAuth) Authenticate(in *paho.Auth) *paho.Auth {
	out := &paho.Auth{
		ReasonCode: 0x18, // Continue authentication
		Properties: &paho.AuthProperties{AuthMethod: a.authenticator.Method()},
	}
	exchange := a.current()
	if exchange == nil {
		a.attempts.record(errors.New("mqtt: the broker sent AUTH before an exchange started"))
		return out
	}
	var challenge []byte
	if in.Properties != nil {
		challenge = in.Properties.AuthData
	}
	data, err := exchange.Continue(challenge)
	if err != nil {
		a.attempts.record(err)
		return out
	}
	out.Properties.AuthData = data
	return out
}

// Authenticated is paho's notice of success; finish, which reads the
// CONNACK's data, does the checking.
func (a *enhancedAuth) Authenticated() {}

// finish checks the CONNACK of a successful attempt.
func (a *enhancedAuth) finish(connack *paho.Connack) error {
	exchange := a.current()
	if exchange == nil {
		return errors.New("mqtt: connected without an enhanced authentication exchange")
	}
	var final []byte
	if connack != nil && connack.Properties != nil {
		final = connack.Properties.AuthData
	}
	return exchange.Finish(final)
}
