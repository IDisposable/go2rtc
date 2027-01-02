package dtls

import (
	"encoding/binary"
	"sync"
	"testing"
	"time"
)

func wrappedMedia(seq uint16, channel, flags byte, payload string) []byte {
	offset := 16
	if flags&8 != 0 {
		offset += 8
	}
	b := make([]byte, offset+20+len(payload))
	b[0], b[1] = 12, flags
	binary.LittleEndian.PutUint16(b[2:], protoVersion)
	binary.LittleEndian.PutUint16(b[4:], seq)
	b[offset], b[offset+1] = channel, flags&1
	binary.LittleEndian.PutUint16(b[offset+2:], seq)
	binary.LittleEndian.PutUint16(b[offset+4:], 1)
	binary.LittleEndian.PutUint16(b[offset+8:], uint16(len(payload)))
	copy(b[offset+20:], payload)
	return b
}

func u16(b []byte, off int) uint16 { return binary.LittleEndian.Uint16(b[off:]) }

func TestReliableMediaRetransmission(t *testing.T) {
	var r reliableMedia
	r.enable()
	now := time.Unix(100, 0)

	packets, _, handled := r.handle(wrappedMedia(0, 5, 0, "first"), now)
	if !handled || len(packets) != 1 {
		t.Fatalf("first: handled=%v packets=%d, want true 1", handled, len(packets))
	}

	packets, _, _ = r.handle(wrappedMedia(2, 7, 1, "last"), now)
	if len(packets) != 0 {
		t.Fatalf("after gap: packets=%d, want 0", len(packets))
	}

	ack := r.ack(now)
	if u16(ack, 8) != 0xffff || u16(ack, 10) != 2 || u16(ack, 14) != 1 || u16(ack, 22) != 2 {
		t.Fatalf("ack1: base=%#x highest=%d missing=%d [0]=%d, want 0xffff 2 1 2",
			u16(ack, 8), u16(ack, 10), u16(ack, 14), u16(ack, 22))
	}

	ack = r.ack(now.Add(20 * time.Millisecond))
	if u16(ack, 8) != 0 || u16(ack, 22) != 1 {
		t.Fatalf("ack2: base=%d [0]=%d, want 0 1", u16(ack, 8), u16(ack, 22))
	}

	packets, _, _ = r.handle(wrappedMedia(1, 6, 4, "resent"), now.Add(30*time.Millisecond))
	if len(packets) != 2 {
		t.Fatalf("after resend: packets=%d, want 2", len(packets))
	}
	// Resend channel 6 maps back to 5.
	if packets[0][0] != 5 || packets[0][8] != 5 {
		t.Fatalf("resent channel = %d/%d, want 5/5", packets[0][0], packets[0][8])
	}
	if string(packets[0][28:]) != "resent" || string(packets[1][28:]) != "last" {
		t.Fatalf("order = %q, %q, want resent, last", packets[0][28:], packets[1][28:])
	}

	packets, _, _ = r.handle(wrappedMedia(1, 6, 4, "duplicate"), now.Add(40*time.Millisecond))
	if len(packets) != 0 {
		t.Fatalf("duplicate: packets=%d, want 0", len(packets))
	}

	ack = r.ack(now.Add(50 * time.Millisecond))
	if u16(ack, 14) != 0 {
		t.Fatalf("final ack missing=%d, want 0", u16(ack, 14))
	}
}

