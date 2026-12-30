package wyze

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"github.com/AlexxIT/go2rtc/pkg/core"
	"github.com/AlexxIT/go2rtc/pkg/transcode"
	"github.com/AlexxIT/go2rtc/pkg/tutk"
	"github.com/pion/rtp"
)

func TestPCMFrameBytes(t *testing.T) {
	tests := []struct {
		name  string
		codec byte
		want  int
	}{
		{"PCML", tutk.CodecPCML, 320},
		{"PCMU", tutk.CodecPCMU, 160},
		{"AACADTS", tutk.CodecAACADTS, 0},
	}
	for _, tt := range tests {
		samples := uint32(160)
		if tt.codec == tutk.CodecAACADTS {
			samples = 1024
		}
		if got := pcmFrameBytes(tt.codec, samples, 1); got != tt.want {
			t.Errorf("pcmFrameBytes(%s) = %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestSplitFrames(t *testing.T) {
	got := splitFrames(make([]byte, 640), 320)
	if len(got) != 2 || len(got[0]) != 320 {
		t.Fatalf("split 640/320: %d chunks, first %d, want 2 chunks of 320", len(got), len(got[0]))
	}
	got = splitFrames(make([]byte, 700), 320)
	if len(got) != 3 || len(got[2]) != 60 {
		t.Fatalf("split 700/320: %d chunks, last %d, want 3 chunks, last 60", len(got), len(got[len(got)-1]))
	}
	if got = splitFrames(make([]byte, 100), 0); len(got) != 1 {
		t.Fatalf("split 100/0: %d chunks, want 1", len(got))
	}
}

func TestSpeakerCodec(t *testing.T) {
	tests := []struct {
		name     string
		mic      byte
		codec    core.Codec
		reported uint32
		want     byte
		wantName string
		wantRate uint32
	}{
		{"PCML 8k", tutk.CodecPCML, core.Codec{Name: core.CodecPCML, ClockRate: 8000}, 0, tutk.CodecPCML, core.CodecPCML, 16000},
		{"PCML 8k, reports 8k", tutk.CodecPCML, core.Codec{Name: core.CodecPCML, ClockRate: 8000}, 8000, tutk.CodecPCML, core.CodecPCML, 8000},
		{"PCML 16k", tutk.CodecPCML, core.Codec{Name: core.CodecPCML, ClockRate: 16000}, 0, tutk.CodecPCML, core.CodecPCML, 16000},
		{"PCMU 8k", tutk.CodecPCMU, core.Codec{Name: core.CodecPCMU, ClockRate: 8000}, 0, tutk.CodecPCML, core.CodecPCML, 8000},
		{"PCMU 8k, reports 16k", tutk.CodecPCMU, core.Codec{Name: core.CodecPCMU, ClockRate: 8000}, 16000, tutk.CodecPCML, core.CodecPCML, 16000},
		{"PCMA 8k", tutk.CodecPCMA, core.Codec{Name: core.CodecPCMA, ClockRate: 8000}, 0, tutk.CodecPCML, core.CodecPCML, 8000},
		{"AAC 16k", tutk.CodecAACAlt, core.Codec{Name: core.CodecAAC, ClockRate: 16000}, 8000, tutk.CodecAACAlt, core.CodecAAC, 16000},
	}
	for _, tt := range tests {
		c := &Client{speakerRate: tt.reported}
		got, codec := c.speakerCodec(tt.mic, &tt.codec)
		if got != tt.want || codec.Name != tt.wantName || codec.ClockRate != tt.wantRate {
			t.Errorf("%s: 0x%02x %s", tt.name, got, codec)
		}
	}
}

func TestReportedSpeakerRate(t *testing.T) {
	for in, want := range map[string]uint32{
		`{"audioParm":{"sampleRate":"16000"}}`: 16000,
		`{"audioParm":{"sampleRate":8000}}`:    8000,
		`{"audioParm":{"sampleRate":"44100"}}`: 0,
		`{"audioParm":{}}`:                     0,
		`{"audioParm":"8000"}`:                 0,
		`{}`:                                   0,
	} {
		var info map[string]any
		if err := json.Unmarshal([]byte(in), &info); err != nil {
			t.Fatal(err)
		}
		if got := reportedSpeakerRate(info); got != want {
			t.Errorf("reportedSpeakerRate(%s) = %d, want %d", in, got, want)
		}
	}
}

// speakerConn records the speaker channel and the audio sent to it.
type speakerConn struct {
	packetConn
	on     bool
	starts int
	codec  byte
	audio  chan []byte
}

func (s *speakerConn) AVServStart() error       { s.on = true; s.starts++; return nil }
func (s *speakerConn) AVServStop() error        { s.on = false; return nil }
func (s *speakerConn) IsBackchannelReady() bool { return s.on }

func (s *speakerConn) AVSendAudioData(codec byte, payload []byte, _, _ uint32, _ uint8) error {
	s.codec = codec
	s.audio <- payload
	return nil
}

func TestTalkToMuLawCamera(t *testing.T) {
	sps := []byte{0, 0, 0, 1, 0x67, 0x42, 0xc0, 0x1e, 0xd9, 0x00, 0xa0, 0x47, 0xfe, 0xc8}
	conn := &speakerConn{audio: make(chan []byte, 8)}
	conn.packets = []*tutk.Packet{
		{Codec: tutk.CodecH264, Payload: sps},
		{Codec: tutk.CodecPCMU, Payload: make([]byte, 160), SampleRate: 8000, Channels: 1},
	}
	c := &Client{conn: conn, hasAudio: true, hasIntercom: true}
	medias, err := probe(c, FrameSize360P)
	if err != nil {
		t.Fatal(err)
	}
	p := &Producer{Connection: core.Connection{Medias: medias}, client: c}

	mic := &core.Media{Kind: core.KindAudio, Direction: core.DirectionRecvonly, Codecs: []*core.Codec{{Name: core.CodecPCMU, ClockRate: 8000}}}
	speaker := medias[len(medias)-1]
	in, out := transcode.MatchMedia(mic, speaker)
	if in == nil {
		t.Fatal("a browser microphone does not match the speaker")
	}

	talk := func() (a, b *core.Receiver) {
		a, b = core.NewReceiver(mic, in), core.NewReceiver(mic, in)
		for _, track := range []*core.Receiver{a, b} {
			if err := p.AddTrack(speaker, out, track); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	a, b := talk()

	// 0xFF is silence and 0x80 is the positive peak in mu-law.
	payload := bytes.Repeat([]byte{0xFF, 0x80}, 80)
	a.Input(&rtp.Packet{Payload: payload})
	got := <-conn.audio
	if conn.codec != tutk.CodecPCML || !bytes.Equal(got, bytes.Repeat([]byte{0, 0, 0x7C, 0x7D}, 80)) {
		t.Fatalf("codec 0x%02x, %d bytes: % x", conn.codec, len(got), got[:4])
	}

	a.Close()
	if p.StopUnusedTracks(); !conn.on || len(p.Senders) != 1 {
		t.Fatalf("on = %v, %d senders, want the second talker to stay", conn.on, len(p.Senders))
	}
	b.Close()
	if p.StopUnusedTracks(); conn.on || len(p.Senders) != 0 {
		t.Fatalf("on = %v, %d senders after the last talker", conn.on, len(p.Senders))
	}
	if want := c.buildK10010(MediaTypeReturnAudio, false); !bytes.Equal(conn.lastWrite, want) {
		t.Fatalf("last command % x, want % x", conn.lastWrite, want)
	}

	if talk(); !conn.on || conn.starts != 2 {
		t.Fatalf("on = %v, %d starts, want a new speaker channel", conn.on, conn.starts)
	}
}

type noChannelConn struct{ recordingConn }

func (*noChannelConn) AVServStart() error { return errors.New("no login") }

func TestStartIntercomFailureReleasesSpeaker(t *testing.T) {
	conn := &noChannelConn{}
	c := &Client{conn: conn}
	if err := c.StartIntercom(); err == nil {
		t.Fatal("no error")
	}
	if want := c.buildK10010(MediaTypeReturnAudio, false); !bytes.Equal(conn.lastWrite, want) {
		t.Fatalf("last command % x, want % x", conn.lastWrite, want)
	}
}
