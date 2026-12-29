package wyze

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/core"
	"github.com/AlexxIT/go2rtc/pkg/h264"
	"github.com/AlexxIT/go2rtc/pkg/tutk"
)

// packetConn returns the queued packets, then a read error.
type packetConn struct {
	recordingConn
	packets []*tutk.Packet
}

func (p *packetConn) AVRecvFrameData() (*tutk.Packet, error) {
	if len(p.packets) == 0 {
		return nil, errors.New("deadline")
	}
	pkt := p.packets[0]
	p.packets = p.packets[1:]
	return pkt, nil
}

func TestProbeVerboseVideoOnly(t *testing.T) {
	sps := []byte{0, 0, 0, 1, 0x67, 0x42, 0xc0, 0x1e, 0xd9, 0x00, 0xa0, 0x47, 0xfe, 0xc8}
	tests := []struct {
		name     string
		hasAudio bool
	}{
		{"no audio support", false},
		{"no audio before deadline", true},
	}
	for _, tt := range tests {
		conn := &packetConn{packets: []*tutk.Packet{{Codec: tutk.CodecH264, Payload: sps}}}
		c := &Client{conn: conn, verbose: true, hasAudio: tt.hasAudio, hasIntercom: true}

		medias, err := probe(c, FrameSize360P)
		if err != nil {
			t.Fatalf("%s: err = %v", tt.name, err)
		}
		if len(medias) != 1 || medias[0].Kind != core.KindVideo {
			t.Fatalf("%s: medias = %v, want video only", tt.name, medias)
		}
	}
}

// deadlineConn records each deadline probe sets.
type deadlineConn struct {
	packetConn
	deadlines []time.Time
}

func (d *deadlineConn) SetDeadline(t time.Time) error {
	d.deadlines = append(d.deadlines, t)
	return nil
}

func TestProbeShortensAudioWaitAfterVideo(t *testing.T) {
	sps := []byte{0, 0, 0, 1, 0x67, 0x42, 0xc0, 0x1e, 0xd9, 0x00, 0xa0, 0x47, 0xfe, 0xc8}
	conn := &deadlineConn{packetConn: packetConn{packets: []*tutk.Packet{{Codec: tutk.CodecH264, Payload: sps}}}}
	c := &Client{conn: conn, hasAudio: true}

	start := time.Now()
	if _, err := probe(c, FrameSize360P); err != nil {
		t.Fatal(err)
	}
	// probe deadline, audio wait deadline, clear
	if len(conn.deadlines) != 3 {
		t.Fatalf("deadlines = %v, want 3", conn.deadlines)
	}
	if got := conn.deadlines[1].Sub(start); got < audioWaitTimeout || got > audioWaitTimeout+time.Second {
		t.Fatalf("audio wait = %v, want about %v", got, audioWaitTimeout)
	}
	if !conn.deadlines[2].IsZero() {
		t.Fatalf("last deadline = %v, want zero", conn.deadlines[2])
	}
}

// wyzeSPS returns an SPS of a Wyze Cam v3 as an Annex B payload.
func wyzeSPS(t *testing.T, s string) []byte {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return append([]byte{0, 0, 0, 1}, b...)
}

func TestProbeSkippedSD(t *testing.T) {
	sd := &tutk.Packet{Codec: tutk.CodecH264, Payload: wyzeSPS(t, "J00AMudAUBf8s1AQEB8AAAMAAQAAAwAoMTADqYAFfl//wKA=")}
	hd := &tutk.Packet{Codec: tutk.CodecH264, Payload: wyzeSPS(t, "J00AKedAPAET8s1AQEB8AAADAAQAAAMAoMkABpeAAnjX//Ao")}
	tests := []struct {
		name    string
		packets []*tutk.Packet
		width   uint16
	}{
		{"HD follows", []*tutk.Packet{sd, hd}, 1920},
		{"only SD comes", []*tutk.Packet{sd}, 640},
	}
	for _, tt := range tests {
		medias, err := probe(&Client{conn: &packetConn{packets: tt.packets}}, 0)
		if err != nil {
			t.Fatalf("%s: err = %v", tt.name, err)
		}
		sps, _ := h264.GetParameterSet(medias[0].Codecs[0].FmtpLine)
		if w, _ := h264.DecodeSPS(sps).Size(); w != tt.width {
			t.Fatalf("%s: width = %d, want %d", tt.name, w, tt.width)
		}
	}
}

func TestProbeWaitsLongerWhenPacketsCome(t *testing.T) {
	slice := &tutk.Packet{Codec: tutk.CodecH264, Payload: []byte{0, 0, 0, 1, 0x41, 1, 2, 3}}
	tests := []struct {
		name    string
		packets []*tutk.Packet
		limit   time.Duration
		err     string
	}{
		{"silent", nil, core.ProbeTimeout, "no packets"},
		{"no keyframe", []*tutk.Packet{slice, slice}, keyframeTimeout, "no complete keyframe in 2 packets"},
	}
	for _, tt := range tests {
		conn := &deadlineConn{packetConn: packetConn{packets: tt.packets}}
		start := time.Now()
		_, err := probe(&Client{conn: conn}, FrameSize360P)
		if err == nil || !strings.Contains(err.Error(), tt.err) {
			t.Fatalf("%s: err = %v, want %q", tt.name, err, tt.err)
		}
		last := conn.deadlines[len(conn.deadlines)-1].Sub(start)
		if last < tt.limit || last > tt.limit+time.Second {
			t.Fatalf("%s: limit = %v, want about %v", tt.name, last, tt.limit)
		}
	}
}
