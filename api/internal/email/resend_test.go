package email

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type call struct {
	method, path string
	body         map[string]any
}

// fakeResend records calls and answers each with the status registered for its
// "METHOD /path", 200 otherwise.
func fakeResend(t *testing.T, statuses map[string]int) (*Client, *[]call) {
	t.Helper()
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer re_test" {
			t.Errorf("Authorization = %q", got)
		}
		c := call{method: r.Method, path: r.URL.EscapedPath()}
		json.NewDecoder(r.Body).Decode(&c.body)
		calls = append(calls, c)

		if status, ok := statuses[r.Method+" "+r.URL.EscapedPath()]; ok {
			w.WriteHeader(status)
		}
	}))
	t.Cleanup(srv.Close)

	c := NewClient("re_test", "Advent of Cloud Native <noreply@aocn.dev>", "seg_1")
	c.baseURL = srv.URL
	return c, &calls
}

func paths(calls []call) []string {
	var out []string
	for _, c := range calls {
		out = append(out, c.method+" "+c.path)
	}
	return out
}

func TestAddSubscriberCreatesUnknownContacts(t *testing.T) {
	c, calls := fakeResend(t, map[string]int{"PATCH /contacts/a+b@example.com": http.StatusNotFound})

	if err := c.AddSubscriber(context.Background(), "a+b@example.com"); err != nil {
		t.Fatalf("AddSubscriber: %v", err)
	}

	want := []string{"PATCH /contacts/a+b@example.com", "POST /contacts"}
	if got := paths(*calls); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("calls = %v, want %v", got, want)
	}
	created := (*calls)[1].body
	if created["email"] != "a+b@example.com" || created["unsubscribed"] != false {
		t.Errorf("created %v", created)
	}
	if segments, _ := created["segments"].([]any); len(segments) != 1 || segments[0].(map[string]any)["id"] != "seg_1" {
		t.Errorf("segments = %v, want [{id: seg_1}]", created["segments"])
	}
}

// Someone who unsubscribed and confirms again is asking again: they are resubscribed
// and put (back) into the segment.
func TestAddSubscriberResubscribesKnownContacts(t *testing.T) {
	c, calls := fakeResend(t, nil)

	if err := c.AddSubscriber(context.Background(), "player@example.com"); err != nil {
		t.Fatalf("AddSubscriber: %v", err)
	}

	want := []string{"PATCH /contacts/player@example.com", "POST /contacts/player@example.com/segments/seg_1"}
	if got := paths(*calls); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("calls = %v, want %v", got, want)
	}
	if (*calls)[0].body["unsubscribed"] != false {
		t.Errorf("update body = %v, want unsubscribed: false", (*calls)[0].body)
	}
}

func TestSendSubscribeConfirmation(t *testing.T) {
	c, calls := fakeResend(t, nil)

	link := "https://aocn.dev/subscribe/confirm?token=abc&x=1"
	if err := c.SendSubscribeConfirmation(context.Background(), "player@example.com", link); err != nil {
		t.Fatalf("SendSubscribeConfirmation: %v", err)
	}

	sent := (*calls)[0]
	if sent.method+" "+sent.path != "POST /emails" {
		t.Fatalf("call = %s %s", sent.method, sent.path)
	}
	if !strings.Contains(sent.body["text"].(string), link) {
		t.Error("text part does not contain the link")
	}
	if !strings.Contains(sent.body["html"].(string), `href="https://aocn.dev/subscribe/confirm?token=abc&amp;x=1"`) {
		t.Error("html part does not contain the escaped link")
	}
}

// tooManyRequests answers each call with the next of responses: a Resend 429 error name,
// or "" for success. It reports how many calls arrived.
func tooManyRequests(t *testing.T, responses ...string) (*Client, *int) {
	t.Helper()
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := responses[min(calls, len(responses)-1)]
		calls++
		if name == "" {
			return
		}
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprintf(w, `{"statusCode":429,"name":%q,"message":"..."}`, name)
	}))
	t.Cleanup(srv.Close)

	c := NewClient("re_test", "Advent of Cloud Native <noreply@aocn.dev>", "seg_1")
	c.baseURL = srv.URL
	return c, &calls
}

