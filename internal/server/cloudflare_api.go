package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// ---- Settings → Domains -------------------------------------------------------------------------

type cloudflareStatus struct {
	Connected bool     `json:"connected"`
	Zones     []string `json:"zones" nullable:"false"`
	Error     string   `json:"error,omitempty"`
	// Domains are the custom domains of services that fall in one of the zones, with the service
	// they belong to, so the settings can say what each zone serves.
	Domains []cfZoneDomain `json:"domains" nullable:"false"`
}

// cfZoneDomain is a custom domain in one of the token's zones, and where it is used.
type cfZoneDomain struct {
	Zone            string    `json:"zone"`
	Hostname        string    `json:"hostname"`
	DNSState        string    `json:"dnsState" enum:"unchecked,local,missing,elsewhere,proxied,ready,live,error"`
	SetUpByServera  bool      `json:"setUpByServera"`
	ProjectID       uuid.UUID `json:"projectId"`
	ProjectName     string    `json:"projectName"`
	EnvironmentID   uuid.UUID `json:"environmentId"`
	EnvironmentName string    `json:"environmentName"`
	ServiceID       uuid.UUID `json:"serviceId"`
	ServiceName     string    `json:"serviceName"`
	ServiceKind     string    `json:"serviceKind"`
	ServiceTemplate string    `json:"serviceTemplate"`
	ServiceIcon     string    `json:"serviceIcon"`
	SourceType      string    `json:"sourceType"`
	Repo            string    `json:"repo,omitempty"`
}

// zoneDomains returns the custom domains that fall in one of zones (the longest zone wins).
func (s *Server) zoneDomains(ctx context.Context, zones []string) ([]cfZoneDomain, error) {
	out := []cfZoneDomain{}
	if len(zones) == 0 {
		return out, nil
	}
	rows, err := s.store.db.Query(ctx, `SELECT d.hostname, coalesce(d.dns_state,''), d.cf_state IS NOT NULL,
		p.id, p.name, e.id, e.name, sv.id, sv.name, sv.kind, sv.template, sv.icon,
		coalesce(si.config->'source'->>'type',''), coalesce(si.config->'source'->>'repo','')
		FROM domains d
		JOIN services sv ON sv.id=d.service_id AND sv.deleted_at IS NULL
		JOIN projects p ON p.id=sv.project_id AND p.deleted_at IS NULL
		JOIN environments e ON e.id=d.environment_id AND e.deleted_at IS NULL
		LEFT JOIN service_instances si ON si.service_id=sv.id AND si.environment_id=d.environment_id
		WHERE d.kind='custom' ORDER BY d.hostname`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d cfZoneDomain
		if err := rows.Scan(&d.Hostname, &d.DNSState, &d.SetUpByServera, &d.ProjectID, &d.ProjectName, &d.EnvironmentID,
			&d.EnvironmentName, &d.ServiceID, &d.ServiceName, &d.ServiceKind, &d.ServiceTemplate, &d.ServiceIcon,
			&d.SourceType, &d.Repo); err != nil {
			return nil, err
		}
		if d.Zone = zoneOf(d.Hostname, zones); d.Zone != "" {
			out = append(out, d)
		}
	}
	return out, rows.Err()
}

// zoneOf is the longest of zones that host is, or is under; "" for none.
func zoneOf(host string, zones []string) string {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	best := ""
	for _, z := range zones {
		z = strings.ToLower(z)
		if (host == z || strings.HasSuffix(host, "."+z)) && len(z) > len(best) {
			best = z
		}
	}
	return best
}

func zoneNames(zs []cfZone) []string {
	out := make([]string, len(zs))
	for i, z := range zs {
		out[i] = z.Name
	}
	return out
}

