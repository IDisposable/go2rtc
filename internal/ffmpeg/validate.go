package ffmpeg

import (
	"errors"
	"net/url"
	"regexp"
	"strings"

	"github.com/AlexxIT/go2rtc/internal/streams"
)

var virtualValue = regexp.MustCompile(`^[\w./@-]*$`)

// validateSource checks a source from the API. An unknown value can become an
// FFmpeg argument or filter, and both can write a file.
func validateSource(source string) error {
	input, params, _ := strings.Cut(strings.TrimPrefix(source, "ffmpeg:"), "#")

	if rawQuery, ok := strings.CutPrefix(input, "virtual?"); ok {
		query, err := url.ParseQuery(rawQuery)
		if err != nil {
			return err
		}
		for _, values := range query {
			for _, value := range values {
				if !virtualValue.MatchString(value) {
					return errors.New("ffmpeg: virtual source with a filter may be insecure")
				}
			}
		}
	}

	for key, values := range streams.ParseQuery(params) {
		for _, value := range values {
			if value != "" && !validParam(key, value) {
				return errors.New("ffmpeg: source with this " + key + " param may be insecure")
			}
		}
	}

	return nil
}

func validParam(key, value string) bool {
	switch key {
	case "video", "audio":
		return value == "copy" || value == "auto" || isOptions(defaults[value])
	case "raw", "input", "output":
		return isOptions(defaults[key+"/"+value]) || isOptions(defaults[value])
	case "width", "height", "drawtext":
		return !strings.ContainsAny(value, `,;[]\`) // can add a filter
	}
	return true
}

// isOptions is false for an unknown template, and for settings such as bin and
// timeout that FFmpeg would take as an output file.
func isOptions(template string) bool {
	return strings.HasPrefix(strings.TrimSpace(template), "-")
}
