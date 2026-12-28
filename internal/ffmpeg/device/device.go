package device

import (
	"net/http"
	"net/url"
	"strconv"
	"sync"

	"github.com/AlexxIT/go2rtc/internal/api"
	"github.com/AlexxIT/go2rtc/pkg/shell"
)

func Init(bin string) {
	Bin = bin

	api.HandleFunc("api/ffmpeg/devices", apiDevices)
}

func GetInput(src string) string {
	query, err := url.ParseQuery(src)
	if err != nil {
		return ""
	}

	// decoded values can have spaces and quotes that the source did not show
	for key, values := range query {
		switch value := values[0]; {
		case value == "":
			delete(query, key) // the option would take the next argument as its value
		case key != "video" && key != "audio" && !shell.IsWord(value):
			return "" // queryToInput checks the device names
		}
	}

	runonce.Do(initDevices)

	return queryToInput(query)
}

var Bin string

var videos, audios []string
var streams []*api.Source
var runonce sync.Once

func apiDevices(w http.ResponseWriter, r *http.Request) {
	runonce.Do(initDevices)

	api.ResponseSources(w, streams)
}

func indexToItem(items []string, index string) string {
	if i, err := strconv.Atoi(index); err == nil && i >= 0 && i < len(items) {
		return items[i]
	}
	return index
}
