package mqtt

import (
	"log/slog"
	"sync"
)

// subscriberQueueSize is how many messages one subscription may have waiting
// for its callback. See subscriber for what happens past it.
const subscriberQueueSize = 256

// subscriber delivers messages to one subscription's callback.
//
// Delivery is ordered per subscription: one worker goroutine runs the callback
// for one message at a time, in arrival order, so a handler never races
// itself and messages on one topic are never reordered. Subscriptions are
// independent of each other: a callback that blocks stalls only its own
// queue, never another subscription and never the connection's receive path.
//
// The queue is bounded at subscriberQueueSize. When a callback cannot keep up
// and the queue is full, the oldest waiting message is dropped and the new one
// is kept (logged at Warn), because the newest command or state is the one
// that still matters. A message the callback is already running is never
// dropped. The worker exists only while there is something to deliver.
//
// An inline subscriber has no queue and drops nothing: its callback runs where
// the message is received. Discovery uses it, as the broker sends a retained
// config only once.
type subscriber struct {
	cb     MessageCallback
	inline bool

	mu      sync.Mutex
	queue   []Message
	running bool
	closed  bool
	dropped uint64
}

// deliver runs an inline callback for m now, and queues m for any other.
func (s *subscriber) deliver(m Message, log *slog.Logger) {
	if !s.inline {
		s.enqueue(m, log)
		return
	}
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if !closed {
		s.call(m, log)
	}
}

func (s *subscriber) call(m Message, log *slog.Logger) {
	if err := s.cb(m); err != nil {
		log.Error("mqtt: subscription callback failed", "topic", m.Topic, "error", err)
	}
}

// enqueue schedules m for delivery without ever blocking the caller.
func (s *subscriber) enqueue(m Message, log *slog.Logger) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	if len(s.queue) >= subscriberQueueSize {
		s.queue[0] = Message{}
		s.queue = s.queue[1:]
		s.dropped++
		log.Warn("mqtt: subscription callback too slow, dropped the oldest queued message",
			"topic", m.Topic, "queue", subscriberQueueSize, "dropped_total", s.dropped)
	}
	s.queue = append(s.queue, m)
	start := !s.running
	s.running = true
	s.mu.Unlock()
	if start {
		go s.run(log)
	}
}

func (s *subscriber) run(log *slog.Logger) {
	for {
		s.mu.Lock()
		if s.closed || len(s.queue) == 0 {
			s.running = false
			s.mu.Unlock()
			return
		}
		m := s.queue[0]
		s.queue[0] = Message{}
		s.queue = s.queue[1:]
		s.mu.Unlock()
		s.call(m, log)
	}
}

// close discards what is still queued; the callback already running finishes.
func (s *subscriber) close() {
	s.mu.Lock()
	s.closed = true
	s.queue = nil
	s.mu.Unlock()
}
