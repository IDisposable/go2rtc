package wyze

import (
	"bytes"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AlexxIT/go2rtc/internal/streams"
	"github.com/AlexxIT/go2rtc/pkg/core"
	"github.com/AlexxIT/go2rtc/pkg/h264"
	"github.com/AlexxIT/go2rtc/pkg/h264/annexb"
	"github.com/AlexxIT/go2rtc/pkg/wyze"
)

// fakeReplay sends three keyframes and A-law sound, then ends.
type fakeReplay struct {
	core.Connection
	keyframe []byte
}

func newFakeReplay(t *testing.T) *fakeReplay {
	sps, err := base64.StdEncoding.DecodeString("J00AKedAPAET8s1AQEB8AAADAAQAAAMAoMkABpeAAnjX//Ao")
	if err != nil {
		t.Fatal(err)
	}
	var b []byte
	for _, nalu := range [][]byte{sps, {0x68, 0xee, 0x3c, 0x80}, {0x65, 1, 2, 3}} {
		b = append(append(b, 0, 0, 0, 1), nalu...)
	}
	f := &fakeReplay{keyframe: annexb.EncodeToAVCC(b)}
	f.Medias = []*core.Media{
		{Kind: core.KindVideo, Direction: core.DirectionRecvonly, Codecs: []*core.Codec{h264.AVCCToCodec(f.keyframe)}},
		{Kind: core.KindAudio, Direction: core.DirectionRecvonly, Codecs: []*core.Codec{{Name: core.CodecPCMA, ClockRate: 16000, Channels: 1}}},
	}
	return f
}

func (f *fakeReplay) Start() error {
	for i := range uint32(3) {
		for _, r := range f.Receivers {
			p := &core.Packet{Payload: f.keyframe}
			p.Timestamp = i * 4500
			if r.Codec.IsAudio() {
				p.Payload, p.Timestamp = bytes.Repeat([]byte{0xd5}, 800), i*800
			}
			r.WriteRTP(p)
		}
	}
	return io.EOF
}

func TestHandleReplay(t *testing.T) {
	streams.HandleFunc("wyze", func(string) (core.Producer, error) { return nil, io.EOF })
	if _, err := streams.New("sdcam", "wyze://192.0.2.1?uid=x"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { streams.Delete("sdcam") })

	dial := dialReplay
	t.Cleanup(func() { dialReplay = dial })
	var start, end time.Time
	var dialErr error
	dialReplay = func(_ string, s, e time.Time) (core.Producer, error) {
		start, end = s, e
		if dialErr != nil {
			return nil, dialErr
		}
		return newFakeReplay(t), nil
	}
	do := func(query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handleReplay(w, httptest.NewRequest("GET", "/api/wyze/replay.mp4?"+query, nil))
		return w
	}

	w := do("src=sdcam&start=1000&end=1300&filename=a.mp4")
	if w.Code != http.StatusOK || start.Unix() != 1000 || end.Unix() != 1300 {
		t.Fatalf("status %d %s, %v to %v", w.Code, w.Body, start, end)
	}
	if s := w.Header().Get("Content-Type"); !strings.Contains(s, "avc1") || !strings.Contains(s, "mp4a") {
		t.Errorf("content type %q, want H264 and AAC", s)
	}
	if s := w.Header().Get("Content-Disposition"); s != `attachment; filename="a.mp4"` {
		t.Errorf("content disposition %q", s)
	}
	if n := bytes.Count(w.Body.Bytes(), []byte{0x65, 1, 2, 3}); n != 3 {
		t.Errorf("%d pictures in the file, want all 3", n)
	}

	if w = do("src=sdcam&start=1000"); w.Code != http.StatusOK || !end.IsZero() {
		t.Errorf("no end: status %d, end %v", w.Code, end)
	}
	for _, q := range []string{"src=sdcam", "src=sdcam&start=x", "src=sdcam&start=1000&end=1000", "src=sdcam&start=1000&end=9999999999"} {
		if w = do(q); w.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", q, w.Code)
		}
	}
	if w = do("src=nocam&start=1000"); w.Code != http.StatusNotFound {
		t.Errorf("no stream: status %d", w.Code)
	}
	for err, code := range map[error]int{
		wyze.ErrNoRecording: 404, wyze.ErrNoCard: 404, wyze.ErrReplayInUse: 409, io.ErrUnexpectedEOF: 502,
	} {
		dialErr = err
		if w = do("src=sdcam&start=1000"); w.Code != code {
			t.Errorf("%v: status %d, want %d", err, w.Code, code)
		}
	}
}

func TestHandleGETRecordings(t *testing.T) {
	fake := &fakeProducer{}
	seedStream(t, "reccam", fake)
	do := func(start string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handleGETRecordings(w, httptest.NewRequest("GET", "/api/wyze/recordings?src=reccam&start="+start, nil))
		return w
	}
	if w := do("7200"); strings.TrimSpace(w.Body.String()) != `[{"start":7260,"end":7380}]` {
		t.Errorf("status %d %s", w.Code, w.Body)
	}
	for _, s := range []string{"", "0", "7260"} {
		if w := do(s); w.Code != http.StatusBadRequest {
			t.Errorf("start %q: status %d, want 400", s, w.Code)
		}
	}
	fake.ctrlErr = wyze.ErrNoCard
	if w := do("7200"); w.Code != http.StatusNotFound {
		t.Errorf("no card: status %d", w.Code)
	}
}
