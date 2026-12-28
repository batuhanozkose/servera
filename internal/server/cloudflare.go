package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// Custom domains set up through Cloudflare's API (ADR 0023): an owner stores a scoped API token;
// for a domain in a zone the token can edit, Servera shows what it would change, applies it once
// confirmed, keeps the records it replaced, and can put them back.

const settingCloudflare = "cloudflare" // sealed cloudflareSettings JSON

type cloudflareSettings struct {
	Token string `json:"token"`
}

// cfRecord is a Cloudflare DNS record (the fields Servera reads and writes).
type cfRecord struct {
	ID      string `json:"id,omitempty"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Proxied bool   `json:"proxied"`
	TTL     int    `json:"ttl"`
	// Comment marks the records a tunnel installation owns (ADR 0086); empty elsewhere.
	Comment string `json:"comment,omitempty"`
}

func (r cfRecord) same(o cfRecord) bool {
	return r.leadsAs(o) && r.Proxied == o.Proxied
}

// leadsAs is same whatever their proxy.
func (r cfRecord) leadsAs(o cfRecord) bool {
	return r.Type == o.Type && strings.EqualFold(r.Name, o.Name) &&
		strings.EqualFold(strings.TrimSuffix(r.Content, "."), strings.TrimSuffix(o.Content, "."))
}

// DomainCloudflare is a domain's Cloudflare setup, stored with the domain.
type DomainCloudflare struct {
	Zone      string     `json:"zone"`
	ZoneID    string     `json:"zoneId"`
	AppliedAt time.Time  `json:"appliedAt"`
	Created   []cfRecord `json:"created"`
	// Previous are the records Servera replaced; Move Back restores them.
	Previous []cfRecord `json:"previous"`
	// Proxy: the records it replaced were behind Cloudflare's proxy, and Servera turns it back on once
	// the domain is live.
	Proxy bool `json:"proxy,omitempty" description:"Cloudflare's proxy was on before, and goes back on by itself once the domain is live."`
	// ProxyTrouble is why it is still off though the domain is live, as a sentence.
	ProxyTrouble string `json:"proxyTrouble,omitempty" description:"Why the proxy is not back on yet although the domain is live. Every check tries again, unless proxyHeld."`
	// ProxyHeld: with it on nobody was served, so it is off again until a person turns it on.
	ProxyHeld bool `json:"proxyHeld,omitempty" description:"With the proxy on, visitors were not served, so it is off again. It does not go back on by itself."`
	// ProxyTrial is when it went on, until it is seen to serve.
	ProxyTrial *time.Time `json:"proxyTrial,omitempty" description:"When the proxy went on, until it is seen to work. It goes off again if it does not."`
}

type cfZone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Status is active once the domain's nameservers are Cloudflare's; nothing answers before.
	Status string `json:"status"`
	// Account holds the zone; a tunnel serves only zones of its own account (ADR 0086).
	Account struct {
		ID string `json:"id"`
	} `json:"account"`
}

// cfClient speaks Cloudflare's v4 API with one token.
type cfClient struct {
	base  string
	token string
	http  *http.Client
}

// cfAPIError is a failure reported by (or on the way to) Cloudflare; the API passes its message on.
type cfAPIError struct {
	msg string
	// status is the answer's; 0 when none came.
	status int
}

func (e cfAPIError) Error() string { return "Cloudflare: " + e.msg }

const badToken = "The token is not accepted any more. Replace it."

// cfTrouble is what stops the saved token, for a place that is already named Cloudflare.
func cfTrouble(err error) string {
	var e cfAPIError
	if !errors.As(err, &e) {
		return err.Error()
	}
	switch e.status {
	case 0:
		return "Servera cannot reach it: " + e.msg
	case http.StatusUnauthorized, http.StatusForbidden:
		return badToken
	case http.StatusBadRequest: // also what it says to a record it does not take
		if strings.Contains(e.msg, "(6003)") || strings.Contains(e.msg, "(6111)") {
			return badToken
		}
	}
	return "It answered: " + e.msg
}

type cfError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (c *cfClient) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(raw)
	}
	return c.send(ctx, method, path, "application/json", rd, out)
}

// send is one call with a body of any kind.
func (c *cfClient) send(ctx context.Context, method, path, kind string, rd io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", kind)
	resp, err := c.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the address asked for says nothing to a person
		}
		return cfAPIError{msg: err.Error()}
	}
	defer resp.Body.Close()
	var env struct {
		Success bool            `json:"success"`
		Errors  []cfError       `json:"errors"`
		Result  json.RawMessage `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&env); err != nil {
		return cfAPIError{resp.Status, resp.StatusCode}
	}
	if !env.Success {
		msgs := make([]string, 0, len(env.Errors))
		for _, e := range env.Errors {
			msgs = append(msgs, fmt.Sprintf("%s (%d)", e.Message, e.Code))
		}
		if len(msgs) == 0 {
			msgs = append(msgs, resp.Status)
		}
		return cfAPIError{strings.Join(msgs, "; "), resp.StatusCode}
	}
	if out != nil && len(env.Result) > 0 {
		return json.Unmarshal(env.Result, out)
	}
	return nil
}

