package streams

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/core"
	"github.com/AlexxIT/go2rtc/pkg/transcode"
)

type state byte

const (
	stateNone state = iota
	stateMedias
	stateTracks
	stateStart
	stateReconnect
	stateExternal
	stateInternal
)

type Producer struct {
	core.Listener

	url      string
	template string

	conn      core.Producer
	receivers []*core.Receiver
	senders   []*core.Receiver

	state    state
	mu       sync.Mutex
	workerID int

	// reconnects counts the dials that run without mu. Add holds mu.
	reconnects sync.WaitGroup

	// orphaned reports that the connection which an internal producer plays
	// to is gone. It is nil when Play stops the producer itself.
	orphaned func() bool

	// failedDials counts the dials that returned an error and dialErr
	// keeps the last error. Both are written with mu held.
	failedDials atomic.Uint64
	dialErr     error

	// lastErr is the error of the last dial or reconnect and lastErrAt its
	// time. A connection clears it. Both use infoMu.
	lastErr   error
	lastErrAt time.Time

	// lingerUntil is when a producer that lost its last consumer stops. It
	// is zero while the producer has consumers. Written with mu held.
	lingerUntil time.Time
	lingerTimer *time.Timer

	// infoMu protects url, conn and lastErr for readers that must not wait
	// for Dial or reconnect. Connection writes also hold mu.
	infoMu sync.Mutex
}

const SourceTemplate = "{input}"

var errReconnecting = errors.New("producer reconnecting")

func (p *Producer) started() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state == stateStart
}

func NewProducer(source string) *Producer {
	if strings.Contains(source, SourceTemplate) {
		return &Producer{template: source}
	}

	return &Producer{url: source}
}

func (p *Producer) source() string {
	p.infoMu.Lock()
	defer p.infoMu.Unlock()
	return p.url
}

func (p *Producer) connection() core.Producer {
	p.infoMu.Lock()
	defer p.infoMu.Unlock()
	return p.conn
}

func (p *Producer) internalConnection() core.Producer {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state == stateInternal {
		return p.conn
	}
	return nil
}

// setConnection is called with p.mu held.
func (p *Producer) setConnection(conn core.Producer) {
	p.infoMu.Lock()
	p.conn = conn
	p.infoMu.Unlock()
}

// setDialResult keeps the error of a dial for the API, or nil.
func (p *Producer) setDialResult(err error) {
	p.infoMu.Lock()
	p.lastErr, p.lastErrAt = err, time.Now()
	p.infoMu.Unlock()
}

func (p *Producer) SetSource(s string) {
	p.infoMu.Lock()
	defer p.infoMu.Unlock()
	if p.template == "" {
		p.url = s
	} else {
		p.url = strings.Replace(p.template, SourceTemplate, s, 1)
	}
}

func (p *Producer) Dial() error {
	failed := p.failedDials.Load()

	p.mu.Lock()
	defer p.mu.Unlock()

	// Let new consumers try other producers instead of waiting for reconnect.
	if p.state == stateReconnect {
		return errReconnecting
	}

	if p.state == stateNone {
		// A caller that waited for a dial that failed gets its error. It
		// does not dial again, so callers cannot queue without limit
		// behind a slow source that does not answer.
		if p.failedDials.Load() != failed {
			return p.dialErr
		}

		conn, err := GetProducer(p.source())
		p.setDialResult(err)
		if err != nil {
			p.dialErr = err
			p.failedDials.Add(1)
			return err
		}

		p.setConnection(conn)
		p.state = stateMedias
	}

	return nil
}

func (p *Producer) GetMedias() []*core.Media {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.conn == nil || p.state == stateReconnect {
		return nil
	}

	return p.conn.GetMedias()
}

func (p *Producer) GetTrack(media *core.Media, codec *core.Codec) (*core.Receiver, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.state == stateReconnect {
		return nil, errReconnecting
	}

	if p.state == stateNone {
		return nil, errors.New("get track from none state")
	}

	for _, track := range p.receivers {
		if track.Codec == codec {
			return track, nil
		}
	}

	track, err := p.conn.GetTrack(media, codec)
	if err != nil {
		return nil, err
	}

	p.receivers = append(p.receivers, track)

	if p.state == stateMedias {
		p.state = stateTracks
	}

	return track, nil
}

