package streams

import "testing"

func TestValidateFFmpeg(t *testing.T) {
	tests := []struct {
		source string
		valid  bool
	}{
		{`ffmpeg:rtsp://example.com/live#video=h264#input=rtsp/udp`, true},
		{`ffmpeg:camera#audio=opus#query=log_level=debug`, true},
		{`ffmpeg:/tmp/speak.wav#audio=pcml/16000#input=file`, true},
		{`ffmpeg:camera#raw=-y`, false},
		{`ffmpeg:camera#video=copy#raw`, false},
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