// GET /settings/cloudflare
func (s *Server) getCloudflare(w http.ResponseWriter, r *http.Request) {
	st := cloudflareStatus{Zones: []string{}, Domains: []cfZoneDomain{}}
	c, err := s.cloudflare(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	if c != nil {
		st.Connected = true
		if zs, err := s.cloudflareZones(r.Context(), c); err != nil {
			st.Error = cfTrouble(err)
		} else {
			st.Zones = zoneNames(zs)
			if st.Domains, err = s.zoneDomains(r.Context(), st.Zones); err != nil {
				s.fail(w, err)
				return
			}
		}
	}
	writeJSON(w, http.StatusOK, st)
}

// PUT /settings/cloudflare {token}: saved only when the token works and can see at least one zone.
func (s *Server) putCloudflare(w http.ResponseWriter, r *http.Request) {
	var in cloudflareSettings
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	in.Token = strings.TrimSpace(in.Token)
	if in.Token == "" {
		writeError(w, http.StatusBadRequest, "paste a Cloudflare API token")
		return
	}
	c := &cfClient{base: s.cfg.CloudflareAPI, token: in.Token, http: s.outbound}
	zs, err := c.zones(r.Context())
	// No domain is needed to publish at the free name, only an account.
	account := false
	if len(zs) == 0 && s.freeName() != "" && (s.private() || s.freeDoor()) {
		as, aerr := c.accounts(r.Context())
		if account = aerr == nil && len(as) > 0; account {
			err = nil
		}
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "Cloudflare did not accept the token: "+strings.TrimPrefix(err.Error(), "Cloudflare: "))
		return
	}
	if len(zs) == 0 && !account {
		writeError(w, http.StatusBadRequest, "the token works but cannot see any domain: give it Zone → Zone → Read and Zone → DNS → Edit for your domains")
		return
	}
	if why := s.publishedTrouble(r.Context(), c, zs); why != "" {
		writeError(w, http.StatusBadRequest, why)
		return
	}
	if err := s.saveSealed(r.Context(), settingCloudflare, in); err != nil {
		s.fail(w, err)
		return
	}
	s.cfCache.mu.Lock()
	s.cfCache.token, s.cfCache.zones, s.cfCache.fetched = in.Token, zs, time.Now()
	s.cfCache.mu.Unlock()
	s.audit(r, nil, "settings.cloudflare.save", "settings", nil, map[string]any{"zones": zoneNames(zs)})
	st := cloudflareStatus{Connected: true, Zones: zoneNames(zs)}
	if st.Domains, err = s.zoneDomains(r.Context(), st.Zones); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// publishedTrouble says why a token could not keep this installation published as it is now.
func (s *Server) publishedTrouble(ctx context.Context, c *cfClient, zones []cfZone) string {
	if s.privateNames() == nil {
		return ""
	}
	if s.freeDoor() {
		return freeDoorTrouble(ctx, c, s.doorNow.Load().Account)
	}
	z, ok := zoneFor(zones, s.panelDomain())
	if !ok {
		return "the token cannot edit the zone of " + s.panelDomain() + ", where this installation is published"
	}
	return tunnelTrouble(ctx, c, z.Account.ID)
}

// DELETE /settings/cloudflare. Records already set up stay in Cloudflare; Move Back needs the token.
func (s *Server) deleteCloudflare(w http.ResponseWriter, r *http.Request) {
	if _, err := s.store.db.Exec(r.Context(), `DELETE FROM settings WHERE key=$1`, settingCloudflare); err != nil {
		s.fail(w, err)
		return
	}
	s.cfCache.mu.Lock()
	s.cfCache.token, s.cfCache.zones = "", nil
	s.cfCache.mu.Unlock()
	s.audit(r, nil, "settings.cloudflare.delete", "settings", nil, nil)
	w.WriteHeader(http.StatusNoContent)
}

// ---- a domain's setup ---------------------------------------------------------------------------

// cfDomainCtx loads a custom domain an owner may set up through Cloudflare, with the client, its
// zone and the records it needs.
type cfDomainCtx struct {
	d       Domain
	project uuid.UUID
	c       *cfClient
	zone    cfZone
	targets []cfRecord
}

var errNoCloudflare = errors.New("Cloudflare is not connected: add an API token in Settings → Domains")

func badRequest(msg string) error { return validationError{errors.New(msg)} }

func (s *Server) cloudflareDomain(r *http.Request, min string) (cfDomainCtx, error) {
	if s.tunnelEnabled() {
		return cfDomainCtx{}, badRequest("on this installation the Cloudflare tunnel keeps every domain's record itself")
	}
	if s.private() {
		return cfDomainCtx{}, badRequest(errPrivate("a domain can be set up"))
	}
	var x cfDomainCtx
	if !s.isInstanceAdmin(r) {
		return x, errForbidden
	}
	id, err := uuidParam(r, "domainID")
	if err != nil {
		return x, err
	}
	if x.d, err = s.store.GetDomain(r.Context(), id); err != nil {
		return x, err
	}
	x, err = s.cloudflareDomainFor(r.Context(), x.d)
	if err != nil {
		return x, err
	}
	// The administrator holds the Cloudflare token, and still changes DNS only for domains of
	// projects they administer (ADR 0042).
	if err := s.authorizeProject(r, x.project, min); err != nil {
		return x, err
	}
	return x, nil
}

// cloudflareDomainFor loads what setting a custom domain up through Cloudflare needs; the caller
// has checked who asks.
func (s *Server) cloudflareDomainFor(ctx context.Context, d Domain) (cfDomainCtx, error) {
	x := cfDomainCtx{d: d}
	sv, err := s.store.GetService(ctx, x.d.ServiceID)
	if err != nil {
		return x, err
	}
	x.project = sv.ProjectID
	if x.d.Kind != "custom" {
		return x, badRequest("only custom domains are set up in Cloudflare")
	}
	if x.c, err = s.cloudflare(ctx); err != nil {
		return x, err
	}
	if x.c == nil {
		return x, badRequest(errNoCloudflare.Error())
	}
	zs, err := s.cloudflareZones(ctx, x.c)
	if err != nil {
		return x, err
	}
	var ok bool
	if x.zone, ok = zoneFor(zs, x.d.Hostname); !ok {
		return x, badRequest(fmt.Sprintf("the Cloudflare token cannot edit a zone that holds %s", x.d.Hostname))
	}
	all, err := s.store.ListDomains(ctx, x.d.ServiceID, x.d.EnvironmentID)
	if err != nil {
		return x, err
	}
	generated := ""
	for _, o := range all {
		if o.Kind == "generated" {
			generated = o.Hostname
			break
		}
	}
	if x.targets, err = s.cfTargets(x.d, generated, s.publicAddrs(ctx)); err != nil {
		return x, badRequest(err.Error())
	}
	return x, nil
}

func (x cfDomainCtx) plan(ctx context.Context) (CloudflarePlan, error) {
	current, err := x.c.addressRecords(ctx, x.zone.ID, x.d.Hostname)
	if err != nil {
		return CloudflarePlan{}, err
	}
	return planCloudflare(x.zone.Name, current, x.wanted(current)), nil
}

// wanted are the targets, each with the proxy as it is on the record Servera made for it: that one is in place
// however its proxy stands, which went on once the domain was live.
func (x cfDomainCtx) wanted(current []cfRecord) []cfRecord {
	if x.d.Cloudflare == nil {
		return x.targets
	}
	out := slices.Clone(x.targets)
	for i, t := range out {
		for _, r := range current {
			if r.leadsAs(t) && slices.ContainsFunc(x.d.Cloudflare.Created, func(c cfRecord) bool { return c.ID == r.ID }) {
				out[i].Proxied = r.Proxied
			}
		}
	}
	return out
}

// GET /domains/{domainID}/cloudflare: what Set Up with Cloudflare would change.
func (s *Server) getDomainCloudflare(w http.ResponseWriter, r *http.Request) {
	x, err := s.cloudflareDomain(r, routeAccess(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	p, err := x.plan(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// respondDomain checks the domain again and answers with it, as the domain list shows it.
func (s *Server) respondDomain(w http.ResponseWriter, r *http.Request, d Domain) {
	d, _ = s.checkDomain(r.Context(), d)
	all, _ := s.store.ListDomains(r.Context(), d.ServiceID, d.EnvironmentID)
	all = s.withRecords(r.Context(), all)
	s.withCloudflareZones(r.Context(), all)
	for _, x := range all {
		if x.ID == d.ID {
			x.DNS = d.DNS
			d = x
		}
	}
	writeJSON(w, http.StatusOK, d)
}

type applyDomainCloudflareRequest struct {
	domainParams
	Hash string `json:"hash" description:"The hash returned by the Cloudflare plan."`
}

// POST /domains/{domainID}/cloudflare {hash}: apply the plan the owner confirmed.
func (s *Server) applyDomainCloudflare(w http.ResponseWriter, r *http.Request) {
	x, err := s.cloudflareDomain(r, routeAccess(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	var in applyDomainCloudflareRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	p, err := x.plan(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	if in.Hash != p.Hash {
		writeError(w, http.StatusConflict, "the records in Cloudflare changed since you reviewed them; review the change again")
		return
	}
	if !p.Done {
		if err := s.applyDomainPlan(r.Context(), &x, p); err != nil {
			s.fail(w, err)
			return
		}
		s.audit(r, &x.project, "domain.cloudflare.apply", "domain", &x.d.ID, map[string]any{"hostname": x.d.Hostname, "changes": p.Changes})
	}
	s.respondDomain(w, r, x.d)
}

// applyDomainPlan carries out a reviewed plan and records the setup with the domain.
func (s *Server) applyDomainPlan(ctx context.Context, x *cfDomainCtx, p CloudflarePlan) error {
	ctx, done, err := s.cloudflareTurn(ctx, x)
	if err != nil {
		return err
	}
	defer done()
	created, previous, err := applyCloudflare(ctx, x.c, x.zone.ID, p)
	if err != nil {
		return fmt.Errorf("nothing was changed: %w", err)
	}
	st := &DomainCloudflare{Zone: x.zone.Name, ZoneID: x.zone.ID, AppliedAt: time.Now().UTC(), Created: created, Previous: previous, Proxy: p.Proxy}
	if x.d.Cloudflare != nil && x.d.Cloudflare.Proxy {
		st.Proxy = true // still to come back from the time before
	}
	if x.d.Cloudflare != nil {
		for _, ch := range p.Changes { // made in an earlier turn, and still what is wanted
			if ch.Action == "keep" && slices.ContainsFunc(x.d.Cloudflare.Created, func(c cfRecord) bool { return c.ID == ch.Before.ID }) {
				st.Created = append(st.Created, *ch.Before)
			}
		}
	}
	if x.d.Cloudflare != nil && len(x.d.Cloudflare.Previous) > 0 {
		st.Previous = x.d.Cloudflare.Previous // Move Back goes to how it was before Servera, not in between
	}
	if err := s.store.SaveDomainCloudflare(ctx, x.d.ID, st); err != nil {
		return err
	}
	x.d.Cloudflare = st
	return nil
}

// revertDomain is Move Back for one domain: the records Servera replaced come back.
func (s *Server) revertDomain(ctx context.Context, x *cfDomainCtx) error {
	ctx, done, err := s.cloudflareTurn(ctx, x)
	if err != nil {
		return err
	}
	defer done()
	if x.d.Cloudflare == nil {
		return nil
	}
	if err := revertCloudflare(ctx, x.c, *x.d.Cloudflare); err != nil {
		return err
	}
	if err := s.store.SaveDomainCloudflare(ctx, x.d.ID, nil); err != nil {
		return err
	}
	x.d.Cloudflare = nil
	return nil
}

// POST /domains/{domainID}/cloudflare/revert: Move Back.
func (s *Server) revertDomainCloudflare(w http.ResponseWriter, r *http.Request) {
	x, err := s.cloudflareDomain(r, routeAccess(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	if x.d.Cloudflare == nil {
		writeError(w, http.StatusConflict, "this domain was not set up through Cloudflare by Servera")
		return
	}
	restored := x.d.Cloudflare.Previous
	if err := s.revertDomain(r.Context(), &x); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	s.audit(r, &x.project, "domain.cloudflare.revert", "domain", &x.d.ID, map[string]any{"hostname": x.d.Hostname, "restored": restored})
	s.respondDomain(w, r, x.d)
}

type proxyDomainCloudflareRequest struct {
	domainParams
	Proxied bool `json:"proxied,omitempty" default:"false"`
}

// POST /domains/{domainID}/cloudflare/proxy {proxied}: the orange cloud for the records Servera
// created. Turning it on needs a working certificate first, or Cloudflare cannot reach the origin.
func (s *Server) proxyDomainCloudflare(w http.ResponseWriter, r *http.Request) {
	x, err := s.cloudflareDomain(r, routeAccess(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	var in proxyDomainCloudflareRequest
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if x.d.Cloudflare == nil {
		writeError(w, http.StatusConflict, "set the domain up through Cloudflare first")
		return
	}
	// Local is as far as a domain comes whose certificate is not a public one.
	if in.Proxied && x.d.DNS.State != DNSLive && x.d.DNS.State != DNSLocal {
		writeError(w, http.StatusConflict, "turn the proxy on once the domain is Live, so the certificate is in place")
		return
	}
	if err := s.setDomainProxy(r.Context(), &x, in.Proxied); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, &x.project, "domain.cloudflare.proxy", "domain", &x.d.ID, map[string]any{"hostname": x.d.Hostname, "proxied": in.Proxied})
	s.respondDomain(w, r, x.d)
}

// cloudflareTurn lets one change of a domain's records in Cloudflare happen at a time, and reads again what
// Servera set up there: the proxy goes back on by itself (proxyBack), and must not write over a Move Back.
// What begins in the turn is finished and written down (with the context it returns), though the browser went away.
func (s *Server) cloudflareTurn(ctx context.Context, x *cfDomainCtx) (_ context.Context, done func(), err error) {
	ctx = context.WithoutCancel(ctx)
	turn, _ := s.dnsTurns.LoadOrStore(x.d.ID, new(sync.Mutex))
	mu := turn.(*sync.Mutex)
	mu.Lock()
	d, err := s.store.GetDomain(ctx, x.d.ID)
	if err != nil {
		mu.Unlock()
		return nil, nil, err
	}
	x.d.Cloudflare = d.Cloudflare
	return ctx, mu.Unlock, nil
}

// proxyBack turns Cloudflare's proxy on again for a domain that was behind it before Set Up, once the domain
// is live: some apps answer only what comes through Cloudflare, and the server's address was not public. What
// Cloudflare refuses is said with the domain, and tried again with the next check.
func (s *Server) proxyBack(ctx context.Context, d Domain) Domain {
	if d.Cloudflare != nil && d.Cloudflare.ProxyTrial != nil {
		return s.proxyTried(ctx, d)
	}
	if d.Cloudflare != nil && d.Cloudflare.ProxyHeld && (d.DNS.State == DNSLive && d.DNS.Provider == "Cloudflare" || d.DNS.State == DNSLocal) {
		return s.proxyFound(ctx, d)
	}
	// Local: something in front of the edge has the certificate, as in a switch (waitLive).
	if d.Cloudflare == nil || !d.Cloudflare.Proxy || d.Cloudflare.ProxyHeld || d.DNS.State != DNSLive && d.DNS.State != DNSLocal {
		return d
	}
	c, err := s.cloudflare(ctx)
	if err != nil {
		s.log.Warn("read the Cloudflare token", "err", err)
		return d
	}
	x := cfDomainCtx{d: d, c: c}
	ctx, done, err := s.cloudflareTurn(ctx, &x)
	if err != nil {
		s.log.Warn("read the domain", "domain", d.Hostname, "err", err)
		return d
	}
	defer done()
	if x.d.Cloudflare == nil || !x.d.Cloudflare.Proxy || x.d.Cloudflare.ProxyHeld {
		return x.d // meanwhile moved back, or decided by a person
	}
	st := *x.d.Cloudflare
	ours, err := s.recordsAsMade(ctx, c, st)
	if err == nil && ours {
		if s.directTLS(d.Hostname) == "internal" {
			err = proxyUseless("This installation makes its own certificates, which Cloudflare takes only while the zone’s SSL/TLS mode is Full. If it is, turn the proxy on.")
		} else {
			err = s.turnProxyOn(ctx, &x)
		}
	}
	var useless proxyUseless
	switch {
	case errors.As(err, &useless):
		s.log.Warn("Cloudflare's proxy stays off", "domain", d.Hostname, "err", err)
		st = *x.d.Cloudflare
		st.Proxy, st.ProxyHeld, st.ProxyTrouble = true, true, useless.Error()
	case err != nil && x.d.Cloudflare.ProxyTrial != nil:
		s.log.Warn("look after Cloudflare's proxy", "domain", d.Hostname, "err", err)
		return x.d // it is on, and the next check looks at it
	case err != nil:
		why := strings.TrimSuffix(cfTrouble(err), ".") + "."
		if why == st.ProxyTrouble {
			return x.d
		}
		s.log.Warn("could not turn Cloudflare's proxy back on; every check tries again", "domain", d.Hostname, "err", err)
		st.ProxyTrouble = why
	case !ours: // whoever edited them in Cloudflare decides about the proxy too
		st.Proxy, st.ProxyTrouble = false, ""
	default:
		if sv, err := s.store.GetService(ctx, d.ServiceID); err == nil {
			ws := s.store.projectWorkspace(ctx, sv.ProjectID)
			s.store.Audit(ctx, ws, nil, "system", "domain.cloudflare.proxy", "domain", &d.ID, map[string]any{"hostname": d.Hostname, "proxied": true})
			s.publishChange(ctx, &sv.ProjectID, ws, "domain", "domain.cloudflare.proxy", &d.ID)
		}
		return x.d
	}
	if err := s.store.SaveDomainCloudflare(ctx, d.ID, &st); err != nil {
		s.log.Warn("save the domain's Cloudflare setup", "domain", d.Hostname, "err", err)
		return x.d
	}
	x.d.Cloudflare = &st
	return x.d
}

// proxyUseless is why nobody is served with the proxy on, in sentences.
type proxyUseless string

func (e proxyUseless) Error() string { return string(e) }

func (s *Server) uselessBecause(host string, err error) proxyUseless {
	mode := "Full (strict)"
	if s.directTLS(host) == "internal" {
		mode = "Full" // strict refuses a certificate of the installation's own
	}
	switch {
	case errors.Is(err, errWithoutHTTPS):
		return proxyUseless("With it on, Cloudflare sent visitors in circles: the zone’s SSL/TLS mode is Flexible. Set it to " + mode + ", then turn the proxy on.")
	case errors.Is(err, errNoCertificate):
		return "With it on, Cloudflare has no certificate for this name: the free one covers the domain and one level below it, and a new zone waits for its own up to a day. Once there is one, turn the proxy on."
	}
	return proxyUseless("With it on, " + err.Error() + ". Check that the zone’s SSL/TLS mode is " + mode + ", then turn the proxy on.")
}

// turnProxyOn turns the proxy on, in the domain's turn, and off again when nobody is served through it: an
// SSL/TLS mode of the zone that does not fit takes a site down that answered before.
func (s *Server) turnProxyOn(ctx context.Context, x *cfDomainCtx) error {
	if err := s.writeDomainProxy(ctx, x, true); err != nil {
		return err
	}
	known, err := s.lookThrough(ctx, x.d.Hostname, false)
	if err != nil {
		if off := s.writeDomainProxy(ctx, x, false); off != nil {
			return off // it is still on trial: the next check tries again
		}
		return s.uselessBecause(x.d.Hostname, err)
	}
	if known {
		return s.endTrial(ctx, x)
	}
	return nil
}

func (s *Server) endTrial(ctx context.Context, x *cfDomainCtx) error {
	st := *x.d.Cloudflare
	st.ProxyTrial = nil
	if err := s.store.SaveDomainCloudflare(ctx, x.d.ID, &st); err != nil {
		return err
	}
	x.d.Cloudflare = &st
	return nil
}

// proxyTrial is how long a proxy that went on is looked after.
const proxyTrial = time.Hour

// proxyFound notes that a person turned a held proxy on in Cloudflare itself.
func (s *Server) proxyFound(ctx context.Context, d Domain) Domain {
	c, err := s.cloudflare(ctx)
	if err != nil || c == nil {
		return d
	}
	x := cfDomainCtx{d: d, c: c}
	ctx, done, err := s.cloudflareTurn(ctx, &x)
	if err != nil {
		return d
	}
	defer done()
	if x.d.Cloudflare == nil || !x.d.Cloudflare.ProxyHeld {
		return x.d
	}
	st := *x.d.Cloudflare
	st.Created = append([]cfRecord(nil), st.Created...)
	for i, cr := range st.Created {
		now, err := c.record(ctx, st.ZoneID, cr.ID)
		if cr.Proxied = true; err != nil || !now.same(cr) {
			return x.d // off as it was left, or edited: public DNS can be some minutes behind
		}
		st.Created[i] = cr
	}
	st.Proxy, st.ProxyHeld, st.ProxyTrouble = false, false, ""
	if err := s.store.SaveDomainCloudflare(ctx, d.ID, &st); err != nil {
		s.log.Warn("save the domain's Cloudflare setup", "domain", d.Hostname, "err", err)
		return x.d
	}
	x.d.Cloudflare = &st
	return x.d
}

// proxyTried looks whether a proxy that went on a while ago serves, now that public DNS knows of it. What
// can be told by then decides; a look that finds no reason ends the trial after its time.
func (s *Server) proxyTried(ctx context.Context, d Domain) Domain {
	works, over := d.DNS.State == DNSLive && d.DNS.Provider == "Cloudflare", time.Since(*d.Cloudflare.ProxyTrial) > proxyTrial
	if !works && !over && d.DNS.State != DNSProxied {
		return d // the name still leads here directly
	}
	c, err := s.cloudflare(ctx)
	if err != nil || c == nil {
		return d
	}
	x := cfDomainCtx{d: d, c: c}
	ctx, done, err := s.cloudflareTurn(ctx, &x)
	if err != nil {
		return d
	}
	defer done()
	if x.d.Cloudflare == nil || x.d.Cloudflare.ProxyTrial == nil {
		return x.d
	}
	var useless error
	if !works && d.DNS.State == DNSProxied {
		if works, useless = s.lookThrough(ctx, d.Hostname, true); useless == nil && !works && !over {
			return x.d
		}
	}
	if useless == nil {
		err = s.endTrial(ctx, &x)
	} else if ours, e := s.recordsAsMade(ctx, c, *x.d.Cloudflare); e != nil {
		err = e
	} else if !ours {
		err = s.endTrial(ctx, &x)
	} else if err = s.writeDomainProxy(ctx, &x, false); err == nil {
		s.log.Warn("Cloudflare's proxy is off again: nobody was served through it", "domain", d.Hostname, "err", useless)
		st := *x.d.Cloudflare
		st.Proxy, st.ProxyHeld, st.ProxyTrouble = true, true, s.uselessBecause(d.Hostname, useless).Error()
		if err = s.store.SaveDomainCloudflare(ctx, d.ID, &st); err == nil {
			x.d.Cloudflare = &st
		}
	}
	if err != nil {
		s.log.Warn("look after Cloudflare's proxy", "domain", d.Hostname, "err", err)
	}
	return x.d
}

// recordsAsMade says whether the records in Cloudflare are the ones Servera made, whatever their proxy.
func (s *Server) recordsAsMade(ctx context.Context, c *cfClient, st DomainCloudflare) (bool, error) {
	if c == nil {
		return false, errors.New("Cloudflare is not connected any more")
	}
	for _, cr := range st.Created {
		now, err := c.record(ctx, st.ZoneID, cr.ID)
		var e cfAPIError
		if errors.As(err, &e) && e.status == http.StatusNotFound {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if now.Proxied = cr.Proxied; !now.same(cr) {
			return false, nil
		}
	}
	return true, nil
}

// setDomainProxy turns Cloudflare's proxy on or off for the records Servera created.
func (s *Server) setDomainProxy(ctx context.Context, x *cfDomainCtx, on bool) error {
	ctx, done, err := s.cloudflareTurn(ctx, x)
	if err != nil {
		return err
	}
	defer done()
	if x.d.Cloudflare == nil {
		return conflictError{errors.New("the domain was moved back in Cloudflare meanwhile")}
	}
	if !on {
		return s.writeDomainProxy(ctx, x, false)
	}
	wanted := x.d.Cloudflare.Proxy
	err = s.turnProxyOn(ctx, x)
	var useless proxyUseless
	if errors.As(err, &useless) {
		if wanted { // it was behind the proxy before Set Up, and still is not: the domain goes on saying so
			st := *x.d.Cloudflare
			st.Proxy, st.ProxyHeld, st.ProxyTrouble = true, true, useless.Error()
			if err := s.store.SaveDomainCloudflare(ctx, x.d.ID, &st); err != nil {
				return err
			}
			x.d.Cloudflare = &st
		}
		return conflictError{fmt.Errorf("it is off again. %w", err)}
	}
	return err
}

// writeDomainProxy is setDomainProxy in its turn.
func (s *Server) writeDomainProxy(ctx context.Context, x *cfDomainCtx, on bool) error {
	st := *x.d.Cloudflare
	st.Proxy, st.ProxyTrouble, st.ProxyHeld, st.ProxyTrial = false, "", false, nil // it is decided now
	if on {
		now := time.Now().UTC()
		st.ProxyTrial = &now
	}
	st.Created = append([]cfRecord(nil), st.Created...)
	for i, cr := range st.Created {
		now, err := x.c.record(ctx, st.ZoneID, cr.ID)
		if err != nil {
			return err
		}
		now.Proxied = on
		out, err := x.c.update(ctx, st.ZoneID, now)
		if err != nil {
			return err
		}
		st.Created[i] = out
	}
	if err := s.store.SaveDomainCloudflare(ctx, x.d.ID, &st); err != nil {
		return err
	}
	x.d.Cloudflare = &st
	return nil
}
