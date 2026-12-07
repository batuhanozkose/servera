package server

import (
	"net/url"
	"testing"
)

func TestSourceURL(t *testing.T) {
	got := sourceURL("postgres", map[string]string{"POSTGRES_USER": "postgres", "POSTGRES_PASSWORD": "p@ss/w:rd#1", "POSTGRES_DB": "railway"}, "x.proxy.rlwy.net", 12345)
	u, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	pw, _ := u.User.Password()
	if u.Scheme != "postgresql" || u.Host != "x.proxy.rlwy.net:12345" || u.Path != "/railway" || pw != "p@ss/w:rd#1" || u.Query().Get("sslmode") != "require" {
		t.Errorf("postgres URL %q parses to %+v", got, u)
	}
	if sourceURL("postgres", map[string]string{}, "h", 1) != "" {
		t.Error("URL without credentials")
	}
	m := sourceURL("mongo", map[string]string{"MONGO_INITDB_ROOT_USERNAME": "mongo", "MONGO_INITDB_ROOT_PASSWORD": "s3cret"}, "h", 27017)
	if mu, _ := url.Parse(m); mu.Query().Get("authSource") != "admin" || mu.User.Username() != "mongo" {
		t.Errorf("mongo URL %q", m)
	}
}
