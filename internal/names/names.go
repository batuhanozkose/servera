// Package names hands out free names under one domain (servera.run) to installations without a
// domain of their own, and keeps their DNS records (ADR 0094).
//
// A name is five letters and digits; its records, the name and its wildcard, point at the address
// the installation called from, never one it names, so nobody can point a name at a server that is
// not theirs. The installation renews it daily with its key and follows its own address changes; a
// name not renewed for 30 days is released. An installation that is not public yet holds its name
// without records (ADR 0099): nothing leads to it until its owner publishes it, and then the name and
// its wildcard are a CNAME to a Pages project in the owner's Cloudflare account (ADR 0113), never to an
// address. When the home of such an installation moves to a server, the new home has the name pointed at
// itself, and the name keeps the installation's term: a home that says a lower one is refused, so an old
// copy cannot take the name back (ADR 0115). Certificates come through the acme-dns protocol
// (POST /update), which sets the name's _acme-challenge TXT record: one wildcard certificate per
// installation. Names are never handed out twice.
package names

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Limits. A claim is cheap for the caller and costs records in a zone with few of them (ADR 0094).
const (
	ClaimsPerAddressPerDay = 3
	LiveNamesPerAddress    = 5
	UpdatesPerNamePerHour  = 12
	ReleaseAfter           = 30 * 24 * time.Hour
	// A held name has no records, so it costs the zone nothing: homes behind one provider address
	// share these limits, and a computer left off for months keeps its name.
	HoldsPerAddressPerDay = 20
	HeldNamesPerAddress   = 100
	ReleaseHeldAfter      = 365 * 24 * time.Hour
	// A published name has two records again, and so has a held one that was pointed.
	PublishedNamesPerAddress = 20
	// A family (IPv4 or IPv6) not renewed for this long, while the other is, is dropped: the
	// server lost that address.
	FamilyStaleAfter = 3 * 24 * time.Hour
	// Challenge records are left for this long: Let's Encrypt checks them within minutes.
	ChallengeTTL = time.Hour
	// A held name that is about to be pointed may get its certificate for this long.
	PreparedFor = 24 * time.Hour
)

// reserved are labels never handed out.
var reserved = map[string]bool{"names": true, "admin": true, "abuse": true, "proxy": true, "panel": true, "start": true, "setup": true, "login": true, "email": true, "staff": true, "store": true}

