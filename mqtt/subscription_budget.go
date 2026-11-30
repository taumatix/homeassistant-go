package mqtt

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

// The per-session ceiling on QoS>0 MQTT subscriptions, and why it exists.
//
// A NATS session reserves max_ack_pending slots for each QoS>0 subscription --
// 1024 by default -- and the total across one session cannot exceed 65535. That
// leaves room for 63 plain subscriptions, or 31 if they all end in '#':
//
//	https://docs.nats.io/learn/mqtt/qos-sessions-and-retained#how-many-messages-can-be-in-flight
//
// Subscription 64 is not queued or degraded, it is refused, and the refusal is
// invisible from both ends: the server returns 0x80 in the SUBACK, which paho
// (and therefore Home Assistant) does not surface, and its error path does not
// log. The entity is announced, appears in Home Assistant, reports `available`
// off its availability topic -- and never receives a single state message.
//
// This is not a NATS defect; it is documented and configurable. The broker-side
// remedy is to lower max_ack_pending in the mqtt block, which raises the count
// proportionally (65535/256 = 255 subscriptions). The publisher-side remedy is
// to announce entities with qos 0, which reserves nothing at all.
//
// Measured on a live NATS 2.14.6 on 2026-09-14: a client subscribing to 159
// topics individually received messages on exactly the first 63 and nothing on
// the remaining 96. Two clients connected at once each got their own 63, so the
// budget is per session -- and Home Assistant runs ONE session for every
// integration it has. One publisher announcing 156 entities at qos 1 does not
// merely break itself, it exhausts the budget for every other publisher on the
// broker.
const (
	// SubscriptionLimit is how many QoS>0 subscriptions one session holds at
	// NATS's stock max_ack_pending of 1024.
	SubscriptionLimit = 63

	// SubscriptionWarnThreshold is where WatchSubscriptionBudget starts warning.
	// Below the limit, because the count it can see is a lower bound: it counts
	// only what discovery configs declare, and Home Assistant subscribes to
	// things no config mentions.
	SubscriptionWarnThreshold = 55

	// wildcardCost is what a filter ending in '#' reserves. NATS creates two
	// internal subscriptions for one, which is why the documented capacity
	// halves to 31 when every filter ends in '#'.
	wildcardCost = 2
)

// SubscriptionBudgetReport is what the broker is being asked to hold.
type SubscriptionBudgetReport struct {
	// Reserved is the number of subscription slots the discovery configs seen
	// so far ask Home Assistant to reserve, counting a trailing-'#' filter
	// twice. A lower bound on the true figure, never an upper one.
	Reserved int
	// Limit is the ceiling Reserved is heading for.
	Limit int
	// ConfigTopic is the discovery config that pushed the count up.
	ConfigTopic string
	// Topics is every distinct topic counted, sorted, for a caller that wants
	// to say which entities are at risk rather than just how many.
	Topics []string
}

// Exceeded reports whether the limit has already been passed, at which point
// some entity somewhere is silently receiving nothing.
func (r SubscriptionBudgetReport) Exceeded() bool { return r.Reserved > r.Limit }

func (r SubscriptionBudgetReport) String() string {
	if r.Exceeded() {
		return fmt.Sprintf("MQTT discovery asks for %d QoS>0 subscriptions, over this broker's limit of %d: "+
			"subscriptions past the limit are refused with SUBACK 0x80 and their entities will never receive "+
			"state. Announce entities with qos 0, or raise mqtt.max_ack_pending on the broker. "+
			"See https://docs.nats.io/learn/mqtt/qos-sessions-and-retained#how-many-messages-can-be-in-flight",
			r.Reserved, r.Limit)
	}
	return fmt.Sprintf("MQTT discovery asks for %d QoS>0 subscriptions, approaching this broker's limit of %d; "+
		"past it, subscriptions are refused silently. Announce entities with qos 0, or raise "+
		"mqtt.max_ack_pending on the broker. "+
		"See https://docs.nats.io/learn/mqtt/qos-sessions-and-retained#how-many-messages-can-be-in-flight",
		r.Reserved, r.Limit)
}

// WatchSubscriptionBudgetOptions configures WatchSubscriptionBudget.
type WatchSubscriptionBudgetOptions struct {
	// DiscoveryPrefix is the root to watch. Empty means the client's own.
	DiscoveryPrefix string
	// Limit overrides SubscriptionLimit, for a broker whose max_ack_pending is
	// not the default.
	Limit int
	// WarnThreshold overrides SubscriptionWarnThreshold.
	WarnThreshold int
	// Warn is called the first time the count reaches the threshold and on
	// every increase after that. Never called twice for the same count, so it
	// is safe to log at warn level. Must not block: it runs on the MQTT receive
	// goroutine.
	Warn func(SubscriptionBudgetReport)
}

