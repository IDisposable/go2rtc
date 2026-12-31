package streams

import (
	"sync"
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

func newSpeakerProducer() *speakerProducer {
	cam := &speakerProducer{backchannelTestProducer: newReconnectTestProducer()}
	cam.Medias = append(cam.Medias, &core.Media{
		Kind: core.KindAudio, Direction: core.DirectionSendonly,
		Codecs: []*core.Codec{{Name: core.CodecPCML, ClockRate: 8000}},
	})
	return cam
}

func addTestViewer(t *testing.T, s *Stream) *backchannelTestProducer {
	t.Helper()
	viewer := &backchannelTestProducer{done: make(chan struct{})}
	viewer.Medias = []*core.Media{{
		Kind: core.KindVideo, Direction: core.DirectionSendonly,
		Codecs: []*core.Codec{{Name: core.CodecH264, ClockRate: 90000}},
	}}
	if err := s.AddConsumer(viewer); err != nil {
		t.Fatal(err)
	}
	return viewer
}

func playTestClip(t *testing.T, s *Stream) *clipProducer {
	t.Helper()
	clip := &clipProducer{done: make(chan struct{})}
	clip.Medias = []*core.Media{{
		Kind: core.KindAudio, Direction: core.DirectionRecvonly,
		Codecs: []*core.Codec{{Name: core.CodecPCML, ClockRate: 8000}},
	}}
	if err := s.Play(clip); err != nil {
		t.Fatal(err)
	}
	synctest.Wait()
	return clip
}

func TestPlayReleasesSpeaker(t *testing.T) {
	resetTestStreams(t)

	synctest.Test(t, func(t *testing.T) {
		cam := newSpeakerProducer()
		HandleFunc("camera", func(string) (core.Producer, error) { return cam, nil })
		s := NewStream("camera:1")
		viewer := addTestViewer(t, s)
		defer s.RemoveConsumer(viewer)

		clip := playTestClip(t, s)
		if len(cam.Senders) != 1 || cam.released != 0 {
			t.Fatalf("%d senders, %d releases during the clip", len(cam.Senders), cam.released)
		}

		clip.end()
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

func TestPlaySurvivesOtherViewers(t *testing.T) {
	resetTestStreams(t)

	synctest.Test(t, func(t *testing.T) {
		cam := newSpeakerProducer()
		HandleFunc("camera", func(string) (core.Producer, error) { return cam, nil })
		s := NewStream("camera:1")
		viewer := addTestViewer(t, s)

		clip := playTestClip(t, s)
		s.RemoveConsumer(addTestViewer(t, s))
		synctest.Wait()
		if clip.ended() {
			t.Fatal("the clip stopped when another viewer came and left")
		}

		// The camera stops with its last viewer, and the clip with it.
		s.RemoveConsumer(viewer)
		synctest.Wait()
		if !clip.ended() {
			t.Fatal("the clip plays on without a camera")
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if n := len(s.getProducers()); n != 1 {
			t.Fatalf("%d producers after the clip, want the camera only", n)
		}
	})
}

func TestPlayReplacesClip(t *testing.T) {
	resetTestStreams(t)

	synctest.Test(t, func(t *testing.T) {
		cam := newSpeakerProducer()
		HandleFunc("camera", func(string) (core.Producer, error) { return cam, nil })
		s := NewStream("camera:1")
		viewer := addTestViewer(t, s)
		defer s.RemoveConsumer(viewer)

		first := playTestClip(t, s)
		second := playTestClip(t, s)
		if !first.ended() {
			t.Fatal("the first clip plays on")
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if second.ended() {
			t.Fatal("the end of the first clip stopped the second")
		}
		second.end()
		time.Sleep(2 * time.Second)
	})
}

// clipProducer plays until it is stopped or end is called.
type clipProducer struct {
	core.Connection
	done chan struct{}
	once sync.Once
}

func (p *clipProducer) end() { p.once.Do(func() { close(p.done) }) }

func (p *clipProducer) ended() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

func (p *clipProducer) Stop() error {
	p.end()
	return p.Connection.Stop()
}

func (p *clipProducer) Start() error {
	<-p.done
	return nil
}