var (
	nameRE = regexp.MustCompile(`^[a-z][a-z0-9]{4}$`)
	txtRE  = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	// targetRE is a Cloudflare Pages project's address. It serves only the names its owner added to it,
	// so a name pointed at somebody else's project leads to an error page and nowhere else.
	targetRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.pages\.dev$`)
)

// Service is the names service. Changes are made one at a time, across every process that works on the
// database: see lock.
type Service struct {
	DB   *pgxpool.Pool
	DNS  DNS
	Zone string // servera.run
	// TrustedProxies are the peers whose X-Forwarded-For is believed: the edge in front of the
	// service. Anyone else is taken at their connection's address.
	TrustedProxies []netip.Prefix
	// AllowPrivate lets private addresses claim names (tests and local development only).
	AllowPrivate bool
	Log          *slog.Logger
	Now          func() time.Time

	mu sync.Mutex
}

const schema = `
CREATE TABLE IF NOT EXISTS names (
	name            text PRIMARY KEY,
	key_hash        bytea NOT NULL,
	claimed_from    text NOT NULL,
	claimed_at      timestamptz NOT NULL,
	renewed_at      timestamptz NOT NULL,
	released_at     timestamptz,
	suspended_at    timestamptz,
	suspended_note  text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS names_claimed_from ON names (claimed_from, claimed_at);
ALTER TABLE names ADD COLUMN IF NOT EXISTS held boolean NOT NULL DEFAULT false;
ALTER TABLE names ADD COLUMN IF NOT EXISTS term bigint NOT NULL DEFAULT 0;
ALTER TABLE names ADD COLUMN IF NOT EXISTS challenges_until timestamptz;
CREATE TABLE IF NOT EXISTS name_addresses (
	name      text NOT NULL REFERENCES names ON DELETE CASCADE,
	family    smallint NOT NULL,
	address   text NOT NULL,
	seen_at   timestamptz NOT NULL,
	apex_id   text NOT NULL,
	wild_id   text NOT NULL,
	PRIMARY KEY (name, family)
);
CREATE TABLE IF NOT EXISTS name_targets (
	name      text PRIMARY KEY REFERENCES names ON DELETE CASCADE,
	target    text NOT NULL,
	apex_id   text NOT NULL,
	wild_id   text NOT NULL
);
CREATE TABLE IF NOT EXISTS name_challenges (
	id          bigserial PRIMARY KEY,
	name        text NOT NULL REFERENCES names ON DELETE CASCADE,
	value       text NOT NULL,
	record_id   text,
	created_at  timestamptz NOT NULL
);
-- Until 2026-12-29 a claim over IPv6 was kept with its whole address.
UPDATE names SET claimed_from = network(set_masklen(claimed_from::inet, 64))::text
	WHERE claimed_from LIKE '%:%' AND claimed_from NOT LIKE '%/%' AND claimed_from NOT LIKE '%\%%';
CREATE INDEX IF NOT EXISTS name_challenges_name ON name_challenges (name, created_at);
CREATE TABLE IF NOT EXISTS zone_records (
	name       text PRIMARY KEY,
	record_id  text NOT NULL
);
`

// Migrate creates the tables.
func (s *Service) Migrate(ctx context.Context) error {
	_, err := s.DB.Exec(ctx, schema)
	return err
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Handler serves the API.
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/claim", s.claim)
	mux.HandleFunc("POST /v1/hold", s.hold)
	mux.HandleFunc("POST /v1/renew", s.renew)
	mux.HandleFunc("POST /v1/release", s.release)
	mux.HandleFunc("POST /v1/publish", s.publish)
	mux.HandleFunc("POST /v1/unpublish", s.unpublish)
	mux.HandleFunc("POST /v1/prepare", s.prepare)
	mux.HandleFunc("POST /v1/point", s.pointHere)
	mux.HandleFunc("POST /update", s.update) // acme-dns
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	return http.MaxBytesHandler(mux, 4096)
}

// Claimed is a name handed out, with its key: shown once, kept only as a hash.
type Claimed struct {
	Name    string `json:"name"`
	FQDN    string `json:"fqdn"`
	Key     string `json:"key"`
	Address string `json:"address,omitempty"`
}

// Renewed is a name renewed from an address: the address it points at, none for a held name.
type Renewed struct {
	Name    string `json:"name"`
	FQDN    string `json:"fqdn"`
	Address string `json:"address,omitempty"`
	Held    bool   `json:"held,omitempty"`
}

type apiError struct {
	status int
	msg    string
	code   string // for programs; most errors have none
}

func (e *apiError) Error() string { return e.msg }

func fail(status int, format string, a ...any) error {
	return &apiError{status: status, msg: fmt.Sprintf(format, a...)}
}

func (s *Service) write(w http.ResponseWriter, status int, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		var ae *apiError
		if errors.As(err, &ae) {
			w.WriteHeader(ae.status)
			body := map[string]string{"error": ae.msg}
			if ae.code != "" {
				body["code"] = ae.code
			}
			_ = json.NewEncoder(w).Encode(body)
			return
		}
		s.log().Error("names: request failed", "err", err)
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "something went wrong on our side; try again in a minute"})
		return
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// ClientAddress is who called: the connection's address, or, from a trusted proxy, the last
// address it added to X-Forwarded-For that is not itself a trusted proxy.
func (s *Service) ClientAddress(r *http.Request) (netip.Addr, error) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, fail(http.StatusBadRequest, "cannot tell your address")
	}
	peer = peer.Unmap()
	if !s.trusted(peer) {
		return peer, nil
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			return netip.Addr{}, fail(http.StatusBadRequest, "cannot tell your address")
		}
		a = a.Unmap()
		if !s.trusted(a) {
			return a, nil
		}
	}
	return peer, nil
}

func (s *Service) trusted(a netip.Addr) bool {
	for _, p := range s.TrustedProxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// usable says whether an address may have a name: one the internet can reach.
func (s *Service) usable(a netip.Addr) error {
	if s.AllowPrivate {
		return nil
	}
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return fail(http.StatusUnprocessableEntity, "%s is not a public address: a free name must point at an address the internet can reach", a)
	}
	return nil
}

// claimant is what claims are counted by: an IPv6 address by the /64 around it, the least that anybody
// gets, or one server could claim from as many addresses as it likes.
func claimant(a netip.Addr) string {
	if a.Is4() {
		return a.String()
	}
	network, _ := a.WithZone("").Prefix(64)
	return network.String()
}

func family(a netip.Addr) int {
	if a.Is4() {
		return 4
	}
	return 6
}

func recordType(fam int) string {
	if fam == 4 {
		return "A"
	}
	return "AAAA"
}

func hashKey(key string) []byte {
	h := sha256.Sum256([]byte(key))
	return h[:]
}

func randomString(alphabet string, n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}

func newKey() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Service) fqdn(name string) string { return name + "." + s.Zone }

// gate is the lock in the database that lock takes. Nothing else in this database uses such locks.
const gate = 94

// lock lets one change at a time through, also when "servera-names suspend" or a second instance during a
// deploy works on the same database: a name suspended between the steps of its pointing would lead to the
// abuser all the same, with nothing here that knows of its records. The lock ends with its transaction,
// so a process that dies leaves none behind.
func (s *Service) lock(ctx context.Context) (unlock func(), err error) {
	s.mu.Lock() // those who wait in this process take no connection
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	unlock = func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = tx.Rollback(ctx) // a connection that cannot is closed, which does the same
		s.mu.Unlock()
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, gate); err != nil {
		unlock()
		return nil, err
	}
	return unlock, nil
}

// ---- claim ------------------------------------------------------------------------------------

func (s *Service) claim(w http.ResponseWriter, r *http.Request) {
	out, err := s.Claim(r.Context(), r, false)
	s.write(w, http.StatusCreated, out, err)
}

// hold is a path of its own rather than an option of claim: a service that does not know it says
// so, instead of pointing the name at a home that asked for it not to be.
func (s *Service) hold(w http.ResponseWriter, r *http.Request) {
	out, err := s.Claim(r.Context(), r, true)
	s.write(w, http.StatusCreated, out, err)
}

// Claim hands out a new name pointing at the caller's address, or held: without records.
func (s *Service) Claim(ctx context.Context, r *http.Request, held bool) (Claimed, error) {
	addr, err := s.ClientAddress(r)
	if err != nil {
		return Claimed{}, err
	}
	if err := s.usable(addr); err != nil {
		return Claimed{}, err
	}
	term, err := termOf(r)
	if err != nil {
		return Claimed{}, err
	}
	unlock, err := s.lock(ctx)
	if err != nil {
		return Claimed{}, err
	}
	defer unlock()
	now := s.now()
	from := claimant(addr)
	var recent, live int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE claimed_at > $2), count(*) FILTER (WHERE released_at IS NULL)
		FROM names WHERE claimed_from = $1 AND held = $3`, from, now.Add(-24*time.Hour), held).Scan(&recent, &live); err != nil {
		return Claimed{}, err
	}
	perDay, most := ClaimsPerAddressPerDay, LiveNamesPerAddress
	if held {
		perDay, most = HoldsPerAddressPerDay, HeldNamesPerAddress
	}
	if recent >= perDay {
		return Claimed{}, fail(http.StatusTooManyRequests, "%s claimed %d names today: try again tomorrow, or renew the one you have", from, recent)
	}
	if live >= most {
		return Claimed{}, fail(http.StatusTooManyRequests, "%s holds %d names already: release one first", from, live)
	}
	key := newKey()
	var name string
	for range 20 {
		n := randomString("abcdefghijklmnopqrstuvwxyz", 1) + randomString("abcdefghijklmnopqrstuvwxyz0123456789", 4)
		if reserved[n] {
			continue
		}
		tag, err := s.DB.Exec(ctx, `INSERT INTO names (name, key_hash, claimed_from, claimed_at, renewed_at, held, term) VALUES ($1, $2, $3, $4, $4, $5, $6)
			ON CONFLICT (name) DO NOTHING`, n, hashKey(key), from, now, held, term)
		if err != nil {
			return Claimed{}, err
		}
		if tag.RowsAffected() == 1 {
			name = n
			break
		}
	}
	if name == "" {
		return Claimed{}, errors.New("no free name found")
	}
	if held {
		s.log().Info("names: held", "name", name)
		return Claimed{Name: name, FQDN: s.fqdn(name), Key: key}, nil
	}
	if err := s.point(ctx, name, addr, term); err != nil {
		// Nothing half made: the name is kept (never handed out twice) but released. What cannot be taken
		// away now is left to the sweep.
		ctx, cancel := finish(ctx)
		defer cancel()
		if derr := s.dropRecords(ctx, name); derr != nil {
			s.log().Warn("names: records of a failed claim", "name", name, "err", derr)
		}
		_, _ = s.DB.Exec(ctx, `UPDATE names SET released_at = $2 WHERE name = $1`, name, now)
		return Claimed{}, err
	}
	s.log().Info("names: claimed", "name", name, "address", addr)
	return Claimed{Name: name, FQDN: s.fqdn(name), Key: key, Address: addr.String()}, nil
}

