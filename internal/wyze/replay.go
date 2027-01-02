package wyze

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/AlexxIT/go2rtc/internal/api"
	"github.com/AlexxIT/go2rtc/internal/app"
	"github.com/AlexxIT/go2rtc/internal/streams"
	"github.com/AlexxIT/go2rtc/pkg/core"
	"github.com/AlexxIT/go2rtc/pkg/mp4"
	"github.com/AlexxIT/go2rtc/pkg/transcode"
	"github.com/AlexxIT/go2rtc/pkg/wyze"
)

// dialReplay opens a session that replays the card; tests replace it.
var dialReplay = func(rawURL string, start, end time.Time) (core.Producer, error) {
	return wyze.NewReplay(rawURL, start, end)
}

// replayStatus is the HTTP status for a replay error.
func replayStatus(err error) int {
	switch {
	case errors.Is(err, wyze.ErrNoRecording), errors.Is(err, wyze.ErrNoCard):
		return http.StatusNotFound
	case errors.Is(err, wyze.ErrReplayInUse):
		return http.StatusConflict
	}
	return errorStatus(err)
}

// unixQuery reads a time in Unix seconds.
func unixQuery(r *http.Request, name string) (time.Time, error) {
	sec, err := strconv.ParseInt(r.URL.Query().Get(name), 10, 64)
	if err != nil || sec <= 0 || sec >= 1<<32 {
		return time.Time{}, fmt.Errorf("%s must be a time in Unix seconds", name)
	}
	return time.Unix(sec, 0), nil
}

// handleGETRecordings returns the recorded times on the card in the 12 hours
// from start, a full hour: [{"start":1798863420,"end":1798863840}].
func handleGETRecordings(w http.ResponseWriter, r *http.Request) {
	ctrl, ok := getPreamble(w, r)
	if !ok {
		return
	}
	start, err := unixQuery(r, "start")
	if err == nil && start.Unix()%3600 != 0 {
		err = errors.New("start must be a full hour")
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ranges, err := ctrl.GetRecordings(start)
	if err != nil {
		http.Error(w, err.Error(), replayStatus(err))
		return
	}
	api.ResponseJSON(w, ranges)
}

// handleReplay sends the recordings on the card from start until end as MP4,
// on a camera session of its own. The camera sends them in real time. The
// response ends when the replay ends.
func handleReplay(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		w.Header().Set("Allow", "GET")
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	query := r.URL.Query()

	stream := streams.Get(query.Get("src"))
	if stream == nil {
		http.Error(w, api.StreamNotFound, http.StatusNotFound)
		return
	}
	rawURL := wyzeSource(stream)
	if rawURL == "" {
		http.Error(w, "stream has no wyze camera source", http.StatusNotImplemented)
		return
	}

	start, err := unixQuery(r, "start")
	var end time.Time
	if err == nil && query.Has("end") {
		if end, err = unixQuery(r, "end"); err == nil && !end.After(start) {
			err = errors.New("end must be after start")
		}
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	prod, err := dialReplay(rawURL, start, end)
	if err != nil {
		http.Error(w, err.Error(), replayStatus(err))
		return
	}
	defer prod.Stop()

	if !query.Has("mp4") {
		query.Set("mp4", "") // H264, H265 and AAC
	}
	cons := mp4.NewConsumer(mp4.ParseQuery(query))
	cons.WithRequest(r)
	defer cons.Stop()

	if err = connect(prod, cons); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	header := w.Header()
	header.Set("Content-Type", mp4.ContentType(cons.Codecs()))
	header.Set("Cache-Control", "no-store")
	if filename := query.Get("filename"); filename != "" {
		header.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	}

	ended := make(chan struct{})
	defer close(ended)
	go func() {
		select {
		case <-r.Context().Done():
			_ = cons.Stop()
		case <-ended:
		}
	}()
	go func() {
		if err := prod.Start(); err != nil && !errors.Is(err, io.EOF) {
			log := app.GetLogger("wyze")
			log.Debug().Err(err).Msg("[wyze] replay ended")
		}
		for _, s := range cons.Senders { // write the last frames
			s.Close()
			s.Wait()
		}
		_ = cons.Stop()
	}()

	_, _ = cons.WriteTo(w)
}

// connect adds each track of prod that cons can use. A sound track that it
// cannot use is left out.
func connect(prod core.Producer, cons *mp4.Consumer) error {
	video := false
	for _, pm := range prod.GetMedias() {
		for _, cm := range cons.GetMedias() {
			pc, cc := transcode.MatchMedia(pm, cm)
			if pc == nil {
				continue
			}
			track, err := prod.GetTrack(pm, pc)
			if err != nil {
				return err
			}
			if err = cons.AddTrack(cm, cc, track); err != nil {
				if pm.Kind == core.KindVideo {
					return err
				}
				break
			}
			video = video || pm.Kind == core.KindVideo
			break
		}
	}
	if !video {
		return errors.New("wyze: replay: no usable video")
	}
	return nil
}
