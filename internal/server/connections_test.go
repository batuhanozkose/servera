package server

import (
	"reflect"
	"testing"

	"github.com/google/uuid"
)

func TestServiceConnections(t *testing.T) {
	api := Service{ID: uuid.New(), Name: "api", Slug: "api"}
	web := Service{ID: uuid.New(), Name: "Web App", Slug: "web-app"}
	worker := Service{ID: uuid.New(), Name: "worker", Slug: "worker"}
	pg := Service{ID: uuid.New(), Name: "Postgres", Slug: "postgres"}
	redis := Service{ID: uuid.New(), Name: "Redis", Slug: "redis"}
	services := []Service{api, web, worker, pg, redis}
	v := func(svc *Service, key, value string) Variable {
		var id *uuid.UUID
		if svc != nil {
			id = &svc.ID
		}
		return Variable{ServiceID: id, Key: key, Value: value}
	}
	vars := []Variable{
		// direct references, by name and case-insensitively
		v(&api, "DATABASE_URL", "${{Postgres.DATABASE_URL}}"),
		v(&api, "PGHOST", "${{ postgres.PGHOST }}"),
		// through a shared variable
		v(nil, "CACHE", "${{Redis.REDIS_URL}}"),
		v(&api, "REDIS_URL", "${{shared.CACHE}}"),
		// a private hostname written out
		v(&web, "API_URL", "http://api.servera.internal:3000"),
		v(&worker, "PG", "postgres.railway.internal"),
		// through a variable of the same service
		v(&worker, "BASE", "${{Redis.REDIS_URL}}"),
		v(&worker, "QUEUE_URL", "${{BASE}}/1"),
		// a reference to itself and to an unknown service draw nothing
		v(&api, "SELF", "${{api.PORT}}"),
		v(&api, "GONE", "${{deleted.URL}}"),
		// cycles terminate
		v(&worker, "A", "${{B}}"),
		v(&worker, "B", "${{A}}"),
		// a shared variable nobody references connects nobody
		v(nil, "UNUSED", "${{Postgres.DATABASE_URL}}"),
	}

	got := map[[2]uuid.UUID][]string{}
	for _, c := range serviceConnections(services, vars) {
		got[[2]uuid.UUID{c.From, c.To}] = c.Keys
	}
	want := map[[2]uuid.UUID][]string{
		{api.ID, pg.ID}:       {"DATABASE_URL", "PGHOST"},
		{api.ID, redis.ID}:    {"REDIS_URL"},
		{web.ID, api.ID}:      {"API_URL"},
		{worker.ID, pg.ID}:    {"PG"},
		{worker.ID, redis.ID}: {"BASE", "QUEUE_URL"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("connections:\n got %v\nwant %v", got, want)
	}
}

// Railway quotes service names with dots or spaces in references:
// ${{"api.example.com".VITE_API_URL}}. They resolve and draw connections like plain names.
func TestQuotedReferenceScope(t *testing.T) {
	for raw, want := range map[string]string{
		`"shop.example.com"`: "shop.example.com",
		` 'My App' `:          "My App",
		` Postgres `:          "Postgres",
		`"unbalanced`:         `"unbalanced`,
		``:                    "",
	} {
		if got := refScope(raw); got != want {
			t.Errorf("refScope(%q) = %q, want %q", raw, got, want)
		}
	}
	site := Service{ID: uuid.New(), Name: "shop.example.com", Slug: "shop-example-com"}
	admin := Service{ID: uuid.New(), Name: "backoffice.shop.example.com", Slug: "backoffice-shop-example-com"}
	conns := serviceConnections([]Service{site, admin}, []Variable{
		{ServiceID: &admin.ID, Key: "VITE_API_URL", Value: `${{"shop.example.com".VITE_API_URL}}`},
		{ServiceID: &site.ID, Key: "VITE_API_URL", Value: "https://api.example.com"},
	})
	if len(conns) != 1 || conns[0].From != admin.ID || conns[0].To != site.ID {
		t.Fatalf("connections = %+v, want backoffice → site", conns)
	}
}
