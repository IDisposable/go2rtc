package ffmpeg

import "testing"

func TestValidInput(t *testing.T) {
	for s, want := range map[string]bool{
		"/media/clip.mp3":              true,
		"http://example.com/radio.aac": true,
		"exec:ls":                      true, // the exec module marks its scheme in Init
		"/media/clip.mp3#raw=-y":       false,
		`"/media/clip.mp3""-y"`:        false,
		"/media/my clip.mp3":           false,
	} {
		if got := validInput(s); got != want {
			t.Errorf("validInput(%s) = %v, want %v", s, got, want)
		}
	}
}
