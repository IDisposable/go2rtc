package wyze

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/tutk"
)

const (
	KCmdReplay         = 10150
	KCmdReplayResp     = 10151
	KCmdRecordInfo     = 10350
	KCmdRecordInfoResp = 10351
)

var (
	// ErrNoRecording is returned when the card has nothing at the start time.
	ErrNoRecording = errors.New("wyze: no recording at this time")
	// ErrNoCard is returned when the camera has no microSD card.
	ErrNoCard = errors.New("wyze: no microSD card")
	// ErrReplayInUse is returned when another session replays the card.
	ErrReplayInUse = errors.New("wyze: another replay is in progress")
)

const (
	// replayIdle ends a replay that sends nothing more. At the end of the
	// recordings the camera goes silent and does not say so.
	replayIdle = 5 * time.Second
	// replayGap is the longest step that the timestamps keep. The camera
	// skips a time without a recording.
	replayGap = time.Second
	// replayBusyWait is how long a start waits for another replay to end. A
	// seek closes one session and opens the next.
	replayBusyWait = 3 * time.Second
)

// replay filters and times the packets of a card replay. All times are Unix
// microseconds.
type replay struct {
	token      uint32
	end        int64 // 0 is the end of the recordings
	base, last int64
	lastAt     time.Time // when the last packet came

	probing bool
	probed  []*tutk.Packet // read by the probe, for the first reads after it
}

// accept reports whether pkt is from this replay, and sets its timestamp.
// Picture and sound use one base, so they stay in step. It returns io.EOF at
// the end of the replay.
func (r *replay) accept(pkt *tutk.Packet, now time.Time) (bool, error) {
	if pkt.Token != r.token {
		if now.Sub(r.lastAt) > replayIdle {
			return false, r.ended()
		}
		return false, nil
	}
	if r.end != 0 && pkt.Time >= r.end {
		if tutk.IsVideoCodec(pkt.Codec) {
			return false, r.ended()
		}
		return false, nil // the sound can be ahead of the picture
	}
	r.lastAt = now

	if r.base == 0 {
		r.base, r.last = pkt.Time, pkt.Time
	}
	if gap := pkt.Time - r.last; gap > replayGap.Microseconds() || gap < -replayGap.Microseconds() {
		r.base += gap
	}
	r.last = pkt.Time

	if pkt.Codec == tutk.CodecG726 {
		// The code says G.726, but the card has A-law.
		pkt.Codec = tutk.CodecPCMA
	}
	rate := int64(90000)
	if tutk.IsAudioCodec(pkt.Codec) {
		rate = int64(pkt.SampleRate)
	}
	pkt.Timestamp = uint32(max(pkt.Time-r.base, 0) * rate / 1_000_000)
	return true, nil
}

// ended is the error at the end of the replay. A replay with no packet had no
// recording: the camera accepts a start in a minute that it recorded in part.
func (r *replay) ended() error {
	if r.base == 0 {
		return ErrNoRecording
	}
	return io.EOF
}

// StartReplay makes the camera send the recordings of its card from start
// until end in place of the live video of this session. Other sessions keep
// the live video. A zero end is the end of the recordings.
func (c *Client) StartReplay(start, end time.Time) error {
	token := uint32(start.Unix())
	deadline := time.Now().Add(replayBusyWait)
	for {
		err := c.sendReplay(true, token, 5*time.Second)
		if err == nil {
			break
		}
		if !errors.Is(err, ErrReplayInUse) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(500 * time.Millisecond)
	}

	r := &replay{token: token, lastAt: time.Now()}
	if !end.IsZero() {
		r.end = end.UnixMicro()
	}
	c.replay = r
	return nil
}

func (c *Client) sendReplay(on bool, at uint32, timeout time.Duration) error {
	const video = 1
	p := binary.LittleEndian.AppendUint32([]byte{onOff(on), video}, at)
	b, err := c.SendControlWait(KCmdReplay, KCmdReplayResp, p, timeout)
	if err != nil {
		return err
	}
	return replayResult(c.extractHL(b))
}