// zones lists the zones the token can see.
func (c *cfClient) zones(ctx context.Context) ([]cfZone, error) {
	var all []cfZone
	for page := 1; page <= 20; page++ {
		var zs []cfZone
		if err := c.do(ctx, http.MethodGet, fmt.Sprintf("/zones?per_page=50&page=%d", page), nil, &zs); err != nil {
			return nil, err
		}
		all = append(all, zs...)
		if len(zs) < 50 {
			break
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Name < all[j].Name })
	return all, nil
}

// addressRecords are the A, AAAA and CNAME records of one name: the ones that decide where it points.
func (c *cfClient) addressRecords(ctx context.Context, zoneID, name string) ([]cfRecord, error) {
	var rs []cfRecord
	if err := c.do(ctx, http.MethodGet, "/zones/"+zoneID+"/dns_records?per_page=100&name="+url.QueryEscape(name), nil, &rs); err != nil {
		return nil, err
	}
	out := rs[:0]
	for _, r := range rs {
		if (r.Type == "A" || r.Type == "AAAA" || r.Type == "CNAME") && strings.EqualFold(r.Name, name) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (c *cfClient) record(ctx context.Context, zoneID, id string) (cfRecord, error) {
	var r cfRecord
	err := c.do(ctx, http.MethodGet, "/zones/"+zoneID+"/dns_records/"+id, nil, &r)
	return r, err
}

func (c *cfClient) create(ctx context.Context, zoneID string, r cfRecord) (cfRecord, error) {
	r.ID = ""
	var out cfRecord
	err := c.do(ctx, http.MethodPost, "/zones/"+zoneID+"/dns_records", r, &out)
	return out, err
}

func (c *cfClient) update(ctx context.Context, zoneID string, r cfRecord) (cfRecord, error) {
	id := r.ID
	r.ID = ""
	var out cfRecord
	err := c.do(ctx, http.MethodPut, "/zones/"+zoneID+"/dns_records/"+id, r, &out)
	return out, err
}

func (c *cfClient) remove(ctx context.Context, zoneID, id string) error {
	return c.do(ctx, http.MethodDelete, "/zones/"+zoneID+"/dns_records/"+id, nil, nil)
}

// zoneFor finds the zone that holds host: the longest zone name host ends with.
func zoneFor(zones []cfZone, host string) (cfZone, bool) {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	var best cfZone
	for _, z := range zones {
		n := strings.ToLower(z.Name)
		if (host == n || strings.HasSuffix(host, "."+n)) && len(n) > len(best.Name) {
			best = z
		}
	}
	return best, best.ID != ""
}

// ---- the installation's client, with its zones cached ----------------------------------------------

type cloudflareCache struct {
	mu      sync.Mutex
	token   string
	zones   []cfZone
	fetched time.Time
}

// cloudflare returns a client for the stored token, or nil when none is configured.
func (s *Server) cloudflare(ctx context.Context) (*cfClient, error) {
	var st cloudflareSettings
	ok, err := s.loadSealed(ctx, settingCloudflare, &st)
	if err != nil || !ok || st.Token == "" {
		return nil, err
	}
	return &cfClient{base: s.cfg.CloudflareAPI, token: st.Token, http: s.outbound}, nil
}

// cloudflareZones lists the token's zones, from a 5-minute cache.
func (s *Server) cloudflareZones(ctx context.Context, c *cfClient) ([]cfZone, error) {
	s.cfCache.mu.Lock()
	defer s.cfCache.mu.Unlock()
	if s.cfCache.token == c.token && time.Since(s.cfCache.fetched) < 5*time.Minute {
		return s.cfCache.zones, nil
	}
	zs, err := c.zones(ctx)
	if err != nil {
		return nil, err
	}
	s.cfCache.token, s.cfCache.zones, s.cfCache.fetched = c.token, zs, time.Now()
	return zs, nil
}

// withCloudflareZones marks the custom domains the configured token can set up.
func (s *Server) withCloudflareZones(ctx context.Context, ds []Domain) {
	if s.tunnelEnabled() || s.private() {
		return // the tunnel keeps every domain's record itself (ADR 0086); a private installation has none
	}
	c, err := s.cloudflare(ctx)
	if err != nil || c == nil {
		return
	}
	zs, err := s.cloudflareZones(ctx, c)
	if err != nil {
		return
	}
	for i := range ds {
		if ds[i].Kind != "custom" {
			continue
		}
		if z, ok := zoneFor(zs, ds[i].Hostname); ok {
			ds[i].CloudflareZone = z.Name
		}
	}
}

// ---- plans ----------------------------------------------------------------------------------------

// cfChange is one line of a plan, as the confirmation shows it.
type cfChange struct {
	Action string    `json:"action" enum:"create,update,delete,keep"`
	Before *cfRecord `json:"before,omitempty"`
	After  *cfRecord `json:"after,omitempty"`
}

// CloudflarePlan is what setting a domain up through Cloudflare would change.
type CloudflarePlan struct {
	Zone    string     `json:"zone"`
	Changes []cfChange `json:"changes" nullable:"false"`
	// Hash identifies the records the plan was made from; applying refuses if they changed since.
	Hash string `json:"hash"`
	// Done is true when the records already point here (nothing to change).
	Done bool `json:"done"`
	// Proxy is true when a record it replaces is behind Cloudflare's proxy: it goes back on once the domain is live.
	Proxy bool `json:"proxy,omitempty" description:"Cloudflare's proxy is on now, and goes back on by itself once the domain is live."`
}

// cfTargets are the records a domain needs in a Cloudflare zone: a CNAME to the service's
// generated domain (Cloudflare flattens it at the zone apex), or A/AAAA to the installation's
// public addresses when the generated domain is not public.
func (s *Server) cfTargets(d Domain, generated string, ours []netip.Addr) ([]cfRecord, error) {
	if generated != "" && s.tlsMode(generated) == "acme" {
		return []cfRecord{{Type: "CNAME", Name: d.Hostname, Content: generated, TTL: 1}}, nil
	}
	var out []cfRecord
	for _, ip := range ours {
		t := "A"
		if ip.Is6() {
			t = "AAAA"
		}
		out = append(out, cfRecord{Type: t, Name: d.Hostname, Content: ip.String(), TTL: 1})
	}
	if len(out) == 0 {
		return nil, errors.New("Servera does not know this server's public address; set SERVERA_PUBLIC_IPS, or give the service a public generated domain")
	}
	return out, nil
}

// planCloudflare compares a name's current address records with the targets. Records that
// already match are kept, one record of the same type is updated in place, the rest are
// replaced (a CNAME cannot live next to A, AAAA or another CNAME).
func planCloudflare(zone string, current, targets []cfRecord) CloudflarePlan {
	p := CloudflarePlan{Zone: zone}
	left := append([]cfRecord(nil), current...)
	var todo []cfRecord
	for _, t := range targets {
		matched := false
		for i, c := range left {
			if c.same(t) {
				c := c
				p.Changes = append(p.Changes, cfChange{Action: "keep", Before: &c})
				left = append(left[:i], left[i+1:]...)
				matched = true
				break
			}
		}
		if !matched {
			todo = append(todo, t)
		}
	}
	for _, t := range todo {
		t := t
		idx := -1
		for i, c := range left {
			if c.Type == t.Type {
				idx = i
				break
			}
		}
		if idx >= 0 {
			c := left[idx]
			after := t
			after.ID = c.ID
			p.Changes = append(p.Changes, cfChange{Action: "update", Before: &c, After: &after})
			left = append(left[:idx], left[idx+1:]...)
		} else {
			p.Changes = append(p.Changes, cfChange{Action: "create", After: &t})
		}
	}
	for _, c := range left {
		c := c
		p.Changes = append(p.Changes, cfChange{Action: "delete", Before: &c})
	}
	// Deletions first: Cloudflare refuses a CNAME next to an existing A record.
	sort.SliceStable(p.Changes, func(i, j int) bool { return order(p.Changes[i].Action) < order(p.Changes[j].Action) })
	p.Done = true
	writes, proxied := false, false
	for _, ch := range p.Changes {
		if ch.Action != "keep" {
			p.Done = false
			writes = writes || ch.After != nil
			proxied = proxied || ch.Before != nil && ch.Before.Proxied
		}
	}
	p.Proxy = writes && proxied // a plan that only removes leaves nothing to put behind it
	h := sha256.New()
	for _, c := range current {
		fmt.Fprintf(h, "%s|%s|%s|%s|%t\n", c.ID, c.Type, c.Name, c.Content, c.Proxied)
	}
	for _, t := range targets {
		fmt.Fprintf(h, ">%s|%s|%s\n", t.Type, t.Name, t.Content)
	}
	p.Hash = hex.EncodeToString(h.Sum(nil))[:16]
	return p
}

func order(action string) int {
	switch action {
	case "delete":
		return 0
	case "update":
		return 1
	case "create":
		return 2
	}
	return 3
}

// applyCloudflare carries out a plan and returns what it created and what it replaced. When a
// step fails it puts back what it already changed, so a failure leaves DNS as it was.
func applyCloudflare(ctx context.Context, c *cfClient, zoneID string, p CloudflarePlan) (created, previous []cfRecord, err error) {
	type undo func(context.Context) error
	var undos []undo
	rollback := func() {
		for i := len(undos) - 1; i >= 0; i-- {
			_ = undos[i](context.WithoutCancel(ctx))
		}
	}
	for _, ch := range p.Changes {
		switch ch.Action {
		case "delete":
			before := *ch.Before
			if err := c.remove(ctx, zoneID, before.ID); err != nil {
				rollback()
				return nil, nil, err
			}
			previous = append(previous, before)
			undos = append(undos, func(ctx context.Context) error { _, err := c.create(ctx, zoneID, before); return err })
		case "update":
			before := *ch.Before
			out, err := c.update(ctx, zoneID, *ch.After)
			if err != nil {
				rollback()
				return nil, nil, err
			}
			previous = append(previous, before)
			created = append(created, out)
			undos = append(undos, func(ctx context.Context) error { _, err := c.update(ctx, zoneID, before); return err })
		case "create":
			out, err := c.create(ctx, zoneID, *ch.After)
			if err != nil {
				rollback()
				return nil, nil, err
			}
			created = append(created, out)
			undos = append(undos, func(ctx context.Context) error { return c.remove(ctx, zoneID, out.ID) })
		}
	}
	return created, previous, nil
}

// revertCloudflare removes what Servera created and restores what it replaced, but only while
// the created records are still as Servera left them; otherwise someone changed them since, and
// it says what differs instead of overwriting their change.
func revertCloudflare(ctx context.Context, c *cfClient, st DomainCloudflare) error {
	var changed []string
	for _, cr := range st.Created {
		now, err := c.record(ctx, st.ZoneID, cr.ID)
		if err != nil {
			changed = append(changed, fmt.Sprintf("%s %s was removed", cr.Type, cr.Name))
			continue
		}
		if now.Type != cr.Type || !strings.EqualFold(strings.TrimSuffix(now.Content, "."), strings.TrimSuffix(cr.Content, ".")) {
			changed = append(changed, fmt.Sprintf("%s %s now points to %s", now.Type, now.Name, now.Content))
		}
	}
	if len(changed) > 0 {
		return fmt.Errorf("the records were changed in Cloudflare since Servera set them up (%s); move back by hand", strings.Join(changed, "; "))
	}
	// Updated in place: the same record ID was both replaced and created.
	updated := map[string]bool{}
	for _, cr := range st.Created {
		for _, pr := range st.Previous {
			if cr.ID == pr.ID {
				updated[cr.ID] = true
			}
		}
	}
	for _, cr := range st.Created {
		if !updated[cr.ID] {
			if err := c.remove(ctx, st.ZoneID, cr.ID); err != nil {
				return err
			}
		}
	}
	for _, pr := range st.Previous {
		var err error
		if updated[pr.ID] {
			_, err = c.update(ctx, st.ZoneID, pr)
		} else {
			_, err = c.create(ctx, st.ZoneID, pr)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
