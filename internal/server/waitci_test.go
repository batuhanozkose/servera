package server

import (
	"strings"
	"testing"
	"time"
)

func TestJudgeCI(t *testing.T) {
	done := func(name, conclusion string) ciCheck {
		return ciCheck{Name: name, Status: "completed", Conclusion: conclusion}
	}
	cases := []struct {
		name   string
		checks []ciCheck
		age    time.Duration
		want   ciVerdict
		detail string
	}{
		{"no checks yet", nil, 30 * time.Second, ciWait, "Waiting for CI"},
		{"no checks after the grace period", nil, 3 * time.Minute, ciPass, "No CI checks"},
		{"all passed", []ciCheck{done("test", "success"), done("lint", "neutral"), done("docs", "skipped")}, time.Minute, ciPass, "CI passed"},
		{"one still running", []ciCheck{done("test", "success"), {Name: "build", Status: "in_progress"}}, time.Minute, ciWait, "Waiting for build"},
		{"a status pending", []ciCheck{{Name: "ci/circleci", Status: "pending"}}, time.Minute, ciWait, "Waiting for ci/circleci"},
		{"one failed while another runs", []ciCheck{{Name: "build", Status: "queued"}, done("test", "failure")}, time.Minute, ciFail, "CI failed: test (failure)"},
		{"timed out", []ciCheck{done("e2e", "timed_out")}, time.Minute, ciFail, "timed out"},
		{"cancelled", []ciCheck{done("e2e", "cancelled")}, time.Minute, ciFail, "cancelled"},
		{"a status error", []ciCheck{done("ci/jenkins", "error")}, time.Minute, ciFail, "ci/jenkins"},
	}
	for _, c := range cases {
		got, detail := judgeCI(c.checks, c.age)
		if got != c.want || !strings.Contains(detail, c.detail) {
			t.Errorf("%s: got %v %q, want %v containing %q", c.name, got, detail, c.want, c.detail)
		}
	}
}

func TestCIReadError(t *testing.T) {
	if err := ciReadError(errString("github GET /repos/a/b/commits/c/check-runs: 403 Forbidden Resource not accessible by integration")); !isUnreadable(err) {
		t.Fatal("a 403 is not marked unreadable")
	}
	if err := ciReadError(errString("github GET /x: 502 Bad Gateway ")); isUnreadable(err) {
		t.Fatal("a 502 is marked unreadable: it should be retried")
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func isUnreadable(err error) bool {
	return err != nil && strings.HasPrefix(err.Error(), errCIUnreadable.Error())
}