func (p *Producer) AddTrack(media *core.Media, codec *core.Codec, track *core.Receiver) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.state == stateReconnect {
		return errReconnecting
	}

	if p.state == stateNone {
		return errors.New("add track from none state")
	}

	if err := p.conn.(core.Consumer).AddTrack(media, codec, track); err != nil {
		return err
	}

	p.senders = append(p.senders, track)

	if p.state == stateMedias {
		p.state = stateTracks
	}

	return nil
}

func (p *Producer) MarshalJSON() ([]byte, error) {
	p.infoMu.Lock()
	conn, source := p.conn, p.url
	lastErr, lastErrAt := p.lastErr, p.lastErrAt
	p.infoMu.Unlock()

	b := []byte(`{}`)
	if conn != nil {
		// Do not hold the producer lock while calling another marshaler.
		var err error
		if b, err = json.Marshal(conn); err != nil || b[0] != '{' {
			return b, err
		}
	}

	if !bytes.Contains(b, []byte(`"url":`)) {
		// go2rtc-client 0.4.0, used by Home Assistant, requires a "url" field
		// for every producer in the /api/streams response. A missing field
		// causes deserialization of the entire streams list to fail, preventing
		// Home Assistant from opening even unrelated camera streams.
		// https://github.com/home-assistant-libs/python-go2rtc-client/blob/0.4.0/go2rtc_client/models.py
		b = appendField(b, "url", source)
	}
	if lastErr != nil {
		b = appendField(b, "error", lastErr.Error())
		b = appendField(b, "error_time", lastErrAt.Format(time.RFC3339Nano))
	}
	return b, nil
}

// appendField adds a string to the JSON object b.
func appendField(b []byte, key, value string) []byte {
	b = b[:len(b)-1]
	if len(b) > 1 {
		b = append(b, ',')
	}
	v, _ := json.Marshal(value)
	b = append(b, '"')
	b = append(b, key...)
	b = append(b, `":`...)
	b = append(b, v...)
	return append(b, '}')
}

// internals

func (p *Producer) start() {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.state != stateTracks {
		return
	}

	log.Debug().Msgf("[streams] start producer url=%s", p.source())

	p.state = stateStart
	p.workerID++

	go p.worker(p.conn, p.workerID)
}

func (p *Producer) worker(conn core.Producer, workerID int) {
	// TODO: fix reconnect logic https://github.com/AlexxIT/go2rtc/pull/2728
	started := time.Now()
	ended := make(chan struct{})
	if stall := sourceSeconds(p.source(), "stall"); stall > 0 {
		go p.watchVideo(workerID, stall, ended)
	}
	err := conn.Start()
	close(ended)

	p.mu.Lock()
	if p.workerID != workerID {
		p.mu.Unlock()
		return
	}
	if !p.lingerUntil.IsZero() && !p.usedLocked() {
		// The connection ended with no consumer left to reconnect for.
		p.stopLocked()
		p.mu.Unlock()
		return
	}
	p.state = stateReconnect
	p.mu.Unlock()

	if err != nil {
		log.Warn().Err(err).Str("url", p.source()).Caller().Send()
	}

	// Prevent a busy reconnect loop when Start returns immediately.
	// Do not delay reconnecting a previously running producer.
	if delay := time.Second - time.Since(started); delay > 0 {
		time.Sleep(delay)
	}

	p.reconnect(workerID, 0)
}

