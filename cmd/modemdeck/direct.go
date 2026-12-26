package main

import (
	"context"

	"github.com/human-agent65535/modemdeck/internal/agentclient"
	"github.com/human-agent65535/modemdeck/internal/direct"
)

// hostSocket is a UDP port on the host network, lent by the hardware
// container: this one sits behind a bridge without the host's IPv6 address.
type hostSocket struct{ *agentclient.DatagramConn }

func (socket hostSocket) Info() direct.SocketInfo {
	return direct.SocketInfo(socket.DatagramConn.Info())
}

func openHostSocket(agent *agentclient.Client) func(context.Context, uint16) (direct.Socket, error) {
	return func(ctx context.Context, port uint16) (direct.Socket, error) {
		conn, err := agent.OpenDatagram(ctx, port)
		if err != nil {
			return nil, err
		}
		return hostSocket{conn}, nil
	}
}
