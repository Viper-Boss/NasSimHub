// SPDX-License-Identifier: AGPL-3.0-only
package siphub

import (
	"context"
	"net/http"
	"slices"
	"strings"
)

func (g *Gateway) trackLine(channel, line string) {
	if channel == "" || line == "" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.channelLines == nil {
		g.channelLines = map[string]string{}
	}
	if g.channels[channel] != nil {
		g.channelLines[channel] = line
	}
}

type ariEndpoint struct {
	Number   string   `json:"resource"`
	State    string   `json:"state"`
	Channels []string `json:"channel_ids"`
}

// Only correlate exact ARI endpoint channel IDs with channels that this
// gateway owns. Internal SIP calls must not inherit the default SIM.
func (m *Manager) endpointStates(ctx context.Context, c Configuration, g *Gateway) []EndpointStatus {
	out := make([]EndpointStatus, 0, len(c.Extensions))
	if len(c.Extensions) == 0 {
		return out
	}
	var endpoints []ariEndpoint
	if m.ari.request(ctx, http.MethodGet, "/endpoints/PJSIP", nil, &endpoints) != nil {
		endpoints = nil
	}
	byPhone := map[string]ariEndpoint{}
	needCalls := false
	for _, e := range endpoints {
		if _, ok := c.Extension(e.Number); !ok {
			continue
		}
		byPhone[e.Number] = e
		if len(e.Channels) > 0 {
			needCalls = true
		}
	}
	states := map[string]string{}
	if needCalls {
		var channels []ariChannel
		if m.ari.request(ctx, http.MethodGet, "/channels", nil, &channels) == nil {
			for _, ch := range channels {
				states[ch.ID] = strings.ToLower(ch.State)
			}
		}
	}
	if g != nil {
		g.mu.Lock()
		defer g.mu.Unlock()
	}
	for _, phone := range c.Extensions {
		e := byPhone[phone.Number]
		state := strings.ToLower(e.State)
		row := EndpointStatus{Number: phone.Number, State: state, Activity: "unknown"}
		switch state {
		case "offline":
			row.Activity = "offline"
		case "online":
			row.Activity = "idle"
		default:
			row.State = "unknown"
		}
		if len(e.Channels) > 0 {
			row.Activity = "busy"
			for _, id := range e.Channels {
				switch states[id] {
				case "up":
					row.Activity = "talking"
				case "ring", "ringing":
					if row.Activity != "talking" {
						row.Activity = "ringing"
					}
				}
				if g != nil {
					if line := g.channelLines[id]; line != "" && !slices.Contains(row.Lines, line) {
						row.Lines = append(row.Lines, line)
					}
				}
			}
		}
		out = append(out, row)
	}
	return out
}