func TestQuotaErrors(t *testing.T) {
	for _, name := range []string{"daily_quota_exceeded", "monthly_quota_exceeded"} {
		t.Run(name, func(t *testing.T) {
			c, calls := tooManyRequests(t, name)

			err := c.SendSubscribeConfirmation(context.Background(), "player@example.com", "https://aocn.dev")
			if !errors.Is(err, ErrQuotaExceeded) {
				t.Errorf("err = %v, want %v", err, ErrQuotaExceeded)
			}
			if *calls != 1 {
				t.Errorf("calls = %d, want 1: a used-up quota is not retried", *calls)
			}
		})
	}
}

// The per-second rate limit is over in a moment, so it is retried rather than reported
// as a used-up quota, which would tell the visitor to come back tomorrow.
func TestRateLimitIsRetried(t *testing.T) {
	c, calls := tooManyRequests(t, "rate_limit_exceeded", "")

	if err := c.SendSubscribeConfirmation(context.Background(), "player@example.com", "https://aocn.dev"); err != nil {
		t.Errorf("err = %v, want success on the retry", err)
	}
	if *calls != 2 {
		t.Errorf("calls = %d, want 2", *calls)
	}
}

func TestRateLimitGivesUpEventually(t *testing.T) {
	c, calls := tooManyRequests(t, "rate_limit_exceeded")

	err := c.SendSubscribeConfirmation(context.Background(), "player@example.com", "https://aocn.dev")
	if err == nil || errors.Is(err, ErrQuotaExceeded) {
		t.Errorf("err = %v, want a plain error rather than %v", err, ErrQuotaExceeded)
	}
	if *calls != 1+rateLimitRetries {
		t.Errorf("calls = %d, want %d", *calls, 1+rateLimitRetries)
	}
}

func TestRetryWait(t *testing.T) {
	cases := map[string]time.Duration{
		"":    defaultRetryWait,
		"x":   defaultRetryWait,
		"0":   time.Millisecond,
		"1":   time.Second,
		"120": maxRetryWait,
	}
	for header, want := range cases {
		if got := retryWait(header); got != want {
			t.Errorf("retryWait(%q) = %v, want %v", header, got, want)
		}
	}
}

func TestErrorsLeaveTheAddressOut(t *testing.T) {
	c, _ := fakeResend(t, map[string]int{"PATCH /contacts/player@example.com": http.StatusInternalServerError})

	err := c.AddSubscriber(context.Background(), "player@example.com")
	if err == nil {
		t.Fatal("no error")
	}
	if strings.Contains(err.Error(), "player@example.com") {
		t.Errorf("error %q contains the address, which would end up in logs", err)
	}
}

// Resend's answer can repeat the address. It's kept, but out of the error's message, which
// is what goes to the monitoring backend.
func TestResendsAnswerIsDetailNotMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		fmt.Fprint(w, `{"name":"validation_error","message":"Invalid to field: player@example.com"}`)
	}))
	t.Cleanup(srv.Close)
	c := NewClient("re_test", "Advent of Cloud Native <noreply@aocn.dev>", "seg_1")
	c.baseURL = srv.URL

	err := c.SendSubscribeConfirmation(context.Background(), "player@example.com", "https://aocn.dev")
	if err == nil {
		t.Fatal("no error")
	}
	if got, want := err.Error(), "resend POST returned 422 (validation_error)"; got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
	if !strings.Contains(Detail(err), "player@example.com") {
		t.Errorf("Detail = %q, want Resend's answer", Detail(err))
	}
}

// A call that never got an answer names no URL, since its path can be the address.
func TestTransportErrorsLeaveTheURLOut(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	c := NewClient("re_test", "Advent of Cloud Native <noreply@aocn.dev>", "seg_1")
	c.baseURL = srv.URL
	srv.Close()

	err := c.AddSubscriber(context.Background(), "player@example.com")
	if err == nil {
		t.Fatal("no error")
	}
	if strings.Contains(err.Error(), "player@example.com") {
		t.Errorf("error %q contains the address", err)
	}
}
