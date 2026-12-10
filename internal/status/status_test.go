package status

import (
	"fmt"
	"testing"
)

func TestApplyReplaces(t *testing.T) {
	var tb Table
	tb.Apply(Report{State: Working, Progress: 10, App: "cargo", Message: "a"})
	tb.Apply(Report{State: Working, Progress: -1})
	r, ok := tb.Get("")
	if !ok || r.App != "" || r.Message != "" || r.Progress != -1 {
		t.Errorf("record = %+v, %v: fields left out must be cleared", r, ok)
	}
}

func TestApplyAttention(t *testing.T) {
	var tb Table
	steps := []struct {
		r                 Report
		changed, attended bool
	}{
		{Report{State: Working, Progress: -1}, true, false},
		{Report{State: Working, Progress: -1}, false, false},
		{Report{State: Blocked, Kind: KindPermission, Progress: -1, Message: "Apply?"}, true, true},
		{Report{State: Blocked, Kind: KindPermission, Progress: 50, Message: "Apply?"}, true, false},
		{Report{State: Blocked, Kind: KindPermission, Progress: 50, Message: "Delete?"}, true, true},
		{Report{State: Working, Progress: 60}, true, false},
		{Report{State: Done, Progress: -1}, true, true},
		{Report{State: Done, Progress: -1, Message: "ok"}, true, false},
		{Report{State: Error, Progress: -1}, true, true},
		{Report{State: Idle, Progress: -1}, true, false},
		{Report{State: Clear, ID: "nothing"}, false, false},
	}
	for i, s := range steps {
		c, a := tb.Apply(s.r)
		if c != s.changed || a != s.attended {
			t.Errorf("%d: Apply(%+v) = %v, %v, want %v, %v", i, s.r, c, a, s.changed, s.attended)
		}
	}
}

func TestClearNested(t *testing.T) {
	var tb Table
	for _, id := range []string{"", "build", "build/test", "build/test/unit", "buildx", "deploy"} {
		tb.Apply(Report{State: Working, Progress: -1, ID: id})
	}
	if c, _ := tb.Apply(Report{State: Clear, ID: "build"}); !c {
		t.Error("clear build: not changed")
	}
	for _, id := range []string{"", "buildx", "deploy"} {
		if _, ok := tb.Get(id); !ok {
			t.Errorf("%q removed", id)
		}
	}
	if tb.Len() != 3 {
		t.Errorf("Len = %d, want 3", tb.Len())
	}
	tb.Apply(Report{State: Clear})
	if tb.Len() != 0 {
		t.Errorf("clear all: Len = %d", tb.Len())
	}
}

func TestPromptAndSeen(t *testing.T) {
	var tb Table
	tb.Apply(Report{State: Working, ID: "w"})
	tb.Apply(Report{State: Blocked, ID: "b"})
	tb.Apply(Report{State: Idle, ID: "i"})
	tb.Apply(Report{State: Done, ID: "d"})
	tb.Apply(Report{State: Error, ID: "e"})
	if !tb.PromptShown() || tb.Len() != 2 {
		t.Fatalf("after a prompt: Len = %d, want 2 (done, error)", tb.Len())
	}
	if !tb.Seen() || tb.Len() != 0 {
		t.Errorf("after focus: Len = %d, want 0", tb.Len())
	}
	if tb.Seen() || tb.PromptShown() {
		t.Error("nothing to remove reported a change")
	}
}

func TestEvictOldest(t *testing.T) {
	var tb Table
	for i := range MaxRecords {
		tb.Apply(Report{State: Working, ID: fmt.Sprint(i)})
	}
	tb.Apply(Report{State: Working, Progress: 5, ID: "0"}) // 0 is now recent
	tb.Apply(Report{State: Working, ID: "new"})
	if tb.Len() != MaxRecords {
		t.Errorf("Len = %d, want %d", tb.Len(), MaxRecords)
	}
	if _, ok := tb.Get("1"); ok {
		t.Error("the least recently changed record (1) was kept")
	}
	if _, ok := tb.Get("0"); !ok {
		t.Error("a recently changed record (0) was evicted")
	}
}

func TestAppInherited(t *testing.T) {
	var tb Table
	tb.Apply(Report{State: Working, App: "deploy"})
	tb.Apply(Report{State: Working, ID: "us-east"})
	tb.Apply(Report{State: Working, ID: "eu/a/b", App: ""})
	tb.Apply(Report{State: Working, ID: "eu", App: "terraform"})
	for id, want := range map[string]string{"": "deploy", "us-east": "deploy", "eu/a/b": "terraform", "missing/x": "deploy"} {
		if got := tb.App(id); got != want {
			t.Errorf("App(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestPrefix(t *testing.T) {
	tests := []struct {
		reports []Report
		want    string
	}{
		{nil, ""},
		{[]Report{{State: Idle, Progress: -1}}, ""},
		{[]Report{{State: Working, Progress: -1}}, "[working] "},
		{[]Report{{State: Working, Progress: 42}}, "[working 42%] "},
		{[]Report{{State: Done, Progress: -1}}, "[done] "},
		{[]Report{{State: Error, Progress: -1}}, "[error] "},
		{[]Report{{State: Blocked, Kind: KindPermission, Progress: -1, Message: "Apply?"}}, "[blocked: permission] "},
		{[]Report{{State: Blocked, Progress: 30}}, "[blocked 30%] "},
		// The most urgent state wins; the latest record of it gives the details.
		{[]Report{
			{State: Working, Progress: 10, ID: "a"},
			{State: Blocked, Kind: KindQuestion, Progress: -1, ID: "b"},
			{State: Done, Progress: -1, ID: "c"},
		}, "[blocked: question] "},
		{[]Report{
			{State: Working, Progress: 10, ID: "a"},
			{State: Working, Progress: 70, ID: "b"},
		}, "[working 70% ×2] "},
		{[]Report{
			{State: Error, Progress: -1, ID: "a"},
			{State: Done, Progress: -1, ID: "b"},
		}, "[error] "},
	}
	for _, tt := range tests {
		var tb Table
		for _, r := range tt.reports {
			tb.Apply(r)
		}
		if got := tb.Prefix(); got != tt.want {
			t.Errorf("%+v: Prefix = %q, want %q", tt.reports, got, tt.want)
		}
	}
}
