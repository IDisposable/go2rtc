package streams

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateFFmpeg(t *testing.T) {
	tests := []struct {
		source string
		valid  bool
	}{
		{`ffmpeg:rtsp://example.com/live#video=h264#input=rtsp/udp`, true},
		{`ffmpeg:camera#audio=opus#query=log_level=debug`, true},
		{`ffmpeg:/tmp/speak.wav#audio=pcml/16000#input=file`, true},
		{`ffmpeg:camera#video="-i""file:///etc/hostname"`, false},
		{`ffmpeg:camera#output='-y''/tmp/out.nut'`, false},
		{`ffmpeg:"a.mp4""-y"`, false},
		{`rtsp://example.com/it's#raw=1`, true}, // not an FFmpeg source
	}
	for _, tt := range tests {
		if err := Validate(tt.source); (err == nil) != tt.valid {
			t.Errorf("Validate(%s) = %v, want valid %v", tt.source, err, tt.valid)
		}
	}
}

func TestNewStreamAcceptsRawFromConfig(t *testing.T) {
	const source = `ffmpeg:camera#raw=-vf "transpose=1"`
	if got := NewStream(source).Sources(); len(got) != 1 || got[0] != source {
		t.Errorf("sources = %q", got)
	}
}

func TestPatchTemplate(t *testing.T) {
	const (
		clean = "rtsp://example.com/live"
		bad   = "rtsp://example.com/live#bad"
		quote = `rtsp://example.com/live#x="-y""/tmp/x.nut"`
	)
	tests := []struct {
		template, source string
		valid            bool
	}{
		{"ffmpeg:{input}#video=copy", clean, true},
		{"ffmpeg:{input}#video=copy", bad, false},
		{"ffmpeg:{input}#video=copy", quote, false},
		{"ffmpeg:{input}#raw=-vf transpose=1", clean, true},
		{"insecure:cmd -i {input} -y", clean, true},
		{"insecure:cmd -i {input} -y", quote, false},
		{"{input}#backchannel=0", quote, true}, // not in a command
		{"rtsp://example.com/old", quote, true},
	}
	for _, tt := range tests {
		t.Run(tt.template+" "+tt.source, func(t *testing.T) {
			resetTestStreams(t)
			HandleFunc("rtsp", nil)
			MarkInsecure("insecure")
			ValidateFunc("ffmpeg", func(source string) error {
				if strings.HasSuffix(source, "#bad") {
					return errors.New("bad")
				}
				return nil
			})
			t.Cleanup(func() {
				delete(insecure, "insecure")
				delete(validators, "ffmpeg")
			})

			stream := NewStream(tt.template)
			streams["camera"] = stream
			before := stream.Sources()[0]

			_, err := Patch("camera", tt.source)
			if (err == nil) != tt.valid {
				t.Fatalf("Patch: %v, want valid %v", err, tt.valid)
			}
			if after := stream.Sources()[0]; (after != before) != tt.valid {
				t.Errorf("source = %s", after)
			}
		})
	}
}
