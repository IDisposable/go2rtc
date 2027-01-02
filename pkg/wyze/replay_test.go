package wyze

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/tutk"
)

func replayPacket(codec byte, token uint32, at float64) *tutk.Packet {
	return &tutk.Packet{Codec: codec, Token: token, Time: int64(at * 1e6), SampleRate: 16000, Payload: []byte{1}}
}

func TestReplayAccept(t *testing.T) {
	now := time.Now()
	r := &replay{token: 1000, end: 1030e6, lastAt: now}
	for _, tt := range []struct {
		name  string
		pkt   *tutk.Packet
		ok    bool
		ts    uint32
		codec byte
	}{
		{"live before the replay", replayPacket(tutk.CodecH264, 0, 5000), false, 0, tutk.CodecH264},
		{"another replay", replayPacket(tutk.CodecH264, 999, 1000), false, 0, tutk.CodecH264},
		{"first picture", replayPacket(tutk.CodecH264, 1000, 1002), true, 0, tutk.CodecH264},
		{"sound from before it", replayPacket(tutk.CodecG726, 1000, 1001.96), true, 0, tutk.CodecPCMA},
		{"sound", replayPacket(tutk.CodecG726, 1000, 1002.5), true, 8000, tutk.CodecPCMA},
		{"picture in step", replayPacket(tutk.CodecH264, 1000, 1002.5), true, 45000, tutk.CodecH264},
		{"picture after a gap", replayPacket(tutk.CodecH264, 1000, 1020), true, 45000, tutk.CodecH264},
		{"sound after the gap", replayPacket(tutk.CodecG726, 1000, 1020.5), true, 16000, tutk.CodecPCMA},
	} {
		ok, err := r.accept(tt.pkt, now)
		if ok != tt.ok || err != nil || ok && tt.pkt.Timestamp != tt.ts || tt.pkt.Codec != tt.codec {
			t.Errorf("%s: %v, %v, timestamp %d, codec %x", tt.name, ok, err, tt.pkt.Timestamp, tt.pkt.Codec)
		}
	}
	if ok, err := r.accept(replayPacket(tutk.CodecG726, 1000, 1030.1), now); ok || err != nil {
		t.Errorf("sound after the end: %v, %v, want it dropped", ok, err)
	}
	if _, err := r.accept(replayPacket(tutk.CodecH264, 1000, 1030), now); err != io.EOF {
		t.Errorf("at the end: %v, want EOF", err)
	}
	empty := &replay{token: 1000, end: 1030e6, lastAt: now}
	if _, err := empty.accept(replayPacket(tutk.CodecH264, 1000, 1040), now); err != ErrNoRecording {
		t.Errorf("first picture after the end: %v, want ErrNoRecording", err)
	}
	if _, err := r.accept(replayPacket(tutk.CodecH264, 0, 5000), now.Add(replayIdle+1)); err != io.EOF {
		t.Errorf("only live video: %v, want EOF", err)
	}
}

// silentConn has packets, then reaches its deadline.
type silentConn struct{ packetConn }

func (s *silentConn) AVRecvFrameData() (*tutk.Packet, error) {
	if len(s.packets) == 0 {
		return nil, os.ErrDeadlineExceeded
	}
	return s.packetConn.AVRecvFrameData()
}

func TestReadReplaySilence(t *testing.T) {
	conn := &silentConn{packetConn{packets: []*tutk.Packet{replayPacket(tutk.CodecH264, 7, 7)}}}
	c := &Client{conn: conn, replay: &replay{token: 7}}
	if pkt, err := c.ReadPacket(); pkt == nil || err != nil {
		t.Fatalf("first packet: %v, %v", pkt, err)
	}
	if _, err := c.ReadPacket(); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("short silence: %v, want the deadline", err)
	}
	c.replay.lastAt = time.Now().Add(-replayIdle - time.Second)
	if _, err := c.ReadPacket(); err != io.EOF {
		t.Fatalf("long silence: %v, want EOF", err)
	}

	c.replay = &replay{token: 7, lastAt: time.Now().Add(-replayIdle - time.Second)}
	if _, err := c.ReadPacket(); err != ErrNoRecording {
		t.Fatalf("silence from the start: %v, want ErrNoRecording", err)
	}
}

// The packets that the probe reads are the start of the replay.
func TestReplayKeepsProbedPackets(t *testing.T) {
	first, second := replayPacket(tutk.CodecH264, 7, 7), replayPacket(tutk.CodecH264, 7, 7.05)
	r := &replay{token: 7, probing: true}
	c := &Client{conn: &packetConn{packets: []*tutk.Packet{first, second}}, replay: r}
	if pkt, err := c.ReadPacket(); pkt != first || err != nil {
		t.Fatalf("probe: %v, %v", pkt, err)
	}
	r.probing = false
	for _, want := range []*tutk.Packet{first, second} {
		if pkt, err := c.ReadPacket(); pkt != want || err != nil {
			t.Fatalf("after the probe: %v, %v, want the packet at %d", pkt, err, want.Time)
		}
	}
}

func TestReplayResult(t *testing.T) {
	for code, want := range map[byte]error{1: nil, 2: ErrReplayInUse, 3: ErrNoCard, 4: ErrNoRecording} {
		if err := replayResult(tutk.HL(KCmdReplayResp, []byte{code})); err != want {
			t.Errorf("%d: %v, want %v", code, err, want)
		}
	}
	if replayResult(tutk.HL(KCmdReplayResp, nil)) == nil || replayResult(tutk.HL(KCmdReplayResp, []byte{9})) == nil {
		t.Error("no error for a bad reply")
	}
}

func TestParseRecordings(t *testing.T) {
	const start = 1798826400
	p := binary.LittleEndian.AppendUint32([]byte{1, 1, 1}, start)
	p = append(p, 0xd0, 2, 90, 0)
	bits := make([]byte, 90)
	bits[0], bits[1], bits[89] = 0x81, 0x01, 0x80 // minutes 0, 7, 8 and 719
	got, err := parseRecordings(tutk.HL(KCmdRecordInfoResp, append(p, bits...)))
	want := []RecordedRange{{start, start + 60}, {start + 420, start + 540}, {start + 719*60, start + 720*60}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, %v, want %v", got, err, want)
	}

	p[2] = 2
	if _, err = parseRecordings(tutk.HL(KCmdRecordInfoResp, p)); err != ErrNoCard {
		t.Errorf("no card: %v", err)
	}
	if _, err = parseRecordings(tutk.HL(KCmdRecordInfoResp, []byte{1, 1, 1, 0})); err == nil {
		t.Error("no error for a short reply")
	}
	if _, err = (&Client{}).GetRecordings(time.Unix(start+60, 0)); err == nil {
		t.Error("no error for a start that is not a full hour")
	}
}