// watchVideo opens a new connection when a viewer waits for video and none
// arrives for the stall time. Some cameras stop the video and go on with the
// sound, so the connection itself does not time out. The old connection stays
// open until the new one is ready, and the viewers stay too.
func (p *Producer) watchVideo(workerID int, stall time.Duration, ended <-chan struct{}) {
	started := time.Now()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()

	for {
		select {
		case <-ended:
			return
		case <-tick.C:
		}
		if time.Since(started) < stall {
			continue
		}

		p.mu.Lock()
		if p.workerID != workerID || p.state != stateStart {
			p.mu.Unlock()
			return
		}
		if !p.videoStalledLocked(stall) {
			p.mu.Unlock()
			continue
		}
		p.workerID++ // the worker of the old connection ends without a reconnect
		workerID = p.workerID
		p.mu.Unlock()

		log.Warn().Str("url", p.source()).Msgf("[streams] no video for %s, reconnect", stall)
		p.reconnect(workerID, 0)
		return
	}
}

// videoStalledLocked reports whether viewers have video tracks and none of
// them got a packet in the last d. Caller holds p.mu.
func (p *Producer) videoStalledLocked(d time.Duration) bool {
	watched := false
	for _, track := range p.receivers {
		if track.Codec.Kind() != core.KindVideo {
			continue
		}
		if track.Active(d) {
			return false
		}
		watched = watched || len(track.Senders()) > 0
	}
	return watched
}

func (p *Producer) reconnect(workerID, retry int) {
	p.mu.Lock()

	source := p.source()
	if p.workerID != workerID {
		p.mu.Unlock()
		log.Trace().Msgf("[streams] stop reconnect url=%s", source)
		return
	}

	// Keep the old tracks, but allow negotiation and cleanup to proceed
	// while opening the replacement (which may itself consume this stream).
	p.state = stateReconnect
	p.reconnects.Add(1)
	p.mu.Unlock()
	defer p.reconnects.Done()

	log.Debug().Msgf("[streams] retry=%d to url=%s", retry, source)
	conn, err := GetProducer(source)

	// The last consumer may have left while the producer lock was released.
	p.mu.Lock()
	if p.workerID != workerID {
		p.mu.Unlock()
		if conn != nil {
			_ = conn.Stop()
		}
		return
	}
	defer p.mu.Unlock()

	p.setDialResult(err)
	if err != nil {
		log.Debug().Msgf("[streams] producer=%s", err)

		timeout := time.Minute
		if retry < 5 {
			timeout = time.Second
		} else if retry < 10 {
			timeout = time.Second * 5
		} else if retry < 20 {
			timeout = time.Second * 10
		}

		time.AfterFunc(timeout, func() {
			p.reconnect(workerID, retry+1)
		})
		return
	}

	// Do not restore backchannel tracks from disconnected consumers.
	// Otherwise a reconnect may reserve the camera speaker again.
	p.pruneSenders()

	for _, media := range conn.GetMedias() {
		switch media.Direction {
		case core.DirectionRecvonly:
			for i, receiver := range p.receivers {
				codec := media.MatchCodec(receiver.Codec)
				if codec == nil {
					continue
				}

				track, err := conn.GetTrack(media, codec)
				if err != nil {
					continue
				}

				receiver.Replace(track)
				p.receivers[i] = track
				break
			}

		case core.DirectionSendonly:
			for _, sender := range p.senders {
				// The saved receiver still describes the input format. Select
				// an output codec again using the new connection's media.
				codec := transcode.MatchCodec(media, sender.Codec)
				if codec == nil {
					continue
				}

				_ = conn.(core.Consumer).AddTrack(media, codec, sender)
			}
		}
	}

	// stop previous connection after moving tracks (fix ghost exec/ffmpeg)
	_ = p.conn.Stop()

	// Publish the replacement only after restoring the old tracks.
	p.setConnection(conn)
	p.state = stateStart

	go p.worker(conn, workerID)
}

// pruneSenders forgets backchannel tracks that no longer have downstream senders.
// The producer may outlive the consumer, for example during continuous recording.
// Caller holds p.mu.
func (p *Producer) pruneSenders() {
	p.senders = slices.DeleteFunc(p.senders, func(track *core.Receiver) bool {
		return len(track.Senders()) == 0
	})
}

// stopUnused checks and stops the producer under the same lock as reconnect,
// which can replace receivers and restore backchannel tracks.
func (p *Producer) stopUnused() {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.stopUnusedLocked(p.stopUnused)
}

