package main

import (
	"os"
	"testing"
	"time"
)

func TestLastReview(t *testing.T) {
	if got := lastReview("# Notes\n\n- Last review: 2026-12-27\n- Upstream\n"); got != "2026-12-27" {
		t.Errorf("date %q", got)
	}
	if got := lastReview("no date"); got != "" {
		t.Errorf("date %q from no line", got)
	}
}

func TestAreas(t *testing.T) {
	files, added, deleted := numstat("3\t1\tpkg/wyze/client.go\n-\t-\twww/logo.png\n2\t0\tpkg/wyze/cloud.go\n1\t1\tREADME.md\n5\t0\tinternal/app/app.go\n1\t0\tgo.mod\n")
	if added != 12 || deleted != 2 {
		t.Errorf("+%d-%d", added, deleted)
	}
	if got, want := areas(files, map[string]bool{"pkg/wyze": true}), "docs go.mod internal/app pkg/wyze* www"; got != want {
		t.Errorf("areas %q, want %q", got, want)
	}
}

func TestOpenPulls(t *testing.T) {
	decided, err := parseDecisions("ID\tVerdict\tDate\tHead\tReason\n#1\tskip\t2026-12-27\taaaa\told\n#2\tlater\t2026-12-27\tbbbb\twait\n")
	if err != nil {
		t.Fatal(err)
	}
	day := func(s string) time.Time {
		d, err := time.Parse(time.DateOnly, s)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	items, older := openPulls([]pullRequest{
		{Number: 1, UpdatedAt: day("2026-12-30"), HeadRefOid: "aaaa1111"}, // a comment only
		{Number: 2, UpdatedAt: day("2026-12-30"), HeadRefOid: "cccc1111"}, // a new commit
		{Number: 3, UpdatedAt: day("2026-12-27"), HeadRefOid: "dddd1111"},
		{Number: 4, UpdatedAt: day("2026-12-26"), HeadRefOid: "eeee1111"},
	}, "2026-12-27", decided)
	if len(items) != 2 || items[0].id != "#2" || items[0].where != ",was later" || items[1].id != "#3" || older != 1 {
		t.Errorf("items %+v, older %d", items, older)
	}
}

func TestParseDecisions(t *testing.T) {
	const one = "#1\tlater\t2026-12-27\taa\twait\n"
	for _, bad := range []string{"#1\tskip\n", "#1\tmaybe\t2026-12-27\t\twhy\n", one + one} {
		if _, err := parseDecisions(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	got, err := parseDecisions(record(one, "#1", "#1\ttake\t2026-12-28\tbb\tuseful"))
	if err != nil || got["#1"] != (decision{"take", "bb"}) {
		t.Errorf("%v %v", got, err)
	}
	if ids := withVerdict(got, "take"); len(ids) != 1 || ids[0] != "#1" {
		t.Errorf("take %v", ids)
	}
}

func TestRecord(t *testing.T) {
	text := record("", "#1", "#1\ttake")
	text = record(text, "#12", "#12\tskip")
	text = record(text, "#1", "#1\thave")
	if want := "ID\tVerdict\tDate\tHead\tReason\n#1\thave\n#12\tskip\n"; text != want {
		t.Errorf("%q, want %q", text, want)
	}
}

// TestDecisionsFile keeps one line for each ID.
func TestDecisionsFile(t *testing.T) {
	b, err := os.ReadFile("decisions.tsv")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = parseDecisions(string(b)); err != nil {
		t.Error(err)
	}
}

func TestClean(t *testing.T) {
	if got := clean("a\x1b[31mb\tc\n"); got != "a [31mb c " {
		t.Errorf("%q", got)
	}
}
