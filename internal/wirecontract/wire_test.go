// Package wirecontract_test records what every generated entity method puts on
// the wire, over a real MQTT broker and an HTTP fake, and compares it with
// testdata/<domain>.json. Methods are found by reflection, so a new domain only
// needs an entry in adapters_test.go.
package wirecontract_test

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/taumatix/homeassistant-go/api/apitest"
	"github.com/taumatix/homeassistant-go/mqtt"
	"github.com/taumatix/homeassistant-go/mqtt/mqtttest"
)

var (
	update = flag.Bool("update", false, "rewrite the recorded wire contract")
	actual = flag.String("actual", "", "also write what was observed into this directory, to compare with testdata")
)

// quiet is how long the observer must see nothing before an exchange is over.
const quiet = 60 * time.Millisecond

type record struct {
	Discovery        json.RawMessage     `json:"discovery"`
	DiscoveryAllSet  json.RawMessage     `json:"discoveryAllOptionsSet"`
	DeviceStartup    []string            `json:"deviceStartup"`
	DeviceCommands   []string            `json:"deviceCommands"`
	DeviceReports    map[string][]string `json:"deviceReports"`
	DeviceDelete     []string            `json:"deviceDelete"`
	ControllerCalls  map[string][]string `json:"controllerCalls"`
	ControllerStates []string            `json:"controllerStates"`
	HTTPCalls        map[string][]string `json:"httpCalls"`
	HTTPState        json.RawMessage     `json:"httpState"`
}

// observer records every message the broker routes, in arrival order.
type observer struct {
	mu   sync.Mutex
	log  []string
	last time.Time
}

func (o *observer) add(line string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.log = append(o.log, line)
	o.last = time.Now()
}

// drain waits for quiet, then returns and forgets what arrived. Messages on
// different topics have no guaranteed order, so the lines are sorted.
func (o *observer) drain() []string {
	start := time.Now()
	for {
		time.Sleep(10 * time.Millisecond)
		o.mu.Lock()
		idle := time.Since(o.last) > quiet && time.Since(start) > quiet
		if idle {
			out := o.log
			o.log = nil
			o.mu.Unlock()
			sort.Strings(out)
			return out
		}
		o.mu.Unlock()
	}
}

func connect(t *testing.T, ctx context.Context, url string) *mqtt.Client {
	t.Helper()
	client := mqtt.NewClient(mqtt.WithBroker(url))
	require.NoError(t, client.Connect(ctx, nil))
	t.Cleanup(func() { _ = client.Close(context.Background()) })
	return client
}

// observe records everything the broker routes from now on.
//
// A SUBACK is not enough to start: the broker (mochi) sends it before it
// replays retained messages for the new filter, so something retained which is
// published in between arrives twice, once live and once replayed. It handles
// one client's packets in turn, so once the observer's own marker comes back,
// the replay is over.
func observe(t *testing.T, ctx context.Context, url string) *observer {
	t.Helper()
	const marker = "wirecontract-observer-ready"
	watcher := connect(t, ctx, url)
	seen := &observer{}
	ready := make(chan struct{})
	_, err := watcher.Subscribe(ctx, "#", func(m mqtt.Message) error {
		if m.Topic == marker {
			close(ready)
			return nil
		}
		seen.add(m.Topic + " " + string(m.Payload))
		return nil
	})
	require.NoError(t, err)
	require.NoError(t, watcher.Publish(ctx, marker, []byte("x"), 1, false))
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("the observer never saw its own marker")
	}
	return seen
}

// sample builds a deterministic argument for a parameter type.
func sample(typ reflect.Type) reflect.Value {
	value := reflect.New(typ).Elem()
	switch typ.Kind() {
	case reflect.String:
		value.SetString("sample")
	case reflect.Bool:
		value.SetBool(true)
	case reflect.Float64:
		value.SetFloat(21.5)
	case reflect.Int:
		value.SetInt(7)
	}
	return value
}

var ctxType = reflect.TypeOf((*context.Context)(nil)).Elem()

// call invokes a method with a context and sample arguments, skipping variadics,
// and returns the error text ("" for nil).
func call(ctx context.Context, method reflect.Value) string {
	typ := method.Type()
	args := []reflect.Value{}
	count := typ.NumIn()
	if typ.IsVariadic() {
		count--
	}
	for i := range count {
		if typ.In(i) == ctxType {
			args = append(args, reflect.ValueOf(ctx))
			continue
		}
		args = append(args, sample(typ.In(i)))
	}
	out := method.Call(args)
	if len(out) > 0 {
		if err, ok := out[len(out)-1].Interface().(error); ok && err != nil {
			return err.Error()
		}
	}
	return ""
}

// methodNames lists the exported methods of v, sorted, including promoted ones.
func methodNames(v any) []string {
	typ := reflect.TypeOf(v)
	names := []string{}
	for i := range typ.NumMethod() {
		names = append(names, typ.Method(i).Name)
	}
	sort.Strings(names)
	return names
}

