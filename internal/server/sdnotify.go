package server

import (
	"net"
	"os"
)

// sdNotify sends one state line to systemd's notification socket. It is a
// no-op outside a Type=notify unit: systemd sets NOTIFY_SOCKET only there.
// The socket is a unix datagram; a name starting with '@' is the abstract
// namespace, which Go's UnixAddr understands.
func sdNotify(state string) {
	socket := os.Getenv("NOTIFY_SOCKET")
	if socket == "" {
		return
	}
	conn, err := net.DialUnix("unixgram", nil, &net.UnixAddr{Name: socket, Net: "unixgram"})
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	_, _ = conn.Write([]byte(state))
}

// notifyReady tells systemd the hub is serving (Type=notify readiness).
func notifyReady() { sdNotify("READY=1") }