// point makes the name and its wildcard lead to addr, for addr's family: made, changed or kept. A held
// name is held no longer afterwards. The caller holds the lock.
//
// What is wanted is known here before Cloudflare hears of it: an address without the ids of its records
// is one that is not known to be done. Asked again, or by the sweep, it is finished from what is at
// Cloudflare then, whichever step it was cut off at.
func (s *Service) point(ctx context.Context, name string, addr netip.Addr, term int64) error {
	fam, now := family(addr), s.now()
	var held bool
	var cur, id string
	if err := s.DB.QueryRow(ctx, `SELECT n.held, COALESCE(a.address, ''), COALESCE(a.apex_id, '') FROM names n
		LEFT JOIN name_addresses a ON a.name = n.name AND a.family = $2 WHERE n.name = $1`, name, fam).Scan(&held, &cur, &id); err != nil {
		return err
	}
	done := !held && id != "" && cur == addr.String()
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := s.seen(ctx, tx, name, term); err != nil {
			return err
		}
		if done {
			_, err := tx.Exec(ctx, `UPDATE name_addresses SET seen_at = $3 WHERE name = $1 AND family = $2`, name, fam, now)
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO name_addresses (name, family, address, seen_at, apex_id, wild_id) VALUES ($1, $2, $3, $4, '', '')
			ON CONFLICT (name, family) DO UPDATE SET address = $3, seen_at = $4, apex_id = '', wild_id = ''`, name, fam, addr.String(), now)
		return err
	})
	if err != nil || done {
		return err
	}
	if err := s.lead(ctx, name, addr, held); err != nil {
		return err
	}
	switch {
	case held:
		s.log().Info("names: pointed", "name", name, "address", addr)
	case cur != "" && cur != addr.String():
		s.log().Info("names: address changed", "name", name, "from", cur, "to", addr)
	}
	return nil
}

// lead does what point has written down. All records change in one step: a name that lost its CNAMEs
// before it had an address would for that long lead to the computer that asks (EnsureRest), and be
// remembered so.
func (s *Service) lead(ctx context.Context, name string, addr netip.Addr, held bool) error {
	fam := family(addr)
	typ, other := recordType(fam), recordType(10-fam) // 4 and 6
	hosts := [2]string{s.fqdn(name), "*." + s.fqdn(name)}
	var ids [2]string
	var c Change
	for i, host := range hosts {
		if held {
			// Where it was published at, and an address of the other family whose call was cut off: that
			// one's caller got no answer, and asks again.
			for _, t := range []string{"CNAME", other} {
				id, err := s.DNS.Find(ctx, t, host)
				if err != nil {
					return err
				}
				if id != "" {
					c.Delete = append(c.Delete, id)
				}
			}
		}
		rec := Record{Type: typ, Name: host, Content: addr.String()}
		var err error
		if ids[i], err = s.DNS.Find(ctx, typ, host); err != nil {
			return err
		}
		if ids[i] != "" {
			c.Put = append(c.Put, Kept{ID: ids[i], Record: rec})
		} else {
			c.Post = append(c.Post, rec)
		}
	}
	made, err := s.DNS.Batch(ctx, c)
	if err != nil {
		return err
	}
	for i := range ids {
		if ids[i] == "" {
			ids[i], made = made[0], made[1:]
		}
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE name_addresses SET apex_id = $3, wild_id = $4 WHERE name = $1 AND family = $2`, name, fam, ids[0], ids[1]); err != nil {
			return err
		}
		if !held {
			return nil
		}
		if _, err := tx.Exec(ctx, `DELETE FROM name_addresses WHERE name = $1 AND family <> $2`, name, fam); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM name_targets WHERE name = $1`, name); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE names SET held = false, challenges_until = NULL WHERE name = $1`, name)
		return err
	})
}