// fill sets every field of an MQTT config so that each option-gated and
// seeded path is exercised. Topics point at <root>/<json name>.
func fill(config any, root string, topics bool) {
	v := reflect.ValueOf(config).Elem()
	for i := range v.NumField() {
		field := v.Type().Field(i)
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if strings.HasSuffix(name, "_template") || strings.HasPrefix(name, "payload_") ||
			strings.HasPrefix(name, "state_o") || name == "availability" || name == "device" ||
			name == "platform" || name == "device_class" {
			continue
		}
		isTopic := strings.HasSuffix(name, "topic")
		if isTopic && !topics {
			continue
		}
		target := v.Field(i)
		if target.Kind() == reflect.Pointer {
			elem := reflect.New(target.Type().Elem())
			if !setScalar(elem.Elem(), name, root, isTopic) {
				continue
			}
			target.Set(elem)
			continue
		}
		setScalar(target, name, root, isTopic)
	}
}

func setScalar(target reflect.Value, name, root string, isTopic bool) bool {
	switch target.Kind() {
	case reflect.String:
		if isTopic {
			target.SetString(root + "/" + name)
			return true
		}
		if name == "name" || name == "unique_id" {
			return false
		}
		target.SetString("cfg-" + name)
	case reflect.Int:
		target.SetInt(5)
	case reflect.Float64:
		target.SetFloat(5)
	case reflect.Slice:
		if target.Type().Elem().Kind() != reflect.String {
			return false
		}
		list := reflect.MakeSlice(target.Type(), 1, 1)
		list.Index(0).SetString("sample")
		target.Set(list)
	default:
		return false
	}
	return true
}

var commandPayloads = []string{
	"ON", "OFF", "21.5", "sample", "heat", "PRESS", "OPEN", "CLOSE", "STOP", "LOCK", "UNLOCK",
	"ARM_AWAY", "ARM_HOME", "ARM_NIGHT", "ARM_VACATION", "ARM_CUSTOM_BYPASS", "DISARM", "TRIGGER",
	"start", "stop", "pause", "return_to_base", "clean_spot", "locate", "install", "start_mowing", "dock",
}

