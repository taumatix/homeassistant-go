package api

import (
	"context"
	"fmt"
	"time"

	ha "github.com/taumatix/homeassistant-go"
)

const (
	resubscribeMinDelay = time.Second
	resubscribeMaxDelay = 30 * time.Second
	resubscribeTimeout  = 30 * time.Second
)

// entityWatch is one entity subscription, kept so it can be made again on a new
// connection. conn and subscription are guarded by Client.watchM.
type entityWatch struct {
	callback     WSEventCallback
	conn         *WSConn
	subscription *WSSubscription
}

func (w *entityWatch) lost() bool {
	select {
	case <-w.conn.Done():
		return true
	default:
		return false
	}
}

// watchStateChanges subscribes callback to state_changed on the shared
// connection and keeps it subscribed across reconnections until it is
// unsubscribed or the client is closed.
func (c *Client) watchStateChanges(ctx context.Context, callback WSEventCallback) (ha.Unsubscribe, error) {
	ws, err := c.sharedWS(ctx)
	if err != nil {
		return nil, err
	}
	subscription, err := ws.SubscribeEvents(ctx, "state_changed", callback)
	if err != nil {
		return nil, err
	}
	w := &entityWatch{callback: callback, conn: ws, subscription: subscription}
	c.register(w, ws)
	if w.lost() {
		c.restore()
	}

	return func(ctx context.Context) error {
		c.watchM.Lock()
		_, active := c.watches[w]
		delete(c.watches, w)
		conn, subscription, lost := w.conn, w.subscription, w.lost()
		c.watchM.Unlock()
		if !active || lost {
			return nil
		}
		return conn.UnsubscribeEvents(ctx, subscription)
	}, nil
}

// register records a new subscription as living on ws. If ws has already ended and connectionEnded
// has already counted its subscriptions, it counted none of this one (the first change on a
// connection can cut it before Subscribe gets here), so the gap is reported here instead.
func (c *Client) register(w *entityWatch, ws *WSConn) {
	c.watchM.Lock()
	if c.watches == nil {
		c.watches = map[*entityWatch]struct{}{}
	}
	c.watches[w] = struct{}{}
	missed := ws.endCounted
	c.watchM.Unlock()
	if missed {
		c.reportGap(1)
	}
}

// connectionEnded is run once for each shared connection, when it terminates.
func (c *Client) connectionEnded(ws *WSConn) {
	<-ws.Done()
	c.watchM.Lock()
	ws.endCounted = true
	affected := 0
	for w := range c.watches {
		if w.conn == ws {
			affected++
		}
	}
	c.watchM.Unlock()
	if affected == 0 {
		return
	}
	c.reportGap(affected)
	c.restore()
}

// reportGap tells WithOnError that n subscriptions lost their connection.
func (c *Client) reportGap(n int) {
	if c.onError != nil {
		go c.onError(fmt.Errorf("websocket connection lost; resubscribing %d entity subscriptions, changes in between are not delivered", n))
	}
}

// adopt records that w now lives on ws, unless w was unsubscribed meanwhile, and says whether it did.
// If ws has already ended and connectionEnded has already counted its subscriptions, it counted
// none of this one, so the gap is reported here instead.
func (c *Client) adopt(w *entityWatch, ws *WSConn, subscription *WSSubscription) bool {
	c.watchM.Lock()
	_, active := c.watches[w]
	missed := false
	if active {
		w.conn, w.subscription = ws, subscription
		missed = ws.endCounted
	}
	c.watchM.Unlock()
	if missed {
		c.reportGap(1)
	}
	return active
}

// restore starts the goroutine that resubscribes lost watches, unless it runs.
func (c *Client) restore() {
	c.watchM.Lock()
	defer c.watchM.Unlock()
	if c.restoring {
		return
	}
	c.restoring = true
	go c.restoreLoop()
}

func (c *Client) restoreLoop() {
	delay := resubscribeMinDelay
	for {
		lost, closed := c.lostWatches()
		if len(lost) == 0 {
			return
		}
		if err := c.resubscribe(lost); err == nil {
			delay = resubscribeMinDelay
			continue
		}
		select {
		case <-closed:
		case <-time.After(delay):
		}
		delay = min(delay*2, resubscribeMaxDelay)
	}
}

// lostWatches returns the watches whose connection has ended, and a channel
// closed by Close. With none it records that the restore loop has stopped.
func (c *Client) lostWatches() ([]*entityWatch, <-chan struct{}) {
	c.watchM.Lock()
	defer c.watchM.Unlock()
	var lost []*entityWatch
	for w := range c.watches {
		if w.lost() {
			lost = append(lost, w)
		}
	}
	if len(lost) == 0 {
		c.restoring = false
		return nil, nil
	}
	if c.closed == nil {
		c.closed = make(chan struct{})
	}
	return lost, c.closed
}

// resubscribe never holds watchM across the network: event callbacks run on the
// goroutine that reads the results, and one may unsubscribe.
func (c *Client) resubscribe(lost []*entityWatch) error {
	ctx, cancel := context.WithTimeout(context.Background(), resubscribeTimeout)
	defer cancel()
	for _, w := range lost {
		ws, err := c.reconnectFor(ctx, w)
		if err != nil || ws == nil {
			return err
		}
		subscription, err := ws.SubscribeEvents(ctx, "state_changed", w.callback)
		if err != nil {
			return err
		}
		if !c.adopt(w, ws, subscription) {
			if err := ws.UnsubscribeEvents(ctx, subscription); err != nil {
				return err
			}
		}
	}
	return nil
}

// reconnectFor returns the shared connection for w, or nil if w has since been
// removed. The check holds wsM so that Close cannot be followed by a new dial.
func (c *Client) reconnectFor(ctx context.Context, w *entityWatch) (*WSConn, error) {
	c.wsM.Lock()
	defer c.wsM.Unlock()
	c.watchM.Lock()
	_, active := c.watches[w]
	c.watchM.Unlock()
	if !active {
		return nil, nil
	}
	return c.sharedWSLocked(ctx)
}

// forgetWatches ends every entity subscription. Callers hold wsM.
func (c *Client) forgetWatches() {
	c.watchM.Lock()
	defer c.watchM.Unlock()
	clear(c.watches)
	if c.closed != nil {
		close(c.closed)
		c.closed = nil
	}
}
