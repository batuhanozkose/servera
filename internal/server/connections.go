package server

import (
	"slices"
	"strings"

	"github.com/google/uuid"
)

// Connection says that one service uses another: one or more of its variables reference the
// other service (${{Postgres.DATABASE_URL}}), directly or through a shared variable, or name
// its private hostname (postgres.servera.internal). The canvas draws it as a line.
type Connection struct {
	From uuid.UUID `json:"from"`
	To   uuid.UUID `json:"to"`
	// Keys are the variables of From that lead to To, sorted.
	Keys []string `json:"keys"`
}

// serviceConnections derives the connections between services from the variables of one
// environment. Only names of variables are returned, never values.
func serviceConnections(services []Service, vars []Variable) []Connection {
	bySlugOrName := map[string]uuid.UUID{}
	hosts := map[uuid.UUID][]string{}
	for _, sv := range services {
		bySlugOrName[strings.ToLower(sv.Slug)] = sv.ID
		bySlugOrName[strings.ToLower(sv.Name)] = sv.ID
		slug := strings.ToLower(sv.Slug)
		hosts[sv.ID] = []string{slug + ".servera.internal", slug + ".railway.internal"}
	}
	shared := map[string]string{}
	perService := map[uuid.UUID]map[string]string{}
	for _, v := range vars {
		if v.ServiceID == nil {
			shared[v.Key] = v.Value
			continue
		}
		if perService[*v.ServiceID] == nil {
			perService[*v.ServiceID] = map[string]string{}
		}
		perService[*v.ServiceID][v.Key] = v.Value
	}

	// scan collects the services a value leads to. owner is the service whose ${{VAR}}
	// references the value resolves against; seen guards against reference cycles.
	var scan func(value string, owner uuid.UUID, depth int, seen map[string]bool, into map[uuid.UUID]bool)
	scan = func(value string, owner uuid.UUID, depth int, seen map[string]bool, into map[uuid.UUID]bool) {
		if depth > 5 {
			return
		}
		lower := strings.ToLower(value)
		for id, hs := range hosts {
			for _, h := range hs {
				if strings.Contains(lower, h) {
					into[id] = true
				}
			}
		}
		for _, m := range refRe.FindAllStringSubmatch(value, -1) {
			scope, key := strings.TrimSpace(m[1]), m[2]
			switch {
			case scope == "":
				id := owner.String() + "." + key
				if raw, ok := perService[owner][key]; ok && !seen[id] {
					seen[id] = true
					scan(raw, owner, depth+1, seen, into)
				}
			case strings.EqualFold(scope, "shared"):
				id := "shared." + key
				if raw, ok := shared[key]; ok && !seen[id] {
					seen[id] = true
					scan(raw, owner, depth+1, seen, into)
				}
			default:
				if id, ok := bySlugOrName[strings.ToLower(scope)]; ok {
					into[id] = true
				}
			}
		}
	}

	type pair struct{ from, to uuid.UUID }
	keys := map[pair][]string{}
	for svcID, vs := range perService {
		for key, value := range vs {
			targets := map[uuid.UUID]bool{}
			scan(value, svcID, 0, map[string]bool{svcID.String() + "." + key: true}, targets)
			for to := range targets {
				if to == svcID {
					continue
				}
				p := pair{svcID, to}
				keys[p] = append(keys[p], key)
			}
		}
	}

	out := make([]Connection, 0, len(keys))
	for p, ks := range keys {
		slices.Sort(ks)
		out = append(out, Connection{From: p.from, To: p.to, Keys: ks})
	}
	slices.SortFunc(out, func(a, b Connection) int {
		if c := strings.Compare(a.From.String(), b.From.String()); c != 0 {
			return c
		}
		return strings.Compare(a.To.String(), b.To.String())
	})
	return out
}