func TestReliableMediaWrapAndMultipleLosses(t *testing.T) {
	var r reliableMedia
	r.enable()
	r.next = 65534
	r.highest = 65533
	r.ackBase = 65533
	r.started = true
	now := time.Now()

	packets, _, _ := r.handle(wrappedMedia(1, 3, 0, "one"), now)
	if len(packets) != 0 {
		t.Fatalf("packets=%d, want 0", len(packets))
	}

	ack := r.ack(now)
	if u16(ack, 14) != 3 {
		t.Fatalf("missing=%d, want 3", u16(ack, 14))
	}
	for i, want := range []uint16{1, 2, 3} {
		if got := u16(ack, 22+i*2); got != want {
			t.Fatalf("missing[%d]=%d, want %d", i, got, want)
		}
	}

	for _, seq := range []uint16{65535, 0} {
		packets, _, _ = r.handle(wrappedMedia(seq, 4, 4, "audio"), now)
		if len(packets) != 0 {
			t.Fatalf("seq %d: packets=%d, want 0", seq, len(packets))
		}
	}

	packets, _, _ = r.handle(wrappedMedia(65534, 4, 4, "first"), now)
	if len(packets) != 4 {
		t.Fatalf("packets=%d, want 4", len(packets))
	}
	for _, p := range packets {
		if p[0] != 3 {
			t.Fatalf("channel=%d, want 3", p[0])
		}
	}
}

func TestReliableMediaBoundedLoss(t *testing.T) {
	now := time.Now()
	var r reliableMedia
	r.enable()

	r.handle(wrappedMedia(1, 5, 0, "early"), now)
	r.handle(wrappedMedia(mediaWindow-1, 5, 0, "inside window"), now)
	if ack := r.ack(now); len(ack) > 1200 {
		t.Fatalf("len(ack)=%d, want <= 1200", len(ack))
	}

	// A packet past the window moves the window, not more than necessary.
	packets, _, _ := r.handle(wrappedMedia(mediaWindow+1, 5, 0, "past window"), now)
	if len(packets) != 1 || string(packets[0][28:]) != "early" {
		t.Fatalf("packets=%q, want early", packets)
	}
	if r.next != 2 || len(r.pending) != 2 {
		t.Fatalf("next=%d pending=%d, want 2 2", r.next, len(r.pending))
	}

	// A jump over the full window leaves only the new packet.
	packets, _, _ = r.handle(wrappedMedia(5000, 5, 0, "jump"), now)
	if len(packets) != 2 || r.next != 5000-mediaWindow+1 || len(r.pending) != 1 {
		t.Fatalf("packets=%d next=%d pending=%d", len(packets), r.next, len(r.pending))
	}
	r.ack(now)
	if ack := r.ack(now); len(ack) > 1200 || u16(ack, 14) != mediaWindow-1 {
		t.Fatalf("len(ack)=%d missing=%d", len(ack), u16(ack, 14))
	}
}

func TestReliableMediaSkipsOldGap(t *testing.T) {
	now := time.Now()
	var r reliableMedia
	r.enable()

	r.handle(wrappedMedia(0, 5, 0, "0"), now)
	r.handle(wrappedMedia(2, 5, 0, "2"), now)
	r.handle(wrappedMedia(3, 5, 0, "3"), now.Add(time.Second))
	r.handle(wrappedMedia(5, 5, 0, "5"), now.Add(time.Second))

	packets, _, _ := r.handle(wrappedMedia(6, 5, 0, "6"), now.Add(mediaTimeout-time.Millisecond))
	if len(packets) != 0 {
		t.Fatalf("before the timeout: packets=%d, want 0", len(packets))
	}

	// Only the gap at 1 is old. The gap at 4 can still be repaired.
	packets, _, _ = r.handle(wrappedMedia(7, 5, 0, "7"), now.Add(mediaTimeout))
	if len(packets) != 2 || string(packets[0][28:]) != "2" || string(packets[1][28:]) != "3" {
		t.Fatalf("after the timeout: packets=%d, want 2 and 3", len(packets))
	}
	r.ack(now)
	if ack := r.ack(now); u16(ack, 8) != 3 || u16(ack, 14) != 1 || u16(ack, 22) != 1 {
		t.Fatalf("ack: base=%d missing=%d [0]=%d, want 3 1 1", u16(ack, 8), u16(ack, 14), u16(ack, 22))
	}

	if packets, _, _ = r.handle(wrappedMedia(1, 6, 4, "late"), now.Add(mediaTimeout)); len(packets) != 0 {
		t.Fatalf("late resend: packets=%d, want 0", len(packets))
	}
	if packets, _, _ = r.handle(wrappedMedia(4, 6, 4, "4"), now.Add(mediaTimeout)); len(packets) != 4 {
		t.Fatalf("repair: packets=%d, want 4", len(packets))
	}
}

