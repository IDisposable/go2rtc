package wyze

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestReportedCard(t *testing.T) {
	for _, tt := range []struct {
		name, info string
		want       *Card
	}{
		{"strings", `{"sdParm":{"capacity":"121866","detail":"0","free":"4131","status":"1"}}`, &Card{1, 121866, 4131}},
		{"numbers", `{"sdParm":{"capacity":121866,"free":4131,"status":1}}`, &Card{1, 121866, 4131}},
		{"no card", `{"sdParm":{"capacity":"0","free":"0","status":"2"}}`, &Card{Status: 2}},
		{"no status", `{"sdParm":{"capacity":"0"}}`, nil},
		{"not reported", `{}`, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var info map[string]any
			if err := json.Unmarshal([]byte(tt.info), &info); err != nil {
				t.Fatal(err)
			}
			got, err := (&Client{card: reportedCard(info)}).GetCard()
			if tt.want == nil {
				if !errors.Is(err, ErrNotSupported) {
					t.Fatalf("got %+v, %v, want ErrNotSupported", got, err)
				}
				return
			}
			if err != nil || *got != *tt.want {
				t.Fatalf("got %+v, %v, want %+v", got, err, tt.want)
			}
		})
	}
}
