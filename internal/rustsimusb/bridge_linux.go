//go:build linux

package rustsimusb

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

type allowedPeers struct{ *net.UnixListener }

func (l allowedPeers) Accept() (net.Conn, error) {
	for {
		connection, err := l.AcceptUnix()
		if err != nil {
			return nil, err
		}
		if authorizedPeer(connection) {
			return connection, nil
		}
		_ = connection.Close()
	}
}

func authorizedPeer(connection *net.UnixConn) bool {
	control, err := connection.SyscallConn()
	if err != nil {
		return false
	}
	var authorized bool
	err = control.Control(func(fd uintptr) {
		credential, err := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
		// UID 10001 is the fnOS API container user. Host root may run its
		// local diagnostic without taking ownership of the serial device.
		authorized = err == nil && (credential.Uid == 0 || credential.Uid == 10001)
	})
	return err == nil && authorized
}

// ServeBridge provides only the two typed USB operations to the fnOS API
// container. The socket directory is provisioned by systemd on the host.
func ServeBridge(ctx context.Context, dataDirectory string) error {
	if info, err := os.Lstat(BridgeSocket); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return errors.New("USB bridge path is not a socket")
		}
		connection, err := net.DialTimeout("unix", BridgeSocket, time.Second)
		if err == nil {
			_ = connection.Close()
			return errors.New("USB bridge socket already in use")
		}
		if !errors.Is(err, unix.ECONNREFUSED) {
			return err
		}
		if err := os.Remove(BridgeSocket); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: BridgeSocket, Net: "unix"})
	if err != nil {
		return err
	}
	defer listener.Close()
	if err := os.Chmod(BridgeSocket, 0o660); err != nil {
		return err
	}
	server := &http.Server{
		Handler: bridgeHandler(New(dataDirectory)), ReadHeaderTimeout: 2 * time.Second,
		ReadTimeout: 4 * time.Second, WriteTimeout: 30 * time.Second, MaxHeaderBytes: 1024,
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = server.Close()
		case <-done:
		}
	}()
	err = server.Serve(allowedPeers{listener})
	if errors.Is(err, http.ErrServerClosed) && ctx.Err() != nil {
		return nil
	}
	return err
}
