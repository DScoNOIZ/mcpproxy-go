package server

import (
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestNotifyReadySendsREADY1 proves the Type=notify handshake: with
// NOTIFY_SOCKET pointing at a unix datagram socket, readiness writes READY=1.
func TestNotifyReadySendsREADY1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notify.sock")
	l, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: path, Net: "unixgram"})
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	t.Setenv("NOTIFY_SOCKET", path)

	got := make(chan string, 1)
	go func() {
		buf := make([]byte, 64)
		n, err := l.Read(buf)
		if err != nil {
			got <- ""
			return
		}
		got <- string(buf[:n])
	}()

	notifyReady()
	select {
	case msg := <-got:
		require.Equal(t, "READY=1", msg)
	case <-time.After(2 * time.Second):
		t.Fatal("no notification reached the socket")
	}
}

// TestNotifyReadyWithoutSocketIsNoop pins the non-systemd path: nothing
// happens (and nothing panics) when NOTIFY_SOCKET is unset.
func TestNotifyReadyWithoutSocketIsNoop(t *testing.T) {
	t.Setenv("NOTIFY_SOCKET", "")
	notifyReady()
}
