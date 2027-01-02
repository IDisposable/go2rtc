package dtls

import (
	"encoding/binary"
	"sync"
	"time"
)

const (
	// Keep selective ACKs within one DTLS record and bound retained media.
	mediaWindow = 512
	// On a weak link the camera can drop a packet from its send buffer and
	// never send it again. Its frame is given up after this time.
	mediaTimeout = 2 * time.Second
)

type pendingMedia struct {
	data []byte
	at   time.Time
}

// reliableMedia orders the shared audio/video packet counter before handing
// fragments to FrameHandler. Retransmissions have new DTLS record numbers but
// retain their inner packet counter, with channels 4/6/8 replacing 3/5/7.
type reliableMedia struct {
	mu                                      sync.Mutex
	enabled                                 bool
	pending                                 map[uint16]pendingMedia
	next, highest, ackBase, ioSeq, ackCount uint16
	started                                 bool
	plain                                   bool // media came without retransmission
	statsSeq, statsCount                    uint16
}

func (r *reliableMedia) enable() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.enabled = true
	r.pending = make(map[uint16]pendingMedia)
	r.highest, r.ackBase, r.ioSeq = 0xffff, 0xffff, 0xffff
}

func (r *reliableMedia) isEnabled() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.enabled
}

func (r *reliableMedia) handle(data []byte, now time.Time) (packets [][]byte, stats []byte, handled bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled || len(data) < 8 {
		return
	}
	r.statsCount++
	// Extended media packets carry the same statistics request as 0x080a.
	// Echo it promptly: the sender uses this response to estimate retransmit RTT.
	if (data[0] == 0x0c || data[0] == 0x0a) && data[1]&8 != 0 && len(data) >= 16 {
		stats = r.statistics(data)
	}
	if data[0] == 0x0a {
		handled = true
		return
	}
	if data[0] != 0x0c {
		r.plain = r.plain || data[0] == 3 || data[0] == 5 || data[0] == 7
		return
	}
	offset := 16 // outer header plus FEC header
	if data[1]&8 != 0 {
		offset += 8
	}
	if len(data) < offset+20 {
		handled = true
		return
	}
	inner := data[offset:]
	switch inner[0] {
	case 0:
		seq := binary.LittleEndian.Uint16(inner[2:])
		if r.ioSeq == 0xffff || int16(seq-r.ioSeq) > 0 {
			r.ioSeq = seq
		}
		return
	case 0x0c:
		// FEC parity is optional when selective retransmission repairs losses.
		handled = true
		return
	case 3, 4, 5, 6, 7, 8:
	default:
		return
	}
	handled = true
	if int(binary.LittleEndian.Uint16(inner[8:])) != len(inner)-20 {
		return
	}
	seq := binary.LittleEndian.Uint16(inner[2:])
	if int16(seq-r.next) < 0 {
		return
	} // already emitted retransmission
	if uint16(seq-r.next) >= mediaWindow {
		packets = r.skip(packets, seq-mediaWindow+1)
	}
	if _, exists := r.pending[seq]; exists {
		return r.skipOld(packets, now), stats, handled
	}
	packet := make([]byte, 8+len(inner))
	copy(packet, data[:8])
	copy(packet[8:], inner)
	packet[0], packet[1] = inner[0], inner[1]
	if packet[0]&1 == 0 {
		packet[0]--
		packet[8]--
	}
	r.pending[seq] = pendingMedia{packet, now}
	if !r.started || int16(seq-r.highest) > 0 {
		r.highest = seq
		r.started = true
	}
	return r.skipOld(r.ready(packets), now), stats, handled
}

// ready moves the pending packets up to the next gap to packets.
func (r *reliableMedia) ready(packets [][]byte) [][]byte {
	for {
		p, exists := r.pending[r.next]
		if !exists {
			return packets
		}
		packets = append(packets, p.data)
		delete(r.pending, r.next)
		r.next++
	}
}

// skip gives up the missing packets before seq. FrameHandler drops their
// frames.
func (r *reliableMedia) skip(packets [][]byte, seq uint16) [][]byte {
	for ; r.next != seq; r.next++ {
		if p, exists := r.pending[r.next]; exists {
			packets = append(packets, p.data)
			delete(r.pending, r.next)
		}
	}
	return packets
}

// skipOld gives up each gap whose next packet came mediaTimeout ago.
func (r *reliableMedia) skipOld(packets [][]byte, now time.Time) [][]byte {
	for len(r.pending) > 0 {
		seq := r.next
		p, exists := r.pending[seq]
		for !exists {
			seq++
			p, exists = r.pending[seq]
		}
		if now.Sub(p.at) < mediaTimeout {
			break
		}
		packets = r.ready(r.skip(packets, seq))
	}
	return packets
}

// ack lists missing packet counters as offsets from ackBase. Advancing the
// base past an unresolved gap would let the sender discard the missing data.
func (r *reliableMedia) ack(now time.Time) []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Firmware that ignores the resend flag needs the normal ACK.
	if !r.enabled || (r.plain && !r.started) {
		return nil
	}
	var missing []uint16
	if r.started {
		for seq := r.next; seq != r.highest+1; seq++ {
			if _, exists := r.pending[seq]; !exists {
				missing = append(missing, seq-r.ackBase)
			}
		}
	}
	b := make([]byte, max(24, 22+2*len(missing)))
	b[0] = 9
	binary.LittleEndian.PutUint16(b[2:], protoVersion)
	binary.LittleEndian.PutUint16(b[8:], r.ackBase)
	binary.LittleEndian.PutUint16(b[10:], r.highest)
	binary.LittleEndian.PutUint16(b[12:], r.ioSeq)
	binary.LittleEndian.PutUint16(b[14:], uint16(len(missing)))
	binary.LittleEndian.PutUint16(b[18:], r.ackCount)
	binary.LittleEndian.PutUint16(b[20:], uint16(now.UnixMilli()))
	for i, seq := range missing {
		binary.LittleEndian.PutUint16(b[22+2*i:], seq)
	}
	r.ackCount++
	r.ackBase = r.next - 1
	return b
}

func (r *reliableMedia) statistics(data []byte) []byte {
	seq := binary.LittleEndian.Uint16(data[4:])
	expected := seq - r.statsSeq
	b := make([]byte, 20)
	b[0] = 11
	binary.LittleEndian.PutUint16(b[2:], protoVersion)
	copy(b[8:10], data[8:10])
	binary.LittleEndian.PutUint16(b[10:], expected)
	binary.LittleEndian.PutUint16(b[12:], r.statsCount)
	if expected > r.statsCount {
		binary.LittleEndian.PutUint16(b[14:], uint16(uint32(expected-r.statsCount)*100/uint32(expected)))
	}
	r.statsSeq = seq
	r.statsCount = 0
	return b
}
