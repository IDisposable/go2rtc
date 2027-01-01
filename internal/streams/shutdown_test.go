package streams

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/core"
)

// blockedViewer does not return from Stop before release is closed.
type blockedViewer struct {
	testConsumer
	release chan struct{}
}

func (v *blockedViewer) Stop() error {
	<-v.release
	return nil
}

func TestStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		resetTestStreams(t)

		stopped := 0
		camera := &Producer{
			conn:     &cleanupTestProducer{onStop: func() { stopped++ }},
			state:    stateStart,
			workerID: 1,
		}
		viewer := &blockedViewer{release: make(chan struct{})}
		defer close(viewer.release)
		s := &Stream{producers: []*Producer{camera}, consumers: []core.Consumer{viewer}}
		streams["camera"], streams["alias"] = s, s

		HandleFunc("new", func(string) (core.Producer, error) {
			t.Error("a source was opened after Stop")
			return nil, errors.New("test")
		})
		ended := false
		OnShutdown(func() { ended = true })

		start := time.Now()
		Stop(3 * time.Second)
		if d := time.Since(start); d != 3*time.Second {
			t.Errorf("Stop returned after %s, want the timeout", d)
		}
		synctest.Wait()

		// The blocked viewer must not hold up the camera.
		if stopped != 1 || camera.conn != nil || camera.workerID != 2 {
			t.Errorf("camera stopped %d times, conn=%v, worker=%d", stopped, camera.conn, camera.workerID)
		}
		if !ended {
			t.Error("OnShutdown function did not run")
		}
		if err := s.AddConsumer(&testConsumer{}); !errors.Is(err, errDeleted) {
			t.Errorf("new viewer: %v", err)
		}
		if err := NewProducer("new:camera").Dial(); !errors.Is(err, errShutdown) {
			t.Errorf("new dial: %v", err)
		}
	})
}

// Stop must wait for a reconnect, which closes the connection it just opened.
func TestStopDuringReconnectDial(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		resetTestStreams(t)

		replacement := newReconnectTestProducer()
		HandleFunc("reconnect", func(string) (core.Producer, error) {
			time.Sleep(time.Second)
			return replacement, nil
		})
		p := &Producer{
			url:      "reconnect:camera",
			conn:     newReconnectTestProducer(),
			state:    stateStart,
			workerID: 1,
		}
		streams["camera"] = &Stream{producers: []*Producer{p}}
		go p.reconnect(1, 0)
		synctest.Wait()

		start := time.Now()
		Stop(10 * time.Second)
		if d := time.Since(start); d != time.Second {
			t.Errorf("Stop returned after %s, want the end of the dial", d)
		}
		select {
		case <-replacement.done:
		default:
			t.Error("the new connection is still open")
		}
	})
}
