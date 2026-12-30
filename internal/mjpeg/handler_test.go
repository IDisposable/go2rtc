package mjpeg

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AlexxIT/go2rtc/internal/streams"
	"github.com/AlexxIT/go2rtc/pkg/core"
)

func TestSourceErrorIsAnHTTPError(t *testing.T) {
	streams.HandleFunc("mjpegtest", func(string) (core.Producer, error) {
		return nil, errors.New("camera is off")
	})
	if _, err := streams.New("mjpegtest", "mjpegtest:"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { streams.Delete("mjpegtest") })

	for name, handler := range map[string]http.HandlerFunc{"frame.jpeg": handlerKeyframe, "stream.y4m": apiStreamY4M} {
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequest("GET", "/api/"+name+"?src=mjpegtest", nil))
		if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "camera is off") {
			t.Errorf("%s: %d %q", name, w.Code, w.Body.String())
		}
	}
}
