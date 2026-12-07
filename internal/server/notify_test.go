package server

import (
	"testing"

	"github.com/google/uuid"
)

func TestChannelWants(t *testing.T) {
	p1, p2 := uuid.New(), uuid.New()
	c := NotificationChannel{Enabled: true, Events: []string{EventNodeOffline, EventDeploymentFailed}, Projects: []uuid.UUID{p1}}
	cases := []struct {
		ev   *Event
		want bool
	}{
		{&Event{Type: EventNodeOffline}, true},                      // platform event: no project
		{&Event{Type: EventDeploymentFailed, projectID: p1}, true},  // subscribed project
		{&Event{Type: EventDeploymentFailed, projectID: p2}, false}, // other project
		{&Event{Type: EventBackupFailed, projectID: p1}, false},     // not subscribed
		{&Event{Type: EventTest}, true},                             // tests always go out
	}
	for _, tc := range cases {
		if got := c.wants(tc.ev); got != tc.want {
			t.Errorf("%s/%v: got %v", tc.ev.Type, tc.ev.projectID, got)
		}
	}
	c.Enabled = false
	if c.wants(&Event{Type: EventNodeOffline}) {
		t.Error("a disabled channel received an event")
	}
	all := NotificationChannel{Enabled: true, Events: channelEvents()}
	if !all.wants(&Event{Type: EventDrillFailed, projectID: p2}) {
		t.Error("a channel for all projects missed a project event")
	}
}

func TestSMTPValidate(t *testing.T) {
	ok := smtpSettings{Host: "smtp.example.com", Port: 587, From: "a@example.com"}
	if ok.validate() != nil {
		t.Fatal("valid settings rejected")
	}
	for _, bad := range []smtpSettings{{Port: 587, From: "a@b"}, {Host: "h", From: "a@b"}, {Host: "h", Port: 25, From: "nobody"}, {Host: "h", Port: 25, From: "a@b", TLS: "ssl3"}} {
		if bad.validate() == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}