// finishPointing finishes what a name was asked to lead to and was cut off at, a held one or a new
// address of one that is pointed; false when there is nothing of the kind. The caller holds the lock.
func (s *Service) finishPointing(ctx context.Context, name string) (bool, error) {
	rows, err := s.DB.Query(ctx, `SELECT a.address, n.held FROM name_addresses a JOIN names n ON n.name = a.name
		WHERE a.name = $1 AND a.apex_id = '' AND n.suspended_at IS NULL AND n.released_at IS NULL ORDER BY a.seen_at DESC, a.family`, name)
	if err != nil {
		return false, err
	}
	type half struct {
		Address string
		Held    bool
	}
	halves, err := pgx.CollectRows(rows, pgx.RowToStructByPos[half])
	if err != nil {
		return false, err
	}
	for _, h := range halves {
		a, err := netip.ParseAddr(h.Address)
		if err != nil {
			return false, err
		}
		if err := s.lead(ctx, name, a, h.Held); err != nil {
			return false, err
		}
		s.log().Info("names: pointed, after it was cut off", "name", name, "address", a)
		if h.Held {
			break // the last one asked for; lead has taken the other away
		}
	}
	return len(halves) > 0, nil
}

// ---- the name's key ---------------------------------------------------------------------------

// termHeader carries the installation's term, one higher with each move of its home (ADR 0115). An
// installation that never moved, or is older than moving, sends none, which is 0.
const termHeader = "X-Servera-Term"

func termOf(r *http.Request) (int64, error) {
	v := r.Header.Get(termHeader)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(v, 10, 63)
	if err != nil {
		return 0, fail(http.StatusBadRequest, "%s must be a whole number", termHeader)
	}
	return int64(n), nil
}

// caller is who asks: a name whose key the request carries, and the term it says.
type caller struct {
	name string
	term int64
}

// state is what decides whether a name's caller may ask for anything.
type state struct {
	term                      int64
	held, released, suspended bool
	challengesUntil           *time.Time
}

func (s *Service) state(ctx context.Context, name string) (st state, hash []byte, err error) {
	err = s.DB.QueryRow(ctx, `SELECT key_hash, term, held, released_at IS NOT NULL, suspended_at IS NOT NULL, challenges_until
		FROM names WHERE name = $1`, name).Scan(&hash, &st.term, &st.held, &st.released, &st.suspended, &st.challengesUntil)
	return st, hash, err
}

// holder is the name whose key the request carries (X-Api-User and X-Api-Key, as acme-dns has them).
func (s *Service) holder(ctx context.Context, r *http.Request) (string, state, error) {
	name := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Api-User")))
	key := r.Header.Get("X-Api-Key")
	if !nameRE.MatchString(name) || key == "" {
		return "", state{}, fail(http.StatusUnauthorized, "the name and its key are required (X-Api-User, X-Api-Key)")
	}
	st, hash, err := s.state(ctx, name)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && subtle.ConstantTimeCompare(hash, hashKey(key)) != 1) {
		return "", state{}, fail(http.StatusUnauthorized, "no such name, or not this key")
	}
	return name, st, err
}

// allowed refuses a home that is not the installation's any more before anything else: it is to stop,
// not to ask for a new name because this one was released.
func (s *Service) allowed(c caller, st state, suspendedToo bool) error {
	switch {
	case c.term < st.term:
		return s.moved(c.name)
	case st.released:
		return fail(http.StatusGone, "%s was released: claim a new name", s.fqdn(c.name))
	case st.suspended && !suspendedToo:
		return fail(http.StatusForbidden, "%s is suspended; write to abuse@%s", s.fqdn(c.name), s.Zone)
	}
	return nil
}

func (s *Service) moved(name string) error {
	return &apiError{status: http.StatusConflict, code: "moved",
		msg: fmt.Sprintf("the home of %s has moved: a newer one keeps this name", s.fqdn(name))}
}

// authorize checks the name, its key and the term of a call to /v1.
func (s *Service) authorize(ctx context.Context, r *http.Request, suspendedToo bool) (caller, error) {
	name, st, err := s.holder(ctx, r)
	if err != nil {
		return caller{}, err
	}
	c := caller{name: name}
	if c.term, err = termOf(r); err != nil {
		return caller{}, err
	}
	return c, s.allowed(c, st, suspendedToo)
}

// again is the same check once the caller holds the lock: a call may have waited while the home moved, or
// while the name was suspended or released.
func (s *Service) again(ctx context.Context, c caller, suspendedToo bool) (state, error) {
	st, _, err := s.state(ctx, c.name)
	if err != nil {
		return st, err
	}
	return st, s.allowed(c, st, suspendedToo)
}

// execer is the database, or a transaction in it.
type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// seen keeps the term of a call that is let through, and that its installation is there: the sweep does
// not take it for one long gone. It belongs in the transaction of the first thing the call changes.
func (s *Service) seen(ctx context.Context, db execer, name string, term int64) error {
	tag, err := db.Exec(ctx, `UPDATE names SET term = $2, renewed_at = $3 WHERE name = $1 AND term <= $2`, name, term, s.now())
	if err == nil && tag.RowsAffected() == 0 {
		return s.moved(name)
	}
	return err
}

// ---- renew ------------------------------------------------------------------------------------

func (s *Service) renew(w http.ResponseWriter, r *http.Request) {
	out, err := s.Renew(r.Context(), r)
	s.write(w, http.StatusOK, out, err)
}