func TestReliableMediaStatisticsAndCommands(t *testing.T) {
	var r reliableMedia
	r.enable()
	now := time.Now()

	p := wrappedMedia(0, 5, 8, "video")
	p[8], p[9] = 0x34, 0x12
	packets, stats, handled := r.handle(p, now)
	if !handled || len(packets) != 1 || string(packets[0][28:]) != "video" {
		t.Fatalf("handled=%v packets=%d, want true and one video packet", handled, len(packets))
	}
	if stats[0] != 11 || stats[8] != 0x34 || stats[9] != 0x12 {
		t.Fatalf("stats = %x, want type 11 echoing 3412", stats)
	}

	p = wrappedMedia(3, 0, 0, "command")
	p[17] = 0x70
	_, _, handled = r.handle(p, now)
	if handled {
		t.Fatal("command handled=true, want false")
	}

	ack := r.ack(now)
	if u16(ack, 12) != 3 {
		t.Fatalf("ioSeq=%d, want 3", u16(ack, 12))
	}

	_, _, handled = r.handle(wrappedMedia(0, 12, 0, "parity"), now)
	if !handled {
		t.Fatal("parity handled=false, want true")
	}
}

func TestReliableMediaConcurrentACK(t *testing.T) {
	var r reliableMedia
	r.enable()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 1000; i++ {
			r.ack(time.Now())
		}
	}()
	for i := 0; i < 1000; i++ {
		r.handle(wrappedMedia(uint16(i), 5, 0, "video"), time.Now())
	}
	wg.Wait()
}

func TestResendLoginFlag(t *testing.T) {
	c := DTLSConn{}
	for _, resend := range []bool{false, true} {
		b := c.msgAVLogin(magicAVLogin1, 570, 1, []byte{1, 2, 3, 4}, resend)
		if got := b[538] == 1; got != resend {
			t.Fatalf("resend=%v: b[538]=%d", resend, b[538])
		}
		if b[536] != 0 {
			t.Fatalf("resend=%v: b[536]=%d, want 0", resend, b[536])
		}
	}
}

func TestReliableMediaRejectsTruncatedFragments(t *testing.T) {
	var r reliableMedia
	r.enable()
	now := time.Now()
	p := wrappedMedia(0, 5, 8, "complete payload")
	for _, length := range []int{0, 1, 7, 15, 23, 43, len(p) - 1} {
		packets, _, _ := r.handle(p[:length], now)
		if len(packets) != 0 {
			t.Fatalf("len %d: packets=%d, want 0", length, len(packets))
		}
	}
	if r.next != 0 {
		t.Fatalf("next=%d, want 0", r.next)
	}
	packets, _, _ := r.handle(p, now)
	if len(packets) != 1 {
		t.Fatalf("packets=%d, want 1", len(packets))
	}
}

func TestReliableMediaDisabled(t *testing.T) {
	var r reliableMedia
	packets, stats, handled := r.handle(wrappedMedia(0, 5, 8, "video"), time.Now())
	if handled || len(packets) != 0 || stats != nil {
		t.Fatalf("handled=%v packets=%d stats=%x, want false 0 nil", handled, len(packets), stats)
	}
	ack := r.ack(time.Now())
	if ack != nil {
		t.Fatalf("ack=%x, want nil", ack)
	}
}

// A camera that ignores the resend flag sends plain media and needs the
// normal ACK.
func TestReliableMediaPlainCamera(t *testing.T) {
	var r reliableMedia
	r.enable()
	now := time.Now()
	if ack := r.ack(now); ack == nil {
		t.Fatal("no selective ACK before the first media")
	}
	if _, _, handled := r.handle([]byte{5, 8, 0, 0, 0, 0, 0, 0}, now); handled {
		t.Fatal("plain media must go to the frame handler")
	}
	if ack := r.ack(now); ack != nil {
		t.Fatalf("ack = %x, want the normal ACK", ack)
	}
}
