package app

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

// What goes to the OTLP endpoint: only listed keys, and no access log at all.
func TestExportedLogsKeepOnlyListedKeys(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(allowListHandler{slog.NewJSONHandler(&out, nil)})

	log.Info("Hint opened", "door", 5, "hint", 2, "github_user_id", 9420018, "login", "someone")
	log.With("email", "someone@example.com").Error("Mail service call failed", "error", "quota")
	log.WithGroup("request").Info("Grouped", "door", 1)
	log.Warn("request", "path", "/join/secret-invite-code", "status", 404)

	got := out.String()
	for _, leak := range []string{"9420018", "someone", "secret-invite-code", "Grouped"} {
		if strings.Contains(got, leak) {
			t.Errorf("exported %q:\n%s", leak, got)
		}
	}
	for _, kept := range []string{`"door":5`, `"hint":2`, `"error":"quota"`} {
		if !strings.Contains(got, kept) {
			t.Errorf("dropped %s:\n%s", kept, got)
		}
	}
}
