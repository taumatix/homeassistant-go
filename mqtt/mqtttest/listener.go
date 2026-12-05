package mqtttest

import (
	"crypto/tls"
	"log/slog"
	"net"
	"sync"

	"github.com/mochi-mqtt/server/v2/listeners"
)

// trackedListener is a TCP listener that knows which connections are still being
// established, so shutdown can wait for them. mochi's own TCP listener starts each
// EstablishConnection in a goroutine nothing waits for, and Server.Close racing one of
// those is a data race under `go test -race`.
type trackedListener struct {
	id, address string
	// tlsConfig, when set, makes every accepted connection a *tls.Conn.
	tlsConfig *tls.Config

	listen   net.Listener
	accepted sync.WaitGroup
	loopDone chan struct{}
	mu       sync.Mutex
	closed   bool
}

func newTrackedListener(id, address string, tlsConfig *tls.Config) *trackedListener {
	return &trackedListener{id: id, address: address, tlsConfig: tlsConfig, loopDone: make(chan struct{})}
}

func (l *trackedListener) Init(*slog.Logger) (err error) {
	l.listen, err = net.Listen("tcp", l.address)
	if err == nil && l.tlsConfig != nil {
		l.listen = tls.NewListener(l.listen, l.tlsConfig)
	}
	return err
}

func (l *trackedListener) Serve(establish listeners.EstablishFn) {
	defer close(l.loopDone)
	for {
		conn, err := l.listen.Accept()
		if err != nil {
			return
		}
		l.accepted.Add(1)
		go func() {
			defer l.accepted.Done()
			_ = establish(l.id, conn)
		}()
	}
}

func (l *trackedListener) ID() string       { return l.id }
func (l *trackedListener) Address() string  { return l.address }
func (l *trackedListener) Protocol() string { return "tcp" }

// Close stops accepting, closes the clients, then waits for every in-flight
// EstablishConnection before returning.
func (l *trackedListener) Close(closeClients listeners.CloseFn) {
	l.mu.Lock()
	first := !l.closed
	l.closed = true
	l.mu.Unlock()
	if first {
		_ = l.listen.Close()
		<-l.loopDone
		closeClients(l.id)
	}
	l.accepted.Wait()
}