// Renew keeps the name, and points it at the caller's address for the caller's family. A held name
// stays held: only its holder's explicit wish gives it records, never a renewal. That wish, cut off half
// way, is finished by one.
func (s *Service) Renew(ctx context.Context, r *http.Request) (Renewed, error) {
	return s.keep(ctx, r, func(ctx context.Context, name string, held bool) (bool, error) {
		if !held {
			return true, nil
		}
		var asked bool
		err := s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM name_addresses WHERE name = $1)`, name).Scan(&asked)
		return asked, err
	})
}

// keep renews the caller's name, and points it at the caller when leads says so.
func (s *Service) keep(ctx context.Context, r *http.Request, leads func(ctx context.Context, name string, held bool) (bool, error)) (Renewed, error) {
	c, err := s.authorize(ctx, r, false)
	if err != nil {
		return Renewed{}, err
	}
	addr, err := s.ClientAddress(r)
	if err != nil {
		return Renewed{}, err
	}
	ctx, cancel := finish(ctx)
	defer cancel()
	unlock, err := s.lock(ctx)
	if err != nil {
		return Renewed{}, err
	}
	defer unlock()
	st, err := s.again(ctx, c, false)
	if err != nil {
		return Renewed{}, err
	}
	to, err := leads(ctx, c.name, st.held)
	if err != nil {
		return Renewed{}, err
	}
	out := Renewed{Name: c.name, FQDN: s.fqdn(c.name), Held: !to}
	if !to {
		return out, s.seen(ctx, s.DB, c.name, c.term)
	}
	if err := s.usable(addr); err != nil {
		return Renewed{}, err
	}
	if err := s.point(ctx, c.name, addr, c.term); err != nil {
		return Renewed{}, err
	}
	out.Address = addr.String()
	return out, nil
}

// ---- moving the home --------------------------------------------------------------------------

// Prepared says until when a held name may get a certificate, and from which address the caller is seen:
// the one the name would be pointed at. It is empty when that is none a name can lead to.
type Prepared struct {
	Until   time.Time `json:"until"`
	Address string    `json:"address,omitempty"`
}

func (s *Service) prepare(w http.ResponseWriter, r *http.Request) {
	out, err := s.Prepare(r.Context(), r)
	s.write(w, http.StatusOK, out, err)
}

// Prepare lets a held name get its certificate before it leads anywhere, so that the server it is about
// to be pointed at answers from the first moment (ADR 0115). A pointed name may always.
func (s *Service) Prepare(ctx context.Context, r *http.Request) (Prepared, error) {
	c, err := s.authorize(ctx, r, false)
	if err != nil {
		return Prepared{}, err
	}
	unlock, err := s.lock(ctx)
	if err != nil {
		return Prepared{}, err
	}
	defer unlock()
	st, err := s.again(ctx, c, false)
	if err != nil {
		return Prepared{}, err
	}
	out := Prepared{Until: s.now().Add(PreparedFor)}
	if addr, err := s.ClientAddress(r); err == nil && s.usable(addr) == nil {
		out.Address = addr.String()
	}
	if st.held {
		// Said now, while nothing has moved yet, rather than when it is to be pointed.
		if err := s.room(ctx, c.name); err != nil {
			return Prepared{}, err
		}
	}
	return out, pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := s.seen(ctx, tx, c.name, c.term); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE names SET challenges_until = $2 WHERE name = $1 AND held`, c.name, out.Until)
		return err
	})
}

func (s *Service) pointHere(w http.ResponseWriter, r *http.Request) {
	out, err := s.Point(r.Context(), r)
	s.write(w, http.StatusOK, out, err)
}

// Point makes the name lead to the caller, also one that is held or published, which is neither from then
// on: it is renewed, and expires, like any name with an address.
func (s *Service) Point(ctx context.Context, r *http.Request) (Renewed, error) {
	return s.keep(ctx, r, func(ctx context.Context, name string, held bool) (bool, error) {
		if held {
			return true, s.room(ctx, name)
		}
		return true, nil
	})
}

// room refuses records to a held name without any, when many names from the same address have theirs. One
// that is prepared has its place already, and takes one from the others: its home may have moved since, and
// has nowhere to go back to.
func (s *Service) room(ctx context.Context, name string) error {
	var has bool
	var others int
	if err := s.DB.QueryRow(ctx, `WITH led AS (SELECT name FROM name_targets UNION SELECT name FROM name_addresses
			UNION SELECT name FROM names WHERE challenges_until > $2)
		SELECT n.name IN (SELECT name FROM led), (SELECT count(*) FROM names o WHERE o.claimed_from = n.claimed_from
			AND o.name <> n.name AND o.released_at IS NULL AND o.name IN (SELECT name FROM led))
		FROM names n WHERE n.name = $1`, name, s.now()).Scan(&has, &others); err != nil {
		return err
	}
	if !has && others >= PublishedNamesPerAddress {
		return fail(http.StatusTooManyRequests, "%d names from the same address lead somewhere already, or are about to", others)
	}
	return nil
}

// ---- publish ----------------------------------------------------------------------------------

type publishRequest struct {
	Target string `json:"target"`
}

func (s *Service) publish(w http.ResponseWriter, r *http.Request) {
	var in publishRequest
	c, err := s.authorize(r.Context(), r, false)
	if err == nil && json.NewDecoder(r.Body).Decode(&in) != nil {
		err = fail(http.StatusBadRequest, "the body is {\"target\": …}")
	}
	if err == nil {
		err = s.Publish(r.Context(), c, in.Target)
	}
	s.write(w, http.StatusOK, map[string]string{"fqdn": s.fqdn(c.name), "target": in.Target}, err)
}

