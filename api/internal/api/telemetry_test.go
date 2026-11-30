package api

import (
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/katharinasick/aocn/api/internal/doors"
	"github.com/katharinasick/aocn/api/internal/results"
	"github.com/katharinasick/aocn/api/internal/session"
	"github.com/katharinasick/aocn/api/internal/telemetry"
)

// An open door doesn't need a token, but the CLI sends one when it has it: that's who opened
// it. Anything else is nobody, and never an error.
func TestOpenerIsTheCLIsTokenIfValid(t *testing.T) {
	now := time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC)
	key := []byte("0123456789abcdef0123456789abcdef")
	d := Doors{SessionKey: key, Now: func() time.Time { return now }}
	cli, _ := session.Sign(key, 42, now, session.CLI)
	website, _ := session.Sign(key, 42, now, session.Website)
	otherKey, _ := session.Sign([]byte("another key, another key, another"), 42, now, session.CLI)

	cases := map[string]struct {
		header string
		want   int64
	}{
		"cli token":      {"Bearer " + cli, 42},
		"no header":      {"", 0},
		"website cookie": {"Bearer " + website, 0},
		"another key":    {"Bearer " + otherKey, 0},
		"not a bearer":   {"Basic " + cli, 0},
		"garbage":        {"Bearer nope", 0},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/doors/1/bundle", nil)
			if c.header != "" {
				r.Header.Set("Authorization", c.header)
			}
			if got := d.opener(r, access{door: 1}); got != c.want {
				t.Errorf("opener = %d, want %d", got, c.want)
			}
		})
	}
	// A previewer was already checked by the gate.
	if got := d.opener(httptest.NewRequest("GET", "/doors/1/bundle", nil), access{door: 1, callerID: 7}); got != 7 {
		t.Errorf("previewer = %d, want 7", got)
	}
}

func TestFailedChecksSayGoalAndKind(t *testing.T) {
	checks := []doors.Check{
		{ID: "r", Ready: []string{"station"}},
		{ID: "h", Goal: 1, HTTP: &doors.HTTPCheck{}},
		{ID: "j", Goal: 2, Job: "station/cronjob/x"},
	}
	ordered := []results.CheckResult{{ID: "r", Passed: true}, {ID: "h", Passed: false}, {ID: "j", Passed: false}}

	got := failedChecks(checks, ordered)
	want := []telemetry.FailedCheck{{ID: "h", Goal: 1, Kind: "http"}, {ID: "j", Goal: 2, Kind: "job"}}
	if !slices.Equal(got, want) {
		t.Errorf("failedChecks = %+v, want %+v", got, want)
	}
}

// After a failed ready check the rest never ran: only the ready check failed.
func TestFailedChecksLeaveOutChecksThatDidntRun(t *testing.T) {
	checks := []doors.Check{
		{ID: "r", Ready: []string{"station"}},
		{ID: "h", Goal: 1, HTTP: &doors.HTTPCheck{}},
		{ID: "j", Goal: 2, Job: "station/cronjob/x"},
	}
	ordered := []results.CheckResult{{ID: "r", Got: "0/1 ready"}, {ID: "h", Got: results.NotRun}, {ID: "j", Got: results.NotRun}}

	got := failedChecks(checks, ordered)
	want := []telemetry.FailedCheck{{ID: "r", Kind: "ready"}}
	if !slices.Equal(got, want) {
		t.Errorf("failedChecks = %+v, want %+v", got, want)
	}
}
