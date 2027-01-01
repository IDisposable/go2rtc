package streams

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/core"
)

// stallTest runs a camera whose video stops after 5 s while its sound goes on.
// It returns the number of connections and of video packets that a viewer got,
// and if the first connection was closed before the end.
func stallTest(t *testing.T, source string, watched bool, d time.Duration) (dials, packets int, firstClosed bool) {
	synctest.Test(t, func(t *testing.T) {
		resetTestStreams(t)

		var first *backchannelTestProducer
		end := make(chan struct{})
		defer close(end)

		HandleFunc("camera", func(string) (core.Producer, error) {
			dials++
			conn := newReconnectTestProducer()
			conn.Medias = append(conn.Medias, &core.Media{
				Kind:      core.KindAudio,
				Direction: core.DirectionRecvonly,
				Codecs:    []*core.Codec{{Name: core.CodecPCMU, ClockRate: 8000}},
			})
			var tracks []*core.Receiver
			for _, media := range conn.Medias {
				track, err := conn.GetTrack(media, media.Codecs[0])
				if err != nil {
					t.Error(err)
				}
				tracks = append(tracks, track)
			}
			video, stops := tracks[0], dials == 1
			if stops {
				first = conn
			}
			go func() {
				for i := 0; ; i++ {
					select {
					case <-end:
						return
					case <-conn.done:
						return
					case <-time.After(time.Second):
					}
					tracks[1].WriteRTP(&core.Packet{})
					if !stops || i < 5 {
						video.WriteRTP(&core.Packet{})
					}
				}
			}()
			return conn, nil
		})

		p := NewProducer(source)
		if err := p.Dial(); err != nil {
			t.Fatal(err)
		}
		for i, media := range p.GetMedias() {
			track, err := p.GetTrack(media, media.Codecs[0])
			if err != nil {
				t.Fatal(err)
			}
			if i == 0 && !watched {
				continue
			}
			viewer := core.NewSender(media, track.Codec)
			if i == 0 {
				viewer.Handler = func(*core.Packet) { packets++ }
			} else {
				viewer.Handler = func(*core.Packet) {}
			}
			viewer.HandleRTP(track)
			defer viewer.Close()
		}
		p.start()
		time.Sleep(d)
		select {
		case <-first.done:
			firstClosed = true
		default:
		}
		p.shutdown()
		synctest.Wait()
	})
	return
}

func TestStallReconnects(t *testing.T) {
	// 5 packets, no video from 5 s to 16 s, then the second connection.
	dials, packets, firstClosed := stallTest(t, "camera:1#stall=10", true, 30500*time.Millisecond)
	if dials != 2 {
		t.Errorf("%d connections, want 2", dials)
	}
	if packets < 15 || packets > 20 {
		t.Errorf("the viewer got %d video packets, want 5 and about 14 more", packets)
	}
	if !firstClosed {
		t.Error("the first connection is still open")
	}
}

func TestStallNeedsParam(t *testing.T) {
	if dials, _, _ := stallTest(t, "camera:1", true, time.Minute); dials != 1 {
		t.Errorf("%d connections, want 1", dials)
	}
}

// Nobody waits for the video of a stream that has only audio viewers.
func TestStallNeedsVideoViewer(t *testing.T) {
	if dials, _, _ := stallTest(t, "camera:1#stall=10", false, time.Minute); dials != 1 {
		t.Errorf("%d connections, want 1", dials)
	}
}
