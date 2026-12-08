package server

import "testing"

func TestLayeredLayout(t *testing.T) {
	// studio uses api, api and web use Postgres; Redis is used by nobody.
	nodes := []layoutNode{
		{ID: "pg", Name: "Postgres", Database: true},
		{ID: "redis", Name: "Redis", Database: true},
		{ID: "api", Name: "api"},
		{ID: "studio", Name: "studio"},
		{ID: "web", Name: "web"},
	}
	edges := [][2]string{{"studio", "api"}, {"api", "pg"}, {"web", "pg"}}
	p := layeredLayout(nodes, edges)
	y := func(id string) float64 { return p[id][1] }
	if !(y("studio") < y("api") && y("api") < y("pg")) {
		t.Fatalf("a used service must sit below its user: %v", p)
	}
	if y("web") != y("studio") {
		t.Fatalf("services nobody uses start at the top: %v", p)
	}
	if y("redis") != y("pg") {
		t.Fatalf("an unused database belongs on the bottom row: %v", p)
	}
	seen := map[[2]float64]string{}
	for id, xy := range p {
		if other, ok := seen[xy]; ok {
			t.Fatalf("%s and %s overlap at %v", id, other, xy)
		}
		seen[xy] = id
	}
	// A cycle must not loop forever.
	_ = layeredLayout([]layoutNode{{ID: "a"}, {ID: "b"}}, [][2]string{{"a", "b"}, {"b", "a"}})
}