func replayResult(hl []byte) error {
	_, p, ok := tutk.ParseHL(hl)
	if !ok || len(p) < 1 {
		return errors.New("wyze: replay: short reply")
	}
	switch p[0] {
	case 1:
		return nil
	case 2:
		return ErrReplayInUse
	case 3:
		return ErrNoCard
	case 4:
		return ErrNoRecording
	}
	return fmt.Errorf("wyze: replay: result %d", p[0])
}

// readReplay is ReadPacket during a replay.
func (c *Client) readReplay() (*tutk.Packet, error) {
	r := c.replay
	if !r.probing && len(r.probed) > 0 {
		pkt := r.probed[0]
		r.probed = r.probed[1:]
		return pkt, nil
	}
	for {
		pkt, err := c.conn.AVRecvFrameData()
		if errors.Is(err, os.ErrDeadlineExceeded) && time.Since(r.lastAt) > replayIdle {
			return nil, r.ended()
		}
		if err != nil || pkt == nil {
			return nil, err
		}
		ok, err := r.accept(pkt, time.Now())
		if err != nil {
			return nil, err
		}
		if ok {
			if r.probing {
				r.probed = append(r.probed, pkt)
			}
			return pkt, nil
		}
	}
}

// NewReplay dials the camera and returns a producer of the recordings from
// start until end. Start returns io.EOF when the replay ends.
func NewReplay(rawURL string, start, end time.Time) (*Producer, error) {
	prod, err := DialControl(rawURL)
	if err != nil {
		return nil, err
	}
	c := prod.client
	c.hasIntercom = false // no talk in a replay
	if err = c.StartReplay(start, end); err == nil {
		c.replay.probing = true
		prod.Medias, err = probe(c, 0)
		c.replay.probing = false
		if errors.Is(err, ErrNoRecording) {
			err = ErrNoRecording
		}
	}
	if err != nil {
		_ = prod.Stop()
		return nil, err
	}
	return prod, nil
}

// RecordedRange is a time with recordings on the card, in Unix seconds. End
// is the first second after it.
type RecordedRange struct {
	Start int64 `json:"start"`
	End   int64 `json:"end"`
}

// RecordedMinutes is the time that one GetRecordings call covers.
const RecordedMinutes = 720

// GetRecordings returns the recorded minutes in the 12 hours from start,
// which must be a full hour.
func (c *Client) GetRecordings(start time.Time) ([]RecordedRange, error) {
	// Only these starts are tested on a camera.
	if start.Unix()%3600 != 0 {
		return nil, fmt.Errorf("wyze: recordings: start %d is not a full hour", start.Unix())
	}
	const minutes = 1
	p := binary.LittleEndian.AppendUint32([]byte{1, minutes}, uint32(start.Unix()))
	p = binary.LittleEndian.AppendUint16(p, RecordedMinutes)
	b, err := c.SendControlWait(KCmdRecordInfo, KCmdRecordInfoResp, p, 5*time.Second)
	if err != nil {
		return nil, err
	}
	return parseRecordings(c.extractHL(b))
}

func (p *Producer) GetRecordings(start time.Time) ([]RecordedRange, error) {
	return p.client.GetRecordings(start)
}

// parseRecordings reads a K10351 payload: 1, the kind, the card status (1 is
// ready), the start (u32), the number of minutes (u16), the number of bytes
// (u16) and a bitmap with the first minute in the lowest bit.
func parseRecordings(hl []byte) ([]RecordedRange, error) {
	_, p, ok := tutk.ParseHL(hl)
	if ok && len(p) >= 3 && p[2] != 1 {
		return nil, ErrNoCard
	}
	if !ok || len(p) < 11 {
		return nil, errors.New("wyze: recordings: short reply")
	}
	start := int64(binary.LittleEndian.Uint32(p[3:]))
	bits := p[11:min(len(p), 11+int(binary.LittleEndian.Uint16(p[9:])))]

	ranges := []RecordedRange{}
	for i := range len(bits) * 8 {
		if bits[i/8]>>(i%8)&1 == 0 {
			continue
		}
		at := start + int64(i)*60
		if n := len(ranges); n > 0 && ranges[n-1].End == at {
			ranges[n-1].End += 60
		} else {
			ranges = append(ranges, RecordedRange{at, at + 60})
		}
	}
	return ranges, nil
}
