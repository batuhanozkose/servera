package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestWebhookFormatAndHint(t *testing.T) {
	cases := map[string][2]string{
		"https://hooks.slack.com/services/T0/B0/secret":     {"slack", "https://hooks.slack.com/…"},
		"https://discord.com/api/webhooks/123/tok":          {"discord", "https://discord.com/…"},
		"https://ptb.discord.com/api/webhooks/123/tok":      {"discord", "https://ptb.discord.com/…"},
		"https://discord.com/channels/1":                    {"servera", "https://discord.com/…"},
		"http://hook-receiver:8080":                         {"servera", "http://hook-receiver:8080"},
		"https://example.com/hooks/servera?token=leak-this": {"servera", "https://example.com/…"},
	}
	for u, want := range cases {
		if got := webhookFormat(u); got != want[0] {
			t.Errorf("%s: format %q, want %q", u, got, want[0])
		}
		if got := urlHint(u); got != want[1] {
			t.Errorf("%s: hint %q, want %q", u, got, want[1])
		}
	}
	for _, bad := range []string{"ftp://x", "not a url", "https://user:pw@example.com/x", "https://"} {
		if validateWebhookURL(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestWebhookBodyAndSignature(t *testing.T) {
	ev := &Event{Type: EventDeploymentFailed, Message: "api failed to deploy", URL: "https://servera.example.com/projects/1"}
	var slack map[string]string
	_ = json.Unmarshal(webhookBody("slack", ev), &slack)
	if !strings.Contains(slack["text"], "api failed to deploy") || !strings.Contains(slack["text"], ev.URL) {
		t.Errorf("slack body %v", slack)
	}
	var discord map[string]string
	_ = json.Unmarshal(webhookBody("discord", ev), &discord)
	if discord["content"] == "" {
		t.Errorf("discord body %v", discord)
	}
	body := webhookBody("servera", ev)
	if !strings.Contains(string(body), `"type":"deployment.failed"`) {
		t.Errorf("servera body %s", body)
	}
	m := hmac.New(sha256.New, []byte("whsec_x"))
	m.Write([]byte("1700000000."))
	m.Write(body)
	if got, want := signPayload("whsec_x", 1700000000, body), "sha256="+hex.EncodeToString(m.Sum(nil)); got != want {
		t.Errorf("signature %s, want %s", got, want)
	}
}

func TestNormalizeEvents(t *testing.T) {
	if ev, _ := normalizeEvents(nil); len(ev) != len(allEvents) {
		t.Errorf("default should be all events, got %v", ev)
	}
	if ev, _ := normalizeEvents([]string{"*"}); len(ev) != len(allEvents) {
		t.Errorf("* should be all events")
	}
	if ev, err := normalizeEvents([]string{EventBackupFailed, EventBackupFailed}); err != nil || len(ev) != 1 {
		t.Errorf("dedupe: %v %v", ev, err)
	}
	if _, err := normalizeEvents([]string{"deployment.exploded"}); err == nil {
		t.Errorf("unknown event accepted")
	}
}

func TestMonitorRules(t *testing.T) {
	above := Monitor{Comparison: "above", Threshold: 80}
	below := Monitor{Comparison: "below", Threshold: 1}
	if !breached(above, 81) || breached(above, 80) || !breached(below, 0.5) || breached(below, 1) {
		t.Error("breach comparison wrong")
	}
	if !windowedMetric("http_error_rate") || !windowedMetric("restarts") || windowedMetric("cpu_percent") {
		t.Error("windowed metric classification wrong")
	}
	m := Monitor{}
	th := 2.5
	if err := (monitorInput{Metric: "http_p95_ms", Threshold: &th}).apply(&m); err != nil || m.Name == "" {
		t.Errorf("apply: %v %+v", err, m)
	}
	if err := (monitorInput{Metric: "disk"}).apply(&Monitor{}); err == nil {
		t.Error("unknown metric accepted")
	}
	if err := (monitorInput{Metric: "cpu_percent", DurationMinutes: 5000}).apply(&Monitor{}); err == nil {
		t.Error("duration out of range accepted")
	}
}

func TestApplyWebhookInput(t *testing.T) {
	s := &Server{}
	str := func(v string) *string { return &v }
	w := Webhook{headers: map[string]string{"X-Old": "1"}}
	in := webhookInput{Name: str(" Ops channel "), Headers: map[string]*string{"authorization": str("Bearer x"), "X-Old": nil}}
	if err := s.applyWebhookInput(nil, &w, in, uuid.Nil); err != nil {
		t.Fatal(err)
	}
	if w.Name != "Ops channel" || w.headers["Authorization"] != "Bearer x" || len(w.headers) != 1 {
		t.Fatalf("got %q %v", w.Name, w.headers)
	}
	for name, bad := range map[string]webhookInput{
		"reserved":   {Headers: map[string]*string{"X-Servera-Signature": str("forged")}},
		"bad name":   {Headers: map[string]*string{"bad header": str("x")}},
		"line break": {Headers: map[string]*string{"X-A": str("a\r\nX-B: b")}},
	} {
		if err := s.applyWebhookInput(nil, &Webhook{}, bad, uuid.Nil); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
}

func TestEventCatalogCoversEvents(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range eventCatalog {
		if seen[e.Type] || e.Label == "" || e.Group == "" || (e.Severity != "critical" && e.Severity != "warning" && e.Severity != "info") {
			t.Fatalf("bad catalog entry %+v", e)
		}
		seen[e.Type] = true
	}
	if len(allEvents) != len(eventCatalog) {
		t.Fatal("allEvents and the catalog differ")
	}
}
