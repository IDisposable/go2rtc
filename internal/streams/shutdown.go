package streams

import (
	"context"
	"errors"
	"sync"
	"time"
)

var errShutdown = errors.New("streams: go2rtc stops")

// shutdown is done after Stop. No source opens after that.
var shutdown, cancelShutdown = context.WithCancel(context.Background())

// OnShutdown runs f when go2rtc stops. A source that can open for a long time
// uses it to end early. Call cancel when the source is open.
func OnShutdown(f func()) (cancel func() bool) {
	return context.AfterFunc(shutdown, f)
}

// Stop ends all streams, so that each camera gets the end of its session. It
// returns after the timeout if a source or a viewer does not stop.
func Stop(timeout time.Duration) {
	cancelShutdown()

	unique := map[*Stream]struct{}{} // a stream can have several names
	for _, stream := range snapshot() {
		unique[stream] = struct{}{}
	}

	var wg sync.WaitGroup
	for stream := range unique {
		wg.Go(stream.shutdown)
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(timeout):
		log.Warn().Msgf("[streams] not all streams stopped after %s", timeout)
	}
}

func (s *Stream) shutdown() {
	// A viewer that blocks must not delay the producers.
	var wg sync.WaitGroup
	wg.Go(s.disconnect)
	for _, producer := range s.getProducers() {
		wg.Go(producer.shutdown)
	}
	wg.Wait()
}

func (p *Producer) shutdown() {
	p.mu.Lock()
	p.stopLocked()
	p.mu.Unlock()

	// A reconnect closes its new connection when it finds the producer stopped.
	p.reconnects.Wait()
}