// stopUnusedLocked calls recheck when the linger time of the producer ends.
// Without recheck the producer does not linger.
// Caller holds p.mu.
func (p *Producer) stopUnusedLocked(recheck func()) {
	if p.state == stateInternal {
		// Viewers do not use a clip. Play removes it when it ends.
		if p.orphaned != nil && p.orphaned() {
			_ = p.conn.Stop()
		}
		return
	}

	// Clean up disconnected microphones even if the stream still has viewers.
	p.pruneSenders()

	// TODO: Replace this workaround with proper track lifecycle management.
	// Currently used to release unused RTSP backchannel sessions.
	if conn, ok := p.conn.(interface{ StopUnusedTracks() }); ok {
		conn.StopUnusedTracks()
	}

	if p.usedLocked() {
		p.stopLingerLocked()
		return
	}

	if p.lingerLocked(recheck) {
		return
	}

	p.stopLocked()
}

// Caller holds p.mu.
func (p *Producer) usedLocked() bool {
	// An active backchannel alone is enough to keep the producer running.
	if len(p.senders) > 0 {
		return true
	}

	return slices.ContainsFunc(p.receivers, func(track *core.Receiver) bool {
		return len(track.Senders()) > 0
	})
}

const (
	// lingerCheck is the interval of the checks during a linger.
	lingerCheck = time.Second

	// lingerStall is how long a lingering producer may receive nothing.
	lingerStall = 2 * time.Second
)

// receivingLocked reports whether video arrives, or any media for a producer
// without video. Caller holds p.mu.
func (p *Producer) receivingLocked() bool {
	var video, active, activeVideo bool
	for _, track := range p.receivers {
		ok := track.Active(lingerStall)
		active = active || ok
		if track.Codec.Kind() == core.KindVideo {
			video = true
			activeVideo = activeVideo || ok
		}
	}
	if video {
		return activeVideo
	}
	return active
}

// lingerLocked reports whether an unused producer keeps its connection for
// now. Only a running producer that receives media lingers: a new viewer of a
// frozen camera needs a new connection. Caller holds p.mu.
func (p *Producer) lingerLocked(recheck func()) bool {
	if p.state != stateStart || recheck == nil || !p.receivingLocked() {
		return false
	}

	if p.lingerUntil.IsZero() {
		delay := sourceSeconds(p.source(), "linger")
		if delay <= 0 {
			return false
		}
		log.Debug().Msgf("[streams] linger %s url=%s", delay, p.source())
		p.lingerUntil = time.Now().Add(delay)
	}

	left := time.Until(p.lingerUntil)
	if left <= 0 {
		return false
	}

	if p.lingerTimer != nil {
		p.lingerTimer.Stop()
	}
	p.lingerTimer = time.AfterFunc(min(left, lingerCheck), recheck)
	return true
}

// Caller holds p.mu.
func (p *Producer) stopLingerLocked() {
	if p.lingerTimer != nil {
		p.lingerTimer.Stop()
	}
	p.lingerTimer = nil
	p.lingerUntil = time.Time{}
}

// sourceSeconds returns a param of a source, such as `#linger=15`, that is a
// number of seconds.
func sourceSeconds(source, param string) time.Duration {
	_, rawQuery, _ := strings.Cut(source, "#")
	seconds, _ := strconv.Atoi(ParseQuery(rawQuery).Get(param))
	return time.Duration(seconds) * time.Second
}

// Caller holds p.mu.
func (p *Producer) stopLocked() {
	p.stopLingerLocked()

	switch p.state {
	case stateExternal:
		log.Trace().Msgf("[streams] skip stop external producer")
		return
	case stateNone:
		log.Trace().Msgf("[streams] skip stop none producer")
		return
	case stateStart, stateReconnect:
		// Invalidate both the running worker and any pending reconnect.
		p.workerID++
	}

	log.Debug().Msgf("[streams] stop producer url=%s", p.source())

	if p.conn != nil {
		_ = p.conn.Stop()
		p.setConnection(nil)
	}

	p.state = stateNone
	p.receivers = nil
	p.senders = nil
}
