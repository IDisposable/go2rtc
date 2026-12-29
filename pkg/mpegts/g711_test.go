package mpegts

import (
	"bytes"
	"io"
	"slices"
	"testing"

	"github.com/AlexxIT/go2rtc/pkg/core"
)

func TestG711Producer(t *testing.T) {
	rate16k := append(slices.Clone(g711Info), 0, 0, 0x3E, 0x80)
	for _, test := range []struct {
		streamType byte
		info       []byte
		name       string
		rate       uint32
	}{
		{StreamTypePCMATapo, nil, core.CodecPCMA, 8000},
		{StreamTypePCMUTapo, nil, core.CodecPCMU, 8000},
		{StreamTypePCMATapo, rate16k, core.CodecPCMA, 16000},
		{StreamTypePCMUTapo, rate16k, core.CodecPCMU, 16000},
		{StreamTypePCMUTapo, rate16k[:8], core.CodecPCMU, 8000},                                // short
		{StreamTypePCMUTapo, append(slices.Clone(g711Info), 0, 0, 0, 0), core.CodecPCMU, 8000}, // no rate
	} {
		muxer := NewMuxer()
		pid := muxer.AddTrack(test.streamType, test.rate)

		section := []byte{
			0x02, 0xB0, byte(18 + len(test.info)), 0x00, 0x01, 0xC1, 0x00, 0x00,
			0xFF, 0xFF, 0xF0, 0x00,
			test.streamType, 0xE0 | byte(pid>>8), byte(pid), 0xF0, byte(len(test.info)),
		}
		section = append(section, test.info...)
		section = append(section, 0, 0, 0, 0) // CRC

		stream := slices.Concat(testPATPacket(), testPSIPacket(pmtPID, section))
		payload := bytes.Repeat([]byte{0x7E}, 320)
		stream = append(stream, muxer.GetPayload(pid, 0, payload)...)
		stream = append(stream, muxer.GetPayload(pid, 320, payload)...)

		prod, err := Open(bytes.NewReader(stream))
		if err != nil {
			t.Fatal(err)
		}
		if len(prod.Medias) != 1 {
			t.Fatalf("%d medias, want 1", len(prod.Medias))
		}
		codec := prod.Medias[0].Codecs[0]
		if codec.Name != test.name || codec.ClockRate != test.rate {
			t.Errorf("type %#x, info %x: codec %s", test.streamType, test.info, codec)
		}

		track, err := prod.GetTrack(prod.Medias[0], codec)
		if err != nil {
			t.Fatal(err)
		}
		var packets []*core.Packet
		track.Input = func(pkt *core.Packet) { packets = append(packets, pkt) }
		if err = prod.Start(); err != io.EOF {
			t.Fatal(err)
		}
		if len(packets) != 2 || packets[1].Timestamp-packets[0].Timestamp != 320 || !bytes.Equal(packets[1].Payload, payload) {
			t.Errorf("type %#x, rate %d: packets %+v", test.streamType, test.rate, packets)
		}
	}
}
