package ffmpeg

import "testing"

func TestValidateSource(t *testing.T) {
	defaults["finite"] = "-t 4"
	defaults["raw/seek"] = "-ss 00:00:20"
	defaults["h264/sub640"] = "-c:v libx264 -vf scale=640:-2"
	t.Cleanup(func() {
		delete(defaults, "finite")
		delete(defaults, "raw/seek")
		delete(defaults, "h264/sub640")
	})

	for source, want := range map[string]bool{
		"camera#video=h264/sub640#audio=copy":                       true,
		"camera#audio=auto#input=file":                              true,
		"camera#video=h264#hardware#bitrate=50M#rotate=-90":         true,
		"camera#video=copy#audio=pcma#raw=finite#raw=seek":          true,
		"camera#video=mjpeg#width=iw/2#height=-2":                   true,
		"camera#video=copy#input=rtsp/udp#output=rtsp#timeout=10":   true,
		"camera#audio=opus#query=log_level=debug":                   true,
		"camera#video=h264#drawtext=x=(w-tw)/2:y=2:fontcolor=white": true,
		"virtual?video&size=4K#video=h264":                          true,
		"virtual?video=testsrc2&rate=30000/1001&color=red@0.5":      true,
		"rtsp://example.com/live?a=b,c#video=copy":                  true,
		"camera#raw=-y":                                        false,
		"camera#raw=/tmp/x.nut":                                false,
		"camera#output=/tmp/x.nut":                             false,
		"camera#input=-y":                                      false,
		"camera#video=/tmp/x.nut":                              false,
		"camera#video=copy#video=x.nut":                        false,
		"camera#audio=x.nut":                                   false,
		"camera#video=bin":                                     false,
		"camera#output=timeout":                                false,
		"camera#video=h264#height=1,metadata=print:file=x.txt": false,
		"camera#video=h264#drawtext=text=a,metadata=print:file=x.txt": false,
		"virtual?video=testsrc&format=gray,metadata=print:file=x.txt": false,
		"virtual?video=testsrc&size=1x1%2Cmetadata=print:file=x.txt":  false,
		"virtual?video=frei0r_src=filter_name=/tmp/x.so":              false,
		"virtual?video=testsrc&format=gray%20-y%20/tmp/x.nut":         false,
	} {
		if err := validateSource("ffmpeg:" + source); (err == nil) != want {
			t.Errorf("validateSource(%s) = %v, want valid %v", source, err, want)
		}
	}
}