// WatchSubscriptionBudget counts the QoS>0 subscriptions that Home Assistant
// discovery configs ask for, across every publisher on the broker, and warns
// before the session runs out of them.
//
// It watches the whole discovery prefix rather than only this client's own
// announcements deliberately. The budget is per Home Assistant session and is
// shared by every integration, so a publisher that counts only itself will
// report a comfortable 40 while being starved by a neighbour that announced 150.
//
// The count is a lower bound. It sees the topics a config names -- state,
// attribute and availability topics -- and cannot see subscriptions Home
// Assistant makes on its own account.
func (c *Client) WatchSubscriptionBudget(ctx context.Context, opts WatchSubscriptionBudgetOptions) (*Subscription, error) {
	prefix := strings.TrimSuffix(opts.DiscoveryPrefix, "/")
	if prefix == "" {
		prefix = c.settings.get().DiscoveryPrefix
	}
	if prefix == "" {
		return nil, fmt.Errorf("no discovery prefix to watch: set one on the client or in the options")
	}
	budget := newSubscriptionBudget(opts)
	return c.Subscribe(ctx, prefix+"/#", func(msg Message) error {
		budget.observe(msg.Topic, msg.Payload)
		return nil
	})
}

type subscriptionBudget struct {
	mu        sync.Mutex
	limit     int
	threshold int
	warn      func(SubscriptionBudgetReport)
	// configs maps a discovery config topic to the subscribe topics it declares
	// and what each reserves. Keyed by config topic so that a re-announcement
	// replaces rather than double-counts, and an empty payload -- how MQTT
	// discovery deletes an entity -- removes its claim.
	configs map[string]map[string]int
	// warnedAt is the highest count already reported, so a steady state is
	// silent and only growth speaks.
	warnedAt int
}

func newSubscriptionBudget(opts WatchSubscriptionBudgetOptions) *subscriptionBudget {
	limit := opts.Limit
	if limit <= 0 {
		limit = SubscriptionLimit
	}
	threshold := opts.WarnThreshold
	if threshold <= 0 {
		threshold = SubscriptionWarnThreshold
	}
	return &subscriptionBudget{
		limit:     limit,
		threshold: threshold,
		warn:      opts.Warn,
		configs:   map[string]map[string]int{},
	}
}

func (b *subscriptionBudget) observe(configTopic string, payload []byte) {
	if !strings.HasSuffix(configTopic, "/config") {
		return
	}

	b.mu.Lock()
	if len(payload) == 0 {
		// An empty retained payload is how discovery removes an entity, so its
		// claim on the budget goes with it.
		delete(b.configs, configTopic)
	} else {
		topics, ok := subscribeTopics(payload)
		if !ok {
			b.mu.Unlock()
			return
		}
		if len(topics) == 0 {
			delete(b.configs, configTopic)
		} else {
			b.configs[configTopic] = topics
		}
	}

	reserved, topics := b.totalLocked()
	report := SubscriptionBudgetReport{
		Reserved: reserved, Limit: b.limit, ConfigTopic: configTopic, Topics: topics,
	}
	shouldWarn := b.warn != nil && reserved >= b.threshold && reserved > b.warnedAt
	if shouldWarn {
		b.warnedAt = reserved
	}
	b.mu.Unlock()

	if shouldWarn {
		b.warn(report)
	}
}

// totalLocked sums the distinct topics across every config. Distinct, because
// Home Assistant subscribes once per topic however many entities name it --
// which is why one shared availability topic across 156 entities costs 1.
func (b *subscriptionBudget) totalLocked() (int, []string) {
	weights := map[string]int{}
	for _, topics := range b.configs {
		for topic, cost := range topics {
			if cost > weights[topic] {
				weights[topic] = cost
			}
		}
	}
	total := 0
	names := make([]string, 0, len(weights))
	for topic, cost := range weights {
		total += cost
		names = append(names, topic)
	}
	sortStrings(names)
	return total, names
}

// subscribeTopics pulls the topics a discovery config asks Home Assistant to
// SUBSCRIBE to, and what each reserves. Returns false for a payload that is not
// a discovery config at all.
//
// Only subscribe-side topics count. A command topic is one Home Assistant
// publishes on, and publishing reserves nothing -- which is also why a control
// may keep qos 1 without spending budget.
func subscribeTopics(payload []byte) (map[string]int, bool) {
	var config map[string]any
	if err := json.Unmarshal(payload, &config); err != nil {
		return nil, false
	}
	qos, _ := config["qos"].(float64)
	if qos < 1 {
		// QoS 0 reserves nothing: no JetStream consumer is created for it.
		return map[string]int{}, true
	}

	topics := map[string]int{}
	add := func(v any) {
		topic, ok := v.(string)
		if !ok || topic == "" {
			return
		}
		cost := 1
		if strings.HasSuffix(topic, "#") {
			cost = wildcardCost
		}
		topics[topic] = cost
	}

	for key, value := range config {
		// Every platform's subscribe-side topic ends in "state_topic"
		// (state_topic, mode_state_topic, temperature_state_topic, ...), plus
		// the two that are named outright.
		if strings.HasSuffix(key, "state_topic") ||
			key == "json_attributes_topic" ||
			key == "availability_topic" {
			add(value)
		}
	}
	// The list form of availability, which carries one topic per entry.
	if list, ok := config["availability"].([]any); ok {
		for _, entry := range list {
			if item, ok := entry.(map[string]any); ok {
				add(item["topic"])
			}
		}
	}
	return topics, true
}

// sortStrings keeps the report stable without pulling sort into the hot path's
// import list for one call.
func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