// Publish makes a held name and its wildcard a CNAME to a Pages project. It stays held: its renewals
// never point it at an address.
func (s *Service) Publish(ctx context.Context, c caller, target string) error {
	if !targetRE.MatchString(target) {
		return fail(http.StatusBadRequest, "target must be a Cloudflare Pages project, like my-project.pages.dev")
	}
	ctx, cancel := finish(ctx)
	defer cancel()
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	name := c.name
	st, err := s.again(ctx, c, false)
	if err != nil {
		return err
	}
	// One that was asked to lead to an address does, also while that is not finished.
	var addressed bool
	if err := s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM name_addresses WHERE name = $1)`, name).Scan(&addressed); err != nil {
		return err
	}
	if !st.held || addressed {
		return fail(http.StatusConflict, "%s points at a server's address already", s.fqdn(name))
	}
	if err := s.room(ctx, name); err != nil {
		return err
	}
	var cur, apexID, wildID string
	err = s.DB.QueryRow(ctx, `SELECT target, apex_id, wild_id FROM name_targets WHERE name = $1`, name).Scan(&cur, &apexID, &wildID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if cur == target {
		return s.seen(ctx, s.DB, name, c.term)
	}
	// Known here before it is at Cloudflare, without a target until all of it is: what a call that was cut
	// off leaves is finished by the next one, or taken away by the sweep.
	if err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := s.seen(ctx, tx, name, c.term); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO name_targets (name, target, apex_id, wild_id) VALUES ($1, '', '', '')
			ON CONFLICT (name) DO UPDATE SET target = ''`, name)
		return err
	}); err != nil {
		return err
	}
	if apexID, err = s.put(ctx, apexID, Record{Type: "CNAME", Name: s.fqdn(name), Content: target}); err != nil {
		return err
	}
	if _, err := s.DB.Exec(ctx, `UPDATE name_targets SET apex_id = $2 WHERE name = $1`, name, apexID); err != nil {
		return err
	}
	if wildID, err = s.put(ctx, wildID, Record{Type: "CNAME", Name: "*." + s.fqdn(name), Content: target}); err != nil {
		return err
	}
	if _, err := s.DB.Exec(ctx, `UPDATE name_targets SET wild_id = $2, target = $3 WHERE name = $1`, name, wildID, target); err != nil {
		return err
	}
	s.log().Info("names: published", "name", name, "target", target)
	return nil
}

// put makes a record what it should be: the one known by id, one of ours that a lost answer left
// behind, or a new one.
func (s *Service) put(ctx context.Context, id string, rec Record) (string, error) {
	if id != "" {
		if err := s.DNS.Update(ctx, id, rec); !errors.Is(err, errNotFound) {
			return id, err
		}
	}
	id, err := s.DNS.Find(ctx, rec.Type, rec.Name)
	if err != nil {
		return "", err
	}
	if id != "" {
		return id, s.DNS.Update(ctx, id, rec)
	}
	return s.DNS.Create(ctx, rec)
}

// finish is a context for work at Cloudflare that is not left half done when the caller hangs up.
func finish(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
}

// unpublish is for a suspended name too: it only takes away.
func (s *Service) unpublish(w http.ResponseWriter, r *http.Request) {
	c, err := s.authorize(r.Context(), r, true)
	if err == nil {
		err = s.Unpublish(r.Context(), c)
	}
	s.write(w, http.StatusOK, map[string]string{"fqdn": s.fqdn(c.name)}, err)
}

// Unpublish takes the name's CNAMEs away. One that is being pointed at an address loses them by that: it
// is finished here, so that there is no moment in which it leads nowhere.
func (s *Service) Unpublish(ctx context.Context, c caller) error {
	ctx, cancel := finish(ctx)
	defer cancel()
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	st, err := s.again(ctx, c, true)
	if err != nil {
		return err
	}
	if err := s.leave(ctx, c); err != nil {
		return err
	}
	if st.held {
		if pointed, err := s.finishPointing(ctx, c.name); err != nil || pointed {
			return err
		}
	}
	if err := s.dropTarget(ctx, c.name); err != nil {
		return err
	}
	if st.suspended {
		s.log().Info("names: a suspended name was unpublished by its holder", "name", c.name)
	}
	return nil
}