// topicsOf returns the discovery config's topic values keyed by their json name.
func topicsOf(t *testing.T, discovery []byte) map[string]string {
	t.Helper()
	raw := map[string]any{}
	require.NoError(t, json.Unmarshal(discovery, &raw))
	out := map[string]string{}
	for key, value := range raw {
		if s, ok := value.(string); ok && strings.HasSuffix(key, "topic") {
			out[key] = s
		}
	}
	return out
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func recordDevice(t *testing.T, a adapter, out *record) {
	ctx := t.Context()
	broker := mqtttest.New(t)
	seen := observe(t, ctx, broker.URL())
	client := connect(t, ctx, broker.URL())

	device, err := a.newDevice(ctx, client, "obj")
	require.NoError(t, err)
	out.DeviceStartup = seen.drain()
	configTopic := "homeassistant/" + a.kind + "/obj/config"
	discovery, ok := broker.Retained(configTopic)
	require.True(t, ok, "no retained discovery config")
	out.Discovery = json.RawMessage(discovery)

	var mu sync.Mutex
	fired := []string{}
	value := reflect.ValueOf(device)
	for _, name := range methodNames(device) {
		if !strings.HasPrefix(name, "On") || !strings.HasSuffix(name, "Command") {
			continue
		}
		method := value.MethodByName(name)
		fnType := method.Type().In(0)
		method.Call([]reflect.Value{reflect.MakeFunc(fnType, func(args []reflect.Value) []reflect.Value {
			rendered := []string{}
			for _, arg := range args[1:] {
				rendered = append(rendered, fmt.Sprint(arg.Interface()))
			}
			mu.Lock()
			defer mu.Unlock()
			fired = append(fired, name+"("+strings.Join(rendered, ",")+")")
			return []reflect.Value{reflect.Zero(fnType.Out(0))}
		})})
	}

	topics := topicsOf(t, []byte(discovery))
	done := map[string]bool{}
	for _, key := range sortedKeys(topics) {
		topic := topics[key]
		if !strings.HasSuffix(key, "command_topic") && !strings.HasPrefix(key, "set_") && key != "tilt_command_topic" {
			continue
		}
		if done[topic] {
			continue
		}
		done[topic] = true
		for _, payload := range commandPayloads {
			broker.Publish(t, topic, payload, false)
			seen.drain()
			mu.Lock()
			for _, f := range fired {
				out.DeviceCommands = append(out.DeviceCommands, topic+" "+payload+" -> "+f)
			}
			fired = nil
			mu.Unlock()
		}
	}

	out.DeviceReports = map[string][]string{}
	for _, name := range methodNames(device) {
		// Report is the generic publish the Report<X> methods are built on.
		if !strings.HasPrefix(name, "Report") || name == "Report" {
			continue
		}
		errText := call(ctx, value.MethodByName(name))
		lines := seen.drain()
		if errText != "" {
			lines = append(lines, "error: "+errText)
		}
		out.DeviceReports[name] = lines
	}

	require.Empty(t, call(ctx, value.MethodByName("Delete")))
	out.DeviceDelete = seen.drain()

	full, err := a.newDeviceAllSet(ctx, client, "full")
	require.NoError(t, err)
	_ = full
	allSet, ok := broker.Retained("homeassistant/" + a.kind + "/full/config")
	require.True(t, ok)
	out.DiscoveryAllSet = json.RawMessage(allSet)
}

func recordController(t *testing.T, a adapter, out *record) {
	ctx := t.Context()
	broker := mqtttest.New(t)
	seen := observe(t, ctx, broker.URL())
	client := connect(t, ctx, broker.URL())

	config := a.newConfig()
	fill(config, "ctl", true)
	payload, err := json.Marshal(config)
	require.NoError(t, err)
	broker.Publish(t, "homeassistant/"+a.kind+"/ctl/config", string(payload), true)
	seen.drain()

	handle := a.mqttHandle(client, "ctl")
	value := reflect.ValueOf(handle)
	out.ControllerCalls = map[string][]string{}
	for _, name := range methodNames(handle) {
		if name == "State" || name == "Subscribe" || name == "ID" || name == "Execute" {
			continue
		}
		errText := call(ctx, value.MethodByName(name))
		lines := seen.drain()
		if errText != "" {
			lines = append(lines, "error: "+errText)
		}
		out.ControllerCalls[name] = lines
	}

	snapshot := func() string {
		result := value.MethodByName("State").Call([]reflect.Value{reflect.ValueOf(ctx)})
		require.Nil(t, result[1].Interface())
		encoded, err := json.Marshal(result[0].Interface())
		require.NoError(t, err)
		return string(encoded)
	}
	out.ControllerStates = []string{"initial " + snapshot()}
	topics := topicsOf(t, payload)
	for _, key := range sortedKeys(topics) {
		if strings.HasSuffix(key, "command_topic") || strings.HasPrefix(key, "set_") ||
			key == "availability_topic" || key == "json_attributes_topic" {
			continue
		}
		for _, p := range []string{"21", "heat", "ON", "None"} {
			broker.Publish(t, topics[key], p, false)
			seen.drain()
			out.ControllerStates = append(out.ControllerStates, key+"="+p+" "+snapshot())
		}
	}
}

// httpAttributes is a state document carrying every attribute name Home
// Assistant uses, including the wire names that differ from property names.
func httpAttributes(names []string) map[string]any {
	attributes := map[string]any{
		"temperature": 1.0, "target_temp_low": 2.0, "target_temp_high": 3.0,
		"target_temp_step": 4.0, "humidity": 5.0,
	}
	for _, name := range names {
		if _, ok := attributes[name]; !ok {
			attributes[name] = nil
		}
	}
	return attributes
}

func recordHTTP(t *testing.T, a adapter, out *record) {
	ctx := t.Context()
	server := apitest.New(t)
	entity := a.kind + ".obj"
	server.HandleJSON(t, "GET", "/api/states/"+entity, map[string]any{
		"entity_id": entity, "state": "heat", "attributes": httpAttributes(nil),
	})
	handle := a.httpHandle(server.Client(), "obj")
	value := reflect.ValueOf(handle)
	out.HTTPCalls = map[string][]string{}
	for _, name := range methodNames(handle) {
		if name == "State" || name == "Subscribe" || name == "ID" || name == "Execute" {
			continue
		}
		before := len(server.Requests())
		errText := call(ctx, value.MethodByName(name))
		lines := []string{}
		for _, request := range server.Requests()[before:] {
			lines = append(lines, request.Method+" "+request.Path+" "+string(request.Body))
		}
		if errText != "" && len(lines) == 0 {
			lines = append(lines, "error: "+errText)
		}
		out.HTTPCalls[name] = lines
	}
	result := value.MethodByName("State").Call([]reflect.Value{reflect.ValueOf(ctx)})
	require.Nil(t, result[1].Interface())
	encoded, err := json.Marshal(result[0].Interface())
	require.NoError(t, err)
	out.HTTPState = encoded
}

func TestWireContract(t *testing.T) {
	for _, a := range adapters {
		t.Run(a.kind, func(t *testing.T) {
			t.Parallel()
			got := &record{}
			// A domain without an MQTT integration is reached over HTTP only.
			if a.newDevice != nil {
				recordDevice(t, a, got)
				recordController(t, a, got)
			}
			recordHTTP(t, a, got)
			encoded, err := json.MarshalIndent(got, "", "  ")
			require.NoError(t, err)
			encoded = append(encoded, '\n')
			path := filepath.Join("testdata", a.kind+".json")
			if *actual != "" {
				require.NoError(t, os.WriteFile(filepath.Join(*actual, a.kind+".json"), encoded, 0o644))
			}
			if *update {
				require.NoError(t, os.MkdirAll("testdata", 0o755))
				require.NoError(t, os.WriteFile(path, encoded, 0o644))
				return
			}
			want, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, string(want), string(encoded))
		})
	}
}
