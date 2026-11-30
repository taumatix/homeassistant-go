// Package ha holds the Home Assistant wire types shared by the transports and
// the domain packages: templates, icons, device details, availability,
// discovery references and a few enums the documentation has no table for.
//
// The clients are in package api (REST and WebSocket) and package mqtt
// (MQTT). Each entity domain has a package under domains/ with its types, an
// Entity to control entities over either client, and a Device to serve one
// over MQTT. Package entity is the transport-neutral runtime behind them.
package ha

//go:generate go run ./cmd/generate