// leave keeps a call's term with the mark that the name is published no more, before any record goes: an
// old home cannot bring back what a newer one has begun to take away.
func (s *Service) leave(ctx context.Context, c caller) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := s.seen(ctx, tx, c.name, c.term); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE name_targets SET target = '' WHERE name = $1`, c.name)
		return err
	})
}

// dropTarget makes a published name lead nowhere again; one that is not published is no error. The
// caller holds the lock.
func (s *Service) dropTarget(ctx context.Context, name string) error {
	var apexID, wildID string
	err := s.DB.QueryRow(ctx, `SELECT apex_id, wild_id FROM name_targets WHERE name = $1`, name).Scan(&apexID, &wildID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	// Without a target from here on: stopped half way, it is not taken for published.
	if _, err := s.DB.Exec(ctx, `UPDATE name_targets SET target = '' WHERE name = $1`, name); err != nil {
		return err
	}
	for host, id := range map[string]string{s.fqdn(name): apexID, "*." + s.fqdn(name): wildID} {
		if id != "" {
			if err := s.DNS.Delete(ctx, id); err != nil {
				return err
			}
		}
		// The one known may be long gone, and another made without an answer.
		if id, err = s.DNS.Find(ctx, "CNAME", host); err != nil {
			return err
		}
		if id != "" {
			if err := s.DNS.Delete(ctx, id); err != nil {
				return err
			}
		}
	}
	_, err = s.DB.Exec(ctx, `DELETE FROM name_targets WHERE name = $1`, name)
	return err
}

// ---- release ----------------------------------------------------------------------------------

func (s *Service) release(w http.ResponseWriter, r *http.Request) {
	c, err := s.authorize(r.Context(), r, false)
	if err == nil {
		err = s.giveBack(r.Context(), c)
	}
	s.write(w, http.StatusOK, map[string]string{"released": s.fqdn(c.name)}, err)
}

func (s *Service) giveBack(ctx context.Context, c caller) error {
	ctx, cancel := finish(ctx)
	defer cancel()
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	if _, err := s.again(ctx, c, false); err != nil {
		return err
	}
	if err := s.leave(ctx, c); err != nil {
		return err
	}
	return s.Release(ctx, c.name)
}

// Release removes the name's records for good. The caller holds the lock.
func (s *Service) Release(ctx context.Context, name string) error {
	if err := s.dropRecords(ctx, name); err != nil {
		return err
	}
	_, err := s.DB.Exec(ctx, `UPDATE names SET released_at = $2 WHERE name = $1 AND released_at IS NULL`, name, s.now())
	if err == nil {
		s.log().Info("names: released", "name", name)
	}
	return err
}

// dropRecords removes every record of the name: addresses, target and challenges.
func (s *Service) dropRecords(ctx context.Context, name string) error {
	if err := s.dropTarget(ctx, name); err != nil {
		return err
	}
	rows, err := s.DB.Query(ctx, `SELECT family, apex_id, wild_id FROM name_addresses WHERE name = $1`, name)
	if err != nil {
		return err
	}
	type fam struct {
		f          int
		apex, wild string
	}
	var fams []fam
	for rows.Next() {
		var f fam
		if err := rows.Scan(&f.f, &f.apex, &f.wild); err != nil {
			rows.Close()
			return err
		}
		fams = append(fams, f)
	}
	rows.Close()
	for _, f := range fams {
		if err := s.dropFamily(ctx, name, f.f, f.apex, f.wild); err != nil {
			return err
		}
	}
	return s.dropChallenges(ctx, `name = $1`, name)
}

// dropFamily removes the records of one address of the name. Without their ids they may still be there:
// the call that asked for them was cut off.
func (s *Service) dropFamily(ctx context.Context, name string, fam int, apexID, wildID string) error {
	for host, id := range map[string]string{s.fqdn(name): apexID, "*." + s.fqdn(name): wildID} {
		if id == "" {
			var err error
			if id, err = s.DNS.Find(ctx, recordType(fam), host); err != nil {
				return err
			}
		}
		if id != "" {
			if err := s.DNS.Delete(ctx, id); err != nil {
				return err
			}
		}
	}
	_, err := s.DB.Exec(ctx, `DELETE FROM name_addresses WHERE name = $1 AND family = $2`, name, fam)
	return err
}

func (s *Service) dropChallenges(ctx context.Context, where string, args ...any) error {
	rows, err := s.DB.Query(ctx, `SELECT id, record_id FROM name_challenges WHERE record_id IS NOT NULL AND `+where, args...)
	if err != nil {
		return err
	}
	type ch struct {
		id  int64
		rec string
	}
	var chs []ch
	for rows.Next() {
		var c ch
		if err := rows.Scan(&c.id, &c.rec); err != nil {
			rows.Close()
			return err
		}
		chs = append(chs, c)
	}
	rows.Close()
	for _, c := range chs {
		if err := s.DNS.Delete(ctx, c.rec); err != nil {
			return err
		}
		if _, err := s.DB.Exec(ctx, `UPDATE name_challenges SET record_id = NULL WHERE id = $1`, c.id); err != nil {
			return err
		}
	}
	return nil
}

// ---- acme-dns ---------------------------------------------------------------------------------

type updateRequest struct {
	Subdomain string `json:"subdomain"`
	TXT       string `json:"txt"`
}

func (s *Service) update(w http.ResponseWriter, r *http.Request) {
	var in updateRequest
	// The edge asks here, which knows no term.
	name, st, err := s.holder(r.Context(), r)
	if err == nil {
		err = s.allowed(caller{name: name, term: st.term}, st, false)
	}
	if err == nil {
		if derr := json.NewDecoder(r.Body).Decode(&in); derr != nil {
			err = fail(http.StatusBadRequest, "the body is {\"subdomain\": …, \"txt\": …}")
		}
	}
	if err == nil {
		err = s.Challenge(r.Context(), name, in)
	}
	s.write(w, http.StatusOK, map[string]string{"txt": in.TXT}, err)
}

// Challenge sets the name's _acme-challenge TXT record. As acme-dns does, the two newest values are
// kept: a certificate for the name and its wildcard asks for two at once.
func (s *Service) Challenge(ctx context.Context, name string, in updateRequest) error {
	if !strings.EqualFold(in.Subdomain, name) {
		return fail(http.StatusBadRequest, "subdomain must be the name, %s", name)
	}
	if !txtRE.MatchString(in.TXT) {
		return fail(http.StatusBadRequest, "txt must be an ACME challenge digest (43 characters)")
	}
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	now := s.now()
	st, _, err := s.state(ctx, name)
	if err != nil {
		return err
	}
	if st.held && (st.challengesUntil == nil || !now.Before(*st.challengesUntil)) {
		return fail(http.StatusConflict, "%s is held without records: it gets a certificate once it has an address", s.fqdn(name))
	}
	var recent int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM name_challenges WHERE name = $1 AND created_at > $2`, name, now.Add(-time.Hour)).Scan(&recent); err != nil {
		return err
	}
	if recent >= UpdatesPerNamePerHour {
		return fail(http.StatusTooManyRequests, "too many certificate challenges for %s this hour", s.fqdn(name))
	}
	id, err := s.DNS.Create(ctx, Record{Type: "TXT", Name: "_acme-challenge." + s.fqdn(name), Content: in.TXT})
	if err != nil {
		return err
	}
	if _, err := s.DB.Exec(ctx, `INSERT INTO name_challenges (name, value, record_id, created_at) VALUES ($1, $2, $3, $4)`, name, in.TXT, id, now); err != nil {
		_ = s.DNS.Delete(ctx, id)
		return err
	}
	return s.dropChallenges(ctx, `name = $1 AND id NOT IN (SELECT id FROM name_challenges WHERE name = $1 AND record_id IS NOT NULL ORDER BY id DESC LIMIT 2)`, name)
}

// ---- upkeep -----------------------------------------------------------------------------------

