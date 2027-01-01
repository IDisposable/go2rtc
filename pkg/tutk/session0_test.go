package tutk

import (
	"bytes"
	"net"
	"testing"
	"time"
)

func TestCloseAfterDeadline(t *testing.T) {
	camera, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer camera.Close()

	udpConn, err := net.ListenUDP("udp", nil)
	if err != nil {
		t.Fatal(err)
	}

	sid := GenSessionID()
	conn := &Conn{UDPConn: udpConn, addr: camera.LocalAddr().(*net.UDPAddr), sid: sid}

	// the close message must be sent even after an i/o timeout
	_ = conn.SetDeadline(time.Now().Add(-time.Second))
	_ = conn.Close()

	buf := make([]byte, 1200)
	_ = camera.SetReadDeadline(time.Now().Add(time.Second))
	n, err := camera.Read(buf)
	if err != nil {
		t.Fatal(err)
	}

	if msg := ReverseTransCodePartial(nil, buf[:n]); !bytes.Equal(msg, msgClose(sid)) {
		t.Fatalf("wrong close message: %x", msg)
	}
}

func TestRepeat(t *testing.T) {
	calls := make(chan struct{}, 10)
	stop := Repeat(func() error { calls <- struct{}{}; return nil })
	for i := range 2 {
		select {
		case <-calls:
		case <-time.After(3 * time.Second):
			t.Fatalf("no call %d", i+1)
		}
	}
	stop()

	// A failed send ends the repeat, and stop is still safe.
	stop = Repeat(func() error { calls <- struct{}{}; return net.ErrClosed })
	<-calls
	stop()
}

func TestConnectRemoteSkipsShortReply(t *testing.T) {
	listen := func() *net.UDPConn {
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	}

	local, remote := listen(), listen()
	c := &Conn{UDPConn: local, addr: remote.LocalAddr().(*net.UDPAddr)}

	res := make([]byte, 16) // the type is right, the address is missing
	copy(res[8:], "\x01\x03\x43")
	if _, err := remote.WriteToUDP(TransCodePartial(nil, res), local.LocalAddr().(*net.UDPAddr)); err != nil {
		t.Fatal(err)
	}

	_ = c.SetDeadline(time.Now().Add(200 * time.Millisecond))
	if err := c.connectRemote("", make([]byte, 8)); err == nil {
		t.Fatal("no error for a short reply")
	}
}

func TestHandleMsgShortHeader(t *testing.T) {
	c := &Conn{session: NewSession25(nil, make([]byte, 8))}
	msg := make([]byte, msgHhrSize-1)
	msg[8] = 0x08
	if got := c.handleMsg(msg); got != msgUnknown {
		t.Fatalf("got %d, want msgUnknown", got)
	}
}
