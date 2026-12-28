package device

import (
	"runtime"
	"strings"
	"testing"

	"github.com/AlexxIT/go2rtc/pkg/shell"
)

func TestGetInputRefusesArguments(t *testing.T) {
	for _, src := range []string{
		"video=cam&video_size=1x1%20-y%20/tmp/x.nut",
		"video=cam&resolution=1x1+-y",
		"video=cam&framerate=%22-y%22%22/tmp/x.nut%22",
		"video=cam&pixel_format=gray%09-y",
		"audio=mic&channels=1%0A-y",
		"video=cam%22%22-y",
		"audio=mic%22%22-y",
	} {
		if input := GetInput(src); input != "" {
			t.Errorf("GetInput(%s) = %s", src, input)
		}
	}
}

func TestGetInputNames(t *testing.T) {
	// dshow and avfoundation names are in quotes and can have spaces
	quoted := runtime.GOOS == "windows" || runtime.GOOS == "darwin"

	input := GetInput("video=John's%20Camera%20-y&framerate=30")
	if !quoted {
		if input != "" {
			t.Errorf("input = %s", input)
		}
		return
	}
	args := shell.QuoteSplit(input)
	if len(args) != 6 || !strings.Contains(args[5], "John's Camera -y") {
		t.Errorf("args = %q", args)
	}
}

func TestIndexToItem(t *testing.T) {
	items := []string{"a", "b"}
	for index, want := range map[string]string{"1": "b", "2": "2", "-1": "-1", "name": "name"} {
		if got := indexToItem(items, index); got != want {
			t.Errorf("indexToItem(%s) = %s, want %s", index, got, want)
		}
	}
}

func TestGetInputEmptyOption(t *testing.T) {
	input := GetInput("video=/dev/video9&framerate=&video_size=1280x720")
	if strings.Contains(input, "framerate") || !strings.Contains(input, "-video_size 1280x720 -i ") {
		t.Errorf("input = %s", input)
	}
}