// EnsureRest gives every name without records of its own the address of the computer that asks. A name
// that does not exist is remembered as such for half an hour (the zone's SOA), so whoever tried theirs
// before it was published, or claimed, would not reach it for that long afterwards. This answer is
// remembered for a minute, and leads nowhere else.
func (s *Service) EnsureRest(ctx context.Context) error {
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	name := "*." + s.Zone
	var id string
	err = s.DB.QueryRow(ctx, `SELECT record_id FROM zone_records WHERE name = $1`, name).Scan(&id)
	if err == nil || !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if id, err = s.put(ctx, "", Record{Type: "A", Name: name, Content: "127.0.0.1"}); err != nil {
		return err
	}
	_, err = s.DB.Exec(ctx, `INSERT INTO zone_records (name, record_id) VALUES ($1, $2)`, name, id)
	return err
}

// Sweep releases names not renewed for 30 days (held ones for a year; what they are published at is
// dropped after 30 days, and comes back when the installation does), drops an address family the server
// no longer renews while it renews the other, and removes challenge records Let's Encrypt has checked. A
// pointing that was cut off is finished: undone, the name would lead nowhere, or to a server it has left,
// until someone asks again.
func (s *Service) Sweep(ctx context.Context) error {
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	now := s.now()
	var expired []string
	rows, err := s.DB.Query(ctx, `SELECT name FROM names WHERE released_at IS NULL
		AND renewed_at < CASE WHEN held THEN $2::timestamptz ELSE $1::timestamptz END`, now.Add(-ReleaseAfter), now.Add(-ReleaseHeldAfter))
	if err != nil {
		return err
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err == nil {
			expired = append(expired, n)
		}
	}
	rows.Close()
	for _, n := range expired {
		if err := s.Release(ctx, n); err != nil {
			return err
		}
	}
	// Records of a failed claim or of a suspended name that could not be taken away then.
	rows, err = s.DB.Query(ctx, `SELECT DISTINCT a.name FROM name_addresses a JOIN names n ON n.name = a.name
		WHERE n.released_at IS NOT NULL OR n.suspended_at IS NOT NULL`)
	if err != nil {
		return err
	}
	left, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, n := range left {
		if err := s.dropRecords(ctx, n); err != nil {
			return err
		}
	}
	rows, err = s.DB.Query(ctx, `SELECT DISTINCT name FROM name_addresses WHERE apex_id = ''`)
	if err != nil {
		return err
	}
	half, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, n := range half {
		// One that Cloudflare refuses is not in the way of the others.
		if _, err := s.finishPointing(ctx, n); err != nil {
			s.log().Warn("names: finish pointing", "name", n, "err", err)
		}
	}
	rows, err = s.DB.Query(ctx, `SELECT t.name FROM name_targets t JOIN names n ON n.name = t.name WHERE n.renewed_at < $1
		OR (t.target = '' AND NOT EXISTS (SELECT 1 FROM name_addresses a WHERE a.name = t.name))`, now.Add(-ReleaseAfter))
	if err != nil {
		return err
	}
	idle, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, n := range idle {
		if err := s.dropTarget(ctx, n); err != nil {
			return err
		}
	}
	// A family stale while the other is fresh, and has its records: one that Cloudflare still refuses would
	// leave the name with none.
	rows, err = s.DB.Query(ctx, `SELECT a.name, a.family, a.apex_id, a.wild_id FROM name_addresses a
		WHERE a.seen_at < $1 AND EXISTS (SELECT 1 FROM name_addresses b WHERE b.name = a.name AND b.family <> a.family AND b.seen_at >= $1 AND b.apex_id <> '')`,
		now.Add(-FamilyStaleAfter))
	if err != nil {
		return err
	}
	type stale struct {
		name       string
		fam        int
		apex, wild string
	}
	var st []stale
	for rows.Next() {
		var x stale
		if err := rows.Scan(&x.name, &x.fam, &x.apex, &x.wild); err == nil {
			st = append(st, x)
		}
	}
	rows.Close()
	for _, x := range st {
		if err := s.dropFamily(ctx, x.name, x.fam, x.apex, x.wild); err != nil {
			return err
		}
		s.log().Info("names: dropped an address family no longer renewed", "name", x.name, "family", x.fam)
	}
	return s.dropChallenges(ctx, `created_at < $1`, now.Add(-ChallengeTTL))
}

// ---- the project's own hand -------------------------------------------------------------------

// Suspend takes a name's records away and refuses its renewals, after an abuse report.
func (s *Service) Suspend(ctx context.Context, name, note string) error {
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	tag, err := s.DB.Exec(ctx, `UPDATE names SET suspended_at = $2, suspended_note = $3 WHERE name = $1`, name, s.now(), note)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("no name %s", name)
	}
	return s.dropRecords(ctx, name)
}

// Unsuspend lets the name renew again; its records come back with its next renewal.
func (s *Service) Unsuspend(ctx context.Context, name string) error {
	tag, err := s.DB.Exec(ctx, `UPDATE names SET suspended_at = NULL, suspended_note = '' WHERE name = $1`, name)
	if err == nil && tag.RowsAffected() == 0 {
		err = fmt.Errorf("no name %s", name)
	}
	return err
}

// Entry is a name as the project sees it.
type Entry struct {
	Name, ClaimedFrom, Addresses, Note string
	ClaimedAt, RenewedAt               time.Time
	Released, Suspended, Held          bool
}

// List is every name, newest first.
func (s *Service) List(ctx context.Context) ([]Entry, error) {
	rows, err := s.DB.Query(ctx, `SELECT n.name, n.claimed_from, n.claimed_at, n.renewed_at, n.released_at IS NOT NULL, n.suspended_at IS NOT NULL,
		n.held, n.suspended_note, COALESCE((SELECT target FROM name_targets t WHERE t.name = n.name AND t.target <> ''),
			(SELECT string_agg(address, ' ' ORDER BY family) FROM name_addresses a WHERE a.name = n.name), '')
		FROM names n ORDER BY n.claimed_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.Name, &e.ClaimedFrom, &e.ClaimedAt, &e.RenewedAt, &e.Released, &e.Suspended, &e.Held, &e.Note, &e.Addresses); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
