package streams

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/core"
)

// speakerProducer is a camera that counts the releases of its speaker.
type speakerProducer struct {
	*backchannelTestProducer
	released int
}

func (p *speakerProducer) StopUnusedTracks() {
	if len(p.Senders) > 0 && !p.Senders[0].HasParent() {
		p.released++
	}
}

func TestPlayReleasesSpeaker(t *testing.T) {
	resetTestStreams(t)

	synctest.Test(t, func(t *testing.T) {
		cam := &speakerProducer{backchannelTestProducer: newReconnectTestProducer()}
		cam.Medias = append(cam.Medias, &core.Media{
			Kind: core.KindAudio, Direction: core.DirectionSendonly,
			Codecs: []*core.Codec{{Name: core.CodecPCML, ClockRate: 8000}},
		})
		HandleFunc("camera", func(string) (core.Producer, error) { return cam, nil })
		s := NewStream("camera:1")
		viewer := &backchannelTestProducer{done: make(chan struct{})}
		viewer.Medias = []*core.Media{{
			Kind: core.KindVideo, Direction: core.DirectionSendonly,
			Codecs: []*core.Codec{{Name: core.CodecH264, ClockRate: 90000}},
		}}
		if err := s.AddConsumer(viewer); err != nil {
			t.Fatal(err)
		}
		defer s.RemoveConsumer(viewer)

		clip := &clipProducer{done: make(chan struct{})}
		clip.Medias = []*core.Media{{
			Kind: core.KindAudio, Direction: core.DirectionRecvonly,
			Codecs: []*core.Codec{{Name: core.CodecPCML, ClockRate: 8000}},
		}}
		if err := s.Play(clip); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if len(cam.Senders) != 1 || cam.released != 0 {
			t.Fatalf("%d senders, %d releases during the clip", len(cam.Senders), cam.released)
		}

		close(clip.done)
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if cam.released != 1 {
			t.Fatalf("%d releases after the clip, want 1", cam.released)
		}
		if n := len(s.getProducers()); n != 1 {
			t.Fatalf("%d producers after the clip, want the camera only", n)
		}
	})
}

// clipProducer plays until done is closed.
type clipProducer struct {
	core.Connection
	done chan struct{}
}

func (p *clipProducer) Start() error {
	<-p.done
	return nil
}
