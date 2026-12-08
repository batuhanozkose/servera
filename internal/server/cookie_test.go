package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSessionCookieName(t *testing.T) {
	s := &Server{}
	plain := httptest.NewRequest(http.MethodPost, "http://servera.localhost/api/v1/auth/login", nil)
	behindEdge := httptest.NewRequest(http.MethodPost, "http://app.example.com/api/v1/auth/login", nil)
	behindEdge.Header.Set("X-Forwarded-Proto", "https")

	w := httptest.NewRecorder()
	s.setSessionCookie(w, behindEdge, "tok")
	c := w.Result().Cookies()[0]
	// The __Host- prefix is only honoured by browsers with Secure, Path=/ and no Domain.
	if c.Name != "__Host-servera_session" || !c.Secure || c.Path != "/" || c.Domain != "" || !c.HttpOnly {
		t.Errorf("HTTPS session cookie: %+v", c)
	}

	w = httptest.NewRecorder()
	s.setSessionCookie(w, plain, "tok")
	if c := w.Result().Cookies()[0]; c.Name != "servera_session" || c.Secure {
		t.Errorf("development session cookie: %+v", c)
	}

	// A cookie an app on a sibling subdomain set for the parent domain has the plain name, which an
	// HTTPS dashboard never reads.
	behindEdge.AddCookie(&http.Cookie{Name: "servera_session", Value: "tossed"})
	if _, err := behindEdge.Cookie(sessionCookieName(behindEdge)); err == nil {
		t.Error("the dashboard read a cookie a sibling subdomain could have set")
	}
}
