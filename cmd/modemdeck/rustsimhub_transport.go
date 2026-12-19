package main

import (
	"context"
	"errors"
	"io"

	"github.com/human-agent65535/modemdeck/internal/agentclient"
	"github.com/human-agent65535/modemdeck/internal/callmedia"
	"github.com/human-agent65535/modemdeck/internal/nassimhubnode"
	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
)

type combinedNodes struct {
	original *nassimhubnode.Fleet
	rust     *rustsimbt.Fleet
}

func (n *combinedNodes) NodeSnapshot() ([]agentclient.Line, []agentclient.Message, []agentclient.Call, string, int) {
	lines, messages, calls, revision, count := n.rust.NodeSnapshot()
	if n.original != nil {
		l, m, c, r, k := n.original.NodeSnapshot()
		lines = append(lines, l...)
		messages = append(messages, m...)
		calls = append(calls, c...)
		revision += ":" + r
		count += k
	}
	return lines, messages, calls, revision, count
}
func (n *combinedNodes) OwnsEndpoint(id string) bool {
	return n.rust.OwnsEndpoint(id) || n.original != nil && n.original.OwnsEndpoint(id)
}
func (n *combinedNodes) OwnsMessageID(id string) bool {
	return n.rust.OwnsMessageID(id) || n.original != nil && n.original.OwnsMessageID(id)
}
func (n *combinedNodes) SendMessage(ctx context.Context, r agentclient.SendMessageRequest) (agentclient.CommandReceipt, error) {
	if n.rust.OwnsEndpoint(r.LineID) {
		return n.rust.SendMessage(ctx, r)
	}
	if n.original != nil {
		return n.original.SendMessage(ctx, r)
	}
	return agentclient.CommandReceipt{}, errors.New("unknown node")
}
func (n *combinedNodes) StartCall(ctx context.Context, r agentclient.StartCallRequest) (agentclient.CommandReceipt, error) {
	if n.rust.OwnsEndpoint(r.LineID) {
		return n.rust.StartCall(ctx, r)
	}
	if n.original != nil {
		return n.original.StartCall(ctx, r)
	}
	return agentclient.CommandReceipt{}, errors.New("unknown node")
}
func (n *combinedNodes) CallAction(ctx context.Context, line, id, action string, r agentclient.CallActionRequest) (agentclient.CommandReceipt, error) {
	if n.rust.OwnsEndpoint(line) {
		return n.rust.CallAction(ctx, line, id, action, r)
	}
	if n.original != nil {
		return n.original.CallAction(ctx, line, id, action, r)
	}
	return agentclient.CommandReceipt{}, errors.New("unknown node")
}
func (n *combinedNodes) SendDTMF(ctx context.Context, line, id string, r agentclient.DTMFRequest) (agentclient.CommandReceipt, error) {
	if n.rust.OwnsEndpoint(line) {
		return n.rust.SendDTMF(ctx, line, id, r)
	}
	if n.original != nil {
		return n.original.SendDTMF(ctx, line, id, r)
	}
	return agentclient.CommandReceipt{}, errors.New("unknown node")
}
func (n *combinedNodes) RefreshEndpoint(ctx context.Context, line string) error {
	if n.rust.OwnsEndpoint(line) {
		return n.rust.RefreshEndpoint(ctx, line)
	}
	if n.original != nil {
		return n.original.RefreshEndpoint(ctx, line)
	}
	return errors.New("unknown node")
}
func (n *combinedNodes) OpenMedia(ctx context.Context, line, id string) (io.ReadWriteCloser, error) {
	if n.original != nil && !n.rust.OwnsEndpoint(line) {
		return n.original.OpenMedia(ctx, line, id)
	}
	return nil, callmedia.ErrEndpointUnavailable
}
func (n *combinedNodes) OpenDirectMedia(ctx context.Context, line, id string, format callmedia.PCMFormat) (callmedia.MediaEndpoint, error) {
	if n.rust.OwnsEndpoint(line) {
		return n.rust.OpenDirectMedia(ctx, line, id, format)
	}
	return nil, nil
}
