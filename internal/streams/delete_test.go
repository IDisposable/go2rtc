package streams

import (
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/AlexxIT/go2rtc/pkg/core"
)

// deleteTestViewer is a consumer that takes the video and counts its stops.
type deleteTestViewer struct {
	core.Connection
	stops atomic.Int32
}

func newDeleteTestViewer() *deleteTestViewer {
	return &deleteTestViewer{Connection: core.Connection{Medias: []*core.Media{{
		Kind: core.KindVideo, Direction: core.DirectionSendonly,
		Codecs: []*core.Codec{{Name: core.CodecH264, ClockRate: 90000}},
	}}}}
}

func (v *deleteTestViewer) AddTrack(media *core.Media, codec *core.Codec, track *core.Receiver) error {
	sender := core.NewSender(media, codec)
	sender.Handler = func(*core.Packet) {}
	sender.HandleRTP(track)
	v.Senders = append(v.Senders, sender)
	return nil
}

func (v *deleteTestViewer) Stop() error {
	v.stops.Add(1)
	return v.Connection.Stop()
}

// A viewer of a deleted stream would keep the camera awake: the producer
// connects again for as long as it has a consumer.
func TestDeleteDisconnectsConsumers(t *testing.T) {
	resetTestStreams(t)

	synctest.Test(t, func(t *testing.T) {
		dials := 0
		cam := newReconnectTestProducer()
		HandleFunc("deletetest", func(string) (core.Producer, error) {
			dials++
			return cam, nil
		})
		s, err := New("camera", "deletetest:camera")
		if err != nil {
			t.Fatal(err)
		}
		streams["alias"] = s
		viewers := []*deleteTestViewer{newDeleteTestViewer(), newDeleteTestViewer()}
		for _, v := range viewers {
			if err := s.AddConsumer(v); err != nil {
				t.Fatal(err)
			}
		}

		Delete("camera")
		synctest.Wait()
		if viewers[0].stops.Load() != 0 || !s.producers[0].started() {
			t.Fatal("viewer disconnected while the stream has another name")
		}

		Delete("alias")
		synctest.Wait()
		for i, v := range viewers {
			if v.stops.Load() != 1 {
				t.Errorf("viewer %d stopped %d times, want 1", i, v.stops.Load())
			}
			s.RemoveConsumer(v) // its handler does this when it returns
		}
		select {
		case <-cam.done:
		default:
			t.Error("the camera connection is still open")
		}

		// A handler that got the stream before the delete.
		if err := s.AddConsumer(newDeleteTestViewer()); !errors.Is(err, errDeleted) {
			t.Errorf("AddConsumer = %v, want %v", err, errDeleted)
		}
		if dials != 1 {
			t.Errorf("%d dials, want 1", dials)
		}
	})
}

// A stream can go away while a new consumer waits for the camera.
func TestDeleteDuringDial(t *testing.T) {
	resetTestStreams(t)

	synctest.Test(t, func(t *testing.T) {
		cam := newReconnectTestProducer()
		HandleFunc("deletetest", func(string) (core.Producer, error) {
			Delete("camera")
			synctest.Wait()
			return cam, nil
		})
		s, err := New("camera", "deletetest:camera")
		if err != nil {
			t.Fatal(err)
		}
		v := newDeleteTestViewer()
		if err := s.AddConsumer(v); !errors.Is(err, errDeleted) {
			t.Errorf("AddConsumer = %v, want %v", err, errDeleted)
		}
		synctest.Wait()
		if v.stops.Load() != 1 || len(s.consumers) != 0 || s.producers[0].conn != nil {
			t.Errorf("stops %d, consumers %d, connection %v", v.stops.Load(), len(s.consumers), s.producers[0].conn)
		}
	})
}

// A replaced stream keeps its viewers on the old source.
func TestReplaceKeepsConsumers(t *testing.T) {
	resetTestStreams(t)

	synctest.Test(t, func(t *testing.T) {
		HandleFunc("deletetest", func(string) (core.Producer, error) { return newReconnectTestProducer(), nil })
		s, err := New("camera", "deletetest:1")
		if err != nil {
			t.Fatal(err)
		}
		v := newDeleteTestViewer()
		if err := s.AddConsumer(v); err != nil {
			t.Fatal(err)
		}
		if _, err := New("camera", "deletetest:2"); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if v.stops.Load() != 0 || !s.producers[0].started() {
			t.Error("viewer lost its source")
		}
		s.RemoveConsumer(v)
	})
}
