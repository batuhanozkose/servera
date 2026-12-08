package server

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// refRe matches variable references: ${{ Service.VAR }}, ${{ shared.VAR }} and ${{ VAR }}
// (a variable of the same service). Service names may contain dots and spaces
// (e.g. ${{api.example.com.PORT}}); the last dot separates the variable name.
var refRe = regexp.MustCompile(`\$\{\{\s*(?:([^{}]+?)\.)?([A-Za-z_][A-Za-z0-9_]*)\s*\}\}`)

// refScope is the service a reference names, without the spaces around it and without the quotes
// Railway uses for names with dots or spaces: ${{"api.example.com".URL}}, ${{'My App'.URL}}.
func refScope(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

// ResolvedEnv computes the final environment of a service in an environment:
//
//  1. Servera-provided variables (PORT, SERVERA_*, and RAILWAY_* aliases for imported apps)
//  2. shared variables of the environment
//  3. the service's own variables (win over shared ones)
//
// then expands ${{Service.VAR}} and ${{shared.VAR}} references, recursively, with cycle
// detection. References to unknown variables resolve to an empty string and are
// reported in the returned warnings.
func (s *Server) ResolvedEnv(ctx context.Context, projectID, envID, serviceID uuid.UUID, deploymentID *uuid.UUID) (map[string]string, []string, error) {
	resolve, err := s.envResolver(ctx, projectID, envID)
	if err != nil {
		return nil, nil, err
	}
	env, warnings := resolve(serviceID, deploymentID)
	return env, warnings, nil
}

// envResolver loads what resolving needs once for an environment and returns a function that
// resolves one service's environment from it, so a caller that needs every service (the canvas)
// reads the database once instead of once per service.
func (s *Server) envResolver(ctx context.Context, projectID, envID uuid.UUID) (func(serviceID uuid.UUID, deploymentID *uuid.UUID) (map[string]string, []string), error) {
	vars, err := s.store.ListVariables(ctx, envID, nil, true)
	if err != nil {
		return nil, err
	}
	services, err := s.store.ListServices(ctx, projectID)
	if err != nil {
		return nil, err
	}
	project, err := s.store.GetProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	env, err := s.store.GetEnvironment(ctx, envID)
	if err != nil {
		return nil, err
	}
	domains, err := s.store.EnvironmentDomains(ctx, envID)
	if err != nil {
		return nil, err
	}
	tcpProxies, err := s.store.EnvironmentTCPProxies(ctx, envID)
	if err != nil {
		return nil, err
	}

	buckets, err := s.store.EnvironmentBuckets(ctx, envID)
	if err != nil {
		return nil, err
	}

	byID := map[uuid.UUID]Service{}
	bySlugOrName := map[string]Service{}
	for _, sv := range services {
		byID[sv.ID] = sv
		bySlugOrName[strings.ToLower(sv.Slug)] = sv
		bySlugOrName[strings.ToLower(sv.Name)] = sv
	}

	// scopes: "shared" and each service id → key → raw value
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

	// Provided variables for every service, so ${{api.SERVERA_PRIVATE_DOMAIN}} works.
	provided := func(sv Service) map[string]string {
		m := map[string]string{
			"SERVERA_SERVICE_ID":       sv.ID.String(),
			"SERVERA_SERVICE_NAME":     sv.Name,
			"SERVERA_PROJECT_ID":       project.ID.String(),
			"SERVERA_PROJECT_NAME":     project.Name,
			"SERVERA_ENVIRONMENT_ID":   env.ID.String(),
			"SERVERA_ENVIRONMENT_NAME": env.Name,
			"SERVERA_PRIVATE_DOMAIN":   sv.Slug + ".servera.internal",
		}
		for _, d := range domains {
			if d.ServiceID == sv.ID {
				if _, ok := m["SERVERA_PUBLIC_DOMAIN"]; !ok {
					m["SERVERA_PUBLIC_DOMAIN"] = d.Hostname
				}
			}
		}
		for _, p := range tcpProxies {
			if p.ServiceID == sv.ID {
				if _, ok := m["SERVERA_TCP_PROXY_PORT"]; !ok {
					m["SERVERA_TCP_PROXY_DOMAIN"] = s.tcpProxyHost(ctx, sv.ID, envID)
					m["SERVERA_TCP_PROXY_PORT"] = strconv.Itoa(p.PublicPort)
					m["SERVERA_TCP_APPLICATION_PORT"] = strconv.Itoa(p.ApplicationPort)
				}
			}
		}
		// Compatibility for apps imported from Railway.
		for k, v := range map[string]string{
			"RAILWAY_SERVICE_ID": "SERVERA_SERVICE_ID", "RAILWAY_SERVICE_NAME": "SERVERA_SERVICE_NAME",
			"RAILWAY_PROJECT_ID": "SERVERA_PROJECT_ID", "RAILWAY_PROJECT_NAME": "SERVERA_PROJECT_NAME",
			"RAILWAY_ENVIRONMENT_ID": "SERVERA_ENVIRONMENT_ID", "RAILWAY_ENVIRONMENT_NAME": "SERVERA_ENVIRONMENT_NAME",
			"RAILWAY_ENVIRONMENT": "SERVERA_ENVIRONMENT_NAME", "RAILWAY_PUBLIC_DOMAIN": "SERVERA_PUBLIC_DOMAIN",
			"RAILWAY_TCP_PROXY_DOMAIN": "SERVERA_TCP_PROXY_DOMAIN", "RAILWAY_TCP_PROXY_PORT": "SERVERA_TCP_PROXY_PORT",
			"RAILWAY_TCP_APPLICATION_PORT": "SERVERA_TCP_APPLICATION_PORT",
		} {
			if val, ok := m[v]; ok {
				m[k] = val
			}
		}
		m["RAILWAY_PRIVATE_DOMAIN"] = sv.Slug + ".railway.internal"
		if b, ok := buckets[sv.ID]; ok {
			for k, v := range s.bucketVariables(b) {
				m[k] = v
			}
		}
		return m
	}

	// lookupScope returns the variables visible under a scope name and a canonical key
	// for cycle detection.
	lookupScope := func(scope string) (map[string]string, string, bool) {
		if strings.EqualFold(scope, "shared") {
			return shared, "shared", true
		}
		sv, ok := bySlugOrName[strings.ToLower(strings.TrimSpace(scope))]
		if !ok {
			return nil, "", false
		}
		m := provided(sv)
		for k, v := range perService[sv.ID] {
			m[k] = v
		}
		return m, "svc:" + sv.ID.String(), true
	}

	return func(serviceID uuid.UUID, deploymentID *uuid.UUID) (map[string]string, []string) {
		var warnings []string
		var expand func(val, owner string, depth int, seen map[string]bool) string
		expand = func(val, owner string, depth int, seen map[string]bool) string {
			if depth > 10 {
				warnings = append(warnings, "variable references nested too deeply")
				return val
			}
			return refRe.ReplaceAllStringFunc(val, func(m string) string {
				sub := refRe.FindStringSubmatch(m)
				scope, key := refScope(sub[1]), sub[2]
				if scope == "" {
					scope = owner // ${{VAR}} refers to the same service
				}
				vars, canon, ok := lookupScope(scope)
				if !ok {
					warnings = append(warnings, fmt.Sprintf("reference to unknown service %q", scope))
					return ""
				}
				id := canon + "." + key
				if seen[id] {
					warnings = append(warnings, "circular variable reference: "+scope+"."+key)
					return ""
				}
				raw, ok := vars[key]
				if !ok {
					warnings = append(warnings, fmt.Sprintf("reference to unknown variable %s.%s", scope, key))
					return ""
				}
				next := map[string]bool{id: true}
				for k := range seen {
					next[k] = true
				}
				// A referenced variable's own ${{VAR}} references belong to its service.
				nextOwner := scope
				if canon == "shared" {
					nextOwner = owner
				}
				return expand(raw, nextOwner, depth+1, next)
			})
		}

		self := byID[serviceID]
		out := provided(self)
		if deploymentID != nil {
			out["SERVERA_DEPLOYMENT_ID"] = deploymentID.String()
			out["RAILWAY_DEPLOYMENT_ID"] = deploymentID.String()
		}
		for k, v := range shared {
			out[k] = v
		}
		for k, v := range perService[serviceID] {
			out[k] = v
		}
		for k, v := range out {
			out[k] = expand(v, self.Slug, 0, map[string]bool{"svc:" + self.ID.String() + "." + k: true})
		}
		return out, warnings
	}, nil
}

// servicePort decides the port a service listens on: the configured port, else PORT
// from its variables, else 8080 (and PORT=8080 is injected so frameworks pick it up).
func servicePort(cfgPort int, env map[string]string) int {
	if cfgPort > 0 {
		return cfgPort
	}
	if p, err := strconv.Atoi(env["PORT"]); err == nil && p > 0 {
		return p
	}
	return 8080
}
