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
