package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"rsc.io/qr"
)

// Account security (ADR 0034): two-step sign-in with an authenticator app (TOTP), recovery codes,
// password changes and the account's sessions.

const (
	totpStep    = 30 * time.Second
	totpDigits  = 6
	totpSkew    = 1 // steps of clock drift accepted either way
	minPassword = 12
	// recoveryCodeCount codes are shown once when two-step sign-in is turned on.
	recoveryCodeCount = 10
	challengeTTL      = 5 * time.Minute
	challengeAttempts = 5
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// totpAt is the code for a secret at a 30-second step (RFC 6238 with SHA-1, as every app reads).
func totpAt(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac := hmac.New(sha1.New, secret)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, n%1_000_000)
}

// totpMatch finds the step a code belongs to, within the drift allowed and after the last step
// used, so a code works once. It returns 0 when the code does not match.
func totpMatch(secret []byte, code string, now time.Time, lastStep int64) int64 {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != totpDigits {
		return 0
	}
	cur := now.Unix() / int64(totpStep.Seconds())
	for d := int64(-totpSkew); d <= totpSkew; d++ {
		step := cur + d
		if step <= lastStep {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(totpAt(secret, step)), []byte(code)) == 1 {
			return step
		}
	}
	return 0
}

// recoveryAlphabet has no 0/o, 1/l/i: codes are read off paper.
const recoveryAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

func newRecoveryCode() string {
	b := randomBytes(10)
	out := make([]byte, 0, 11)
	for i, c := range b {
		if i == 5 {
			out = append(out, '-')
		}
		out = append(out, recoveryAlphabet[int(c)%len(recoveryAlphabet)])
	}
	return string(out)
}

// normalizeRecoveryCode reads a code as it may be typed: any case, with or without its dash.
func normalizeRecoveryCode(code string) string {
	code = strings.ToLower(code)
	var b strings.Builder
	for _, r := range code {
		if strings.ContainsRune(recoveryAlphabet, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func recoveryHash(code string) []byte {
	h := sha256.Sum256([]byte(normalizeRecoveryCode(code)))
	return h[:]
}

// qrSVG draws text as a QR code, so the secret never leaves the installation for a QR service.
func qrSVG(text string) (string, error) {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", err
	}
	const quiet = 2
	size := c.Size + 2*quiet
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges"><rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, size, size, size, size)
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			if c.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String(), nil
}

// ---- store ---------------------------------------------------------------------------------------------

func totpAAD(uid uuid.UUID) []byte { return append(uid[:], 't') }

// userTOTP is the account's secret (nil when two-step sign-in is off) and the last step used.
func (s *Store) userTOTP(ctx context.Context, uid uuid.UUID, pending bool) ([]byte, int64, error) {
	col := "totp_secret_enc"
	if pending {
		col = "totp_pending_enc"
	}
	var enc []byte
	var last int64
	if err := s.db.QueryRow(ctx, `SELECT `+col+`, totp_last_step FROM users WHERE id=$1`, uid).Scan(&enc, &last); err != nil {
		return nil, 0, mapErr(err)
	}
	if enc == nil {
		return nil, last, nil
	}
	secret, err := s.box.Open(enc, totpAAD(uid))
	return secret, last, err
}

// useStep records a code's step as used; false when another request used it first.
func (s *Store) useStep(ctx context.Context, uid uuid.UUID, step int64) bool {
	tag, err := s.db.Exec(ctx, `UPDATE users SET totp_last_step=$2 WHERE id=$1 AND totp_last_step < $2`, uid, step)
	return err == nil && tag.RowsAffected() == 1
}

// useRecoveryCode spends a recovery code; false when it is not one of the account's unused codes.
func (s *Store) useRecoveryCode(ctx context.Context, uid uuid.UUID, code string) bool {
	tag, err := s.db.Exec(ctx, `UPDATE recovery_codes SET used_at=now() WHERE user_id=$1 AND code_hash=$2 AND used_at IS NULL`, uid, recoveryHash(code))
	return err == nil && tag.RowsAffected() == 1
}

// replaceRecoveryCodes makes new codes, the old ones stop working, and returns them to show once.
func (s *Store) replaceRecoveryCodes(ctx context.Context, tx pgx.Tx, uid uuid.UUID) ([]string, error) {
	if _, err := tx.Exec(ctx, `DELETE FROM recovery_codes WHERE user_id=$1`, uid); err != nil {
		return nil, err
	}
	codes := make([]string, recoveryCodeCount)
	for i := range codes {
		codes[i] = newRecoveryCode()
		if _, err := tx.Exec(ctx, `INSERT INTO recovery_codes (user_id, code_hash) VALUES ($1, $2)`, uid, recoveryHash(codes[i])); err != nil {
			return nil, err
		}
	}
	return codes, nil
}

// deleteOtherSessions signs the account out everywhere but keep (nil: everywhere).
func (s *Store) deleteOtherSessions(ctx context.Context, uid uuid.UUID, keep []byte) error {
	_, err := s.db.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1 AND ($2::bytea IS NULL OR id_hash <> $2)`, uid, keep)
	return err
}

// ---- sign-in challenges --------------------------------------------------------------------------------

// challenges are the second step of sign-ins whose password was right: in memory, five minutes,
// five attempts. A challenge is not a session, so no route can mistake it for one.
type challenges struct {
	mu sync.Mutex
	m  map[string]*challenge
}

type challenge struct {
	user     uuid.UUID
	expires  time.Time
	attempts int
}

func (c *challenges) issue(uid uuid.UUID) string {
	tok := base64.RawURLEncoding.EncodeToString(randomBytes(24))
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]*challenge{}
	}
	now := time.Now()
	for k, v := range c.m {
		if now.After(v.expires) {
			delete(c.m, k)
		}
	}
	c.m[tok] = &challenge{user: uid, expires: now.Add(challengeTTL)}
	return tok
}

// attempt returns the challenge's account and counts the attempt; ok is false when it is unknown,
// expired or out of attempts.
func (c *challenges) attempt(tok string) (uuid.UUID, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch, ok := c.m[tok]
	if !ok || time.Now().After(ch.expires) || ch.attempts >= challengeAttempts {
		delete(c.m, tok)
		return uuid.Nil, false
	}
	ch.attempts++
	return ch.user, true
}

func (c *challenges) done(tok string) {
	c.mu.Lock()
	delete(c.m, tok)
	c.mu.Unlock()
}

// ---- sign-in ---------------------------------------------------------------------------------------------

// loginTwoStep is the second request of a sign-in: the challenge and a code from the app, or a
// recovery code.
func (s *Server) loginTwoStep(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Challenge string `json:"challenge"`
		Code      string `json:"code"`
	}
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	ip := s.clientIP(r)
	if !s.loginLimiter.allow(ip) {
		writeError(w, http.StatusTooManyRequests, "too many attempts, try again in a minute")
		return
	}
	uid, ok := s.challenges.attempt(in.Challenge)
	if !ok {
		writeError(w, http.StatusUnauthorized, "the sign-in expired: enter your password again")
		return
	}
	u, err := s.store.UserByID(r.Context(), uid)
	if err != nil {
		s.fail(w, err)
		return
	}
	account := strings.ToLower(u.Email)
	if s.accountLimiter.full(account) {
		writeError(w, http.StatusTooManyRequests, "too many failed sign-ins for this account; try again in 15 minutes")
		return
	}
	via, ok := s.checkSecondStep(r.Context(), uid, in.Code)
	if !ok {
		s.accountLimiter.allow(account)
		writeError(w, http.StatusUnauthorized, "the code is not right: use the current code from your authenticator app, or a recovery code")
		return
	}
	s.challenges.done(in.Challenge)
	s.store.Audit(r.Context(), nil, &u.ID, "user", "auth.login", "user", &u.ID, map[string]string{"ip": ip, "twoStep": via})
	s.startSession(w, r, u.ID)
	writeJSON(w, http.StatusOK, u)
}

// checkSecondStep accepts a current code from the app, once, or an unused recovery code; via says
// which ("app" or "recovery-code").
func (s *Server) checkSecondStep(ctx context.Context, uid uuid.UUID, code string) (string, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if code == "" {
		return "", false
	}
	// Six digits are the app's code; anything else is read as a recovery code.
	if len(code) != totpDigits || strings.Trim(code, "0123456789") != "" {
		return "recovery-code", s.store.useRecoveryCode(ctx, uid, code)
	}
	secret, last, err := s.store.userTOTP(ctx, uid, false)
	if err != nil || secret == nil {
		return "", false
	}
	step := totpMatch(secret, code, time.Now(), last)
	return "app", step != 0 && s.store.useStep(ctx, uid, step)
}

// ---- the account's security ----------------------------------------------------------------------------

// sessionPrincipal refuses requests made with an API token: a token cannot change how its own
// account signs in.
func (s *Server) sessionPrincipal(w http.ResponseWriter, r *http.Request) (*Principal, bool) {
	p := principal(r.Context())
	if p == nil || p.Kind != "session" {
		writeError(w, http.StatusForbidden, "sign in to the dashboard to change this: API tokens cannot")
		return nil, false
	}
	return p, true
}

func currentSessionHash(r *http.Request) []byte {
	if c, err := r.Cookie(sessionCookieName(r)); err == nil {
		return hashToken(c.Value)
	}
	return nil
}

// AccountSession is one place the account is signed in.
type AccountSession struct {
	ID         string    `json:"id"`
	UserAgent  string    `json:"userAgent"`
	IP         string    `json:"ip"`
	CreatedAt  time.Time `json:"createdAt"`
	LastSeenAt time.Time `json:"lastSeenAt"`
	Current    bool      `json:"current"`
}

// sessionID names a session without revealing its token: the first bytes of its hash.
func sessionID(hash []byte) string { return hex.EncodeToString(hash[:12]) }

func (s *Server) getAccountSecurity(w http.ResponseWriter, r *http.Request) {
	p, ok := s.sessionPrincipal(w, r)
	if !ok {
		return
	}
	out := struct {
		TwoStep       bool             `json:"twoStep"`
		EnabledAt     *time.Time       `json:"enabledAt"`
		RecoveryCodes int              `json:"recoveryCodesLeft"`
		Sessions      []AccountSession `json:"sessions"`
	}{Sessions: []AccountSession{}}
	ctx := r.Context()
	if err := s.store.db.QueryRow(ctx, `SELECT totp_enabled_at, (SELECT count(*) FROM recovery_codes WHERE user_id=$1 AND used_at IS NULL)
		FROM users WHERE id=$1`, p.UserID).Scan(&out.EnabledAt, &out.RecoveryCodes); err != nil {
		s.fail(w, err)
		return
	}
	out.TwoStep = out.EnabledAt != nil
	cur := currentSessionHash(r)
	rows, err := s.store.db.Query(ctx, `SELECT id_hash, user_agent, ip, created_at, last_seen_at FROM sessions
		WHERE user_id=$1 AND expires_at > now() ORDER BY last_seen_at DESC`, p.UserID)
	if err != nil {
		s.fail(w, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var h []byte
		var a AccountSession
		if rows.Scan(&h, &a.UserAgent, &a.IP, &a.CreatedAt, &a.LastSeenAt) == nil {
			a.ID, a.Current = sessionID(h), cur != nil && subtle.ConstantTimeCompare(h, cur) == 1
			out.Sessions = append(out.Sessions, a)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// setupTwoStep makes a new secret, kept pending until a code from the app confirms it.
func (s *Server) setupTwoStep(w http.ResponseWriter, r *http.Request) {
	p, ok := s.sessionPrincipal(w, r)
	if !ok {
		return
	}
	u, err := s.store.UserByID(r.Context(), p.UserID)
	if err != nil {
		s.fail(w, err)
		return
	}
	if u.TwoStep {
		writeError(w, http.StatusConflict, "two-step sign-in is already on")
		return
	}
	secret := randomBytes(20)
	if _, err := s.store.db.Exec(r.Context(), `UPDATE users SET totp_pending_enc=$2, totp_last_step=0 WHERE id=$1`, u.ID, s.store.box.Seal(secret, totpAAD(u.ID))); err != nil {
		s.fail(w, err)
		return
	}
	issuer := "Servera"
	account := u.Email
	if host := s.cfg.PanelDomain; host != "" {
		account = u.Email + " (" + host + ")"
	}
	v := url.Values{"secret": {b32.EncodeToString(secret)}, "issuer": {issuer}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {"30"}}
	uri := "otpauth://totp/" + url.PathEscape(issuer+":"+account) + "?" + v.Encode()
	svg, err := qrSVG(uri)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"secret": b32.EncodeToString(secret), "uri": uri, "qr": svg, "account": account})
}

// enableTwoStep confirms the pending secret with a code, turns two-step sign-in on, returns the
// recovery codes (shown once) and signs out the other sessions.
func (s *Server) enableTwoStep(w http.ResponseWriter, r *http.Request) {
	p, ok := s.sessionPrincipal(w, r)
	if !ok {
		return
	}
	var in struct {
		Code string `json:"code"`
	}
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	ctx := r.Context()
	secret, last, err := s.store.userTOTP(ctx, p.UserID, true)
	if err != nil {
		s.fail(w, err)
		return
	}
	if secret == nil {
		writeError(w, http.StatusConflict, "start the setup first")
		return
	}
	step := totpMatch(secret, in.Code, time.Now(), last)
	if step == 0 {
		writeError(w, http.StatusUnprocessableEntity, "the code is not right: check the app's clock, and enter the code it shows now")
		return
	}
	var codes []string
	err = s.store.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE users SET totp_secret_enc=totp_pending_enc, totp_pending_enc=NULL, totp_last_step=$2,
			totp_enabled_at=now(), updated_at=now() WHERE id=$1`, p.UserID, step); err != nil {
			return err
		}
		var err error
		codes, err = s.store.replaceRecoveryCodes(ctx, tx, p.UserID)
		return err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	_ = s.store.deleteOtherSessions(ctx, p.UserID, currentSessionHash(r))
	s.store.Audit(ctx, nil, &p.UserID, "user", "auth.two_step.enable", "user", &p.UserID, map[string]string{"ip": s.clientIP(r)})
	writeJSON(w, http.StatusOK, map[string][]string{"recoveryCodes": codes})
}

// confirmIdentity checks the password and, when two-step sign-in is on, a current code or a
// recovery code: what turning it off or making new recovery codes needs.
func (s *Server) confirmIdentity(w http.ResponseWriter, r *http.Request, uid uuid.UUID, password, code string) bool {
	u, err := s.store.UserByID(r.Context(), uid)
	if err != nil {
		s.fail(w, err)
		return false
	}
	account := strings.ToLower(u.Email)
	if s.accountLimiter.full(account) {
		writeError(w, http.StatusTooManyRequests, "too many failed attempts for this account; try again in 15 minutes")
		return false
	}
	if !checkPassword(u.hash, password) {
		s.accountLimiter.allow(account)
		writeError(w, http.StatusUnprocessableEntity, "the password is not right")
		return false
	}
	if u.TwoStep {
		if _, ok := s.checkSecondStep(r.Context(), uid, code); !ok {
			s.accountLimiter.allow(account)
			writeError(w, http.StatusUnprocessableEntity, "the code is not right: use the current code from your authenticator app, or a recovery code")
			return false
		}
	}
	return true
}

func (s *Server) disableTwoStep(w http.ResponseWriter, r *http.Request) {
	p, ok := s.sessionPrincipal(w, r)
	if !ok {
		return
	}
	var in struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if !s.confirmIdentity(w, r, p.UserID, in.Password, in.Code) {
		return
	}
	ctx := r.Context()
	if err := disableTwoStepFor(ctx, s.store, p.UserID); err != nil {
		s.fail(w, err)
		return
	}
	_ = s.store.deleteOtherSessions(ctx, p.UserID, currentSessionHash(r))
	s.store.Audit(ctx, nil, &p.UserID, "user", "auth.two_step.disable", "user", &p.UserID, map[string]string{"ip": s.clientIP(r)})
	w.WriteHeader(http.StatusNoContent)
}

func disableTwoStepFor(ctx context.Context, st *Store, uid uuid.UUID) error {
	return st.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE users SET totp_secret_enc=NULL, totp_pending_enc=NULL, totp_enabled_at=NULL, totp_last_step=0, updated_at=now() WHERE id=$1`, uid); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM recovery_codes WHERE user_id=$1`, uid)
		return err
	})
}

func (s *Server) newRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	p, ok := s.sessionPrincipal(w, r)
	if !ok {
		return
	}
	var in struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	u, err := s.store.UserByID(r.Context(), p.UserID)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !u.TwoStep {
		writeError(w, http.StatusConflict, "two-step sign-in is off")
		return
	}
	if !s.confirmIdentity(w, r, p.UserID, in.Password, in.Code) {
		return
	}
	ctx := r.Context()
	var codes []string
	if err := s.store.tx(ctx, func(tx pgx.Tx) error {
		var err error
		codes, err = s.store.replaceRecoveryCodes(ctx, tx, p.UserID)
		return err
	}); err != nil {
		s.fail(w, err)
		return
	}
	s.store.Audit(ctx, nil, &p.UserID, "user", "auth.recovery_codes.renew", "user", &p.UserID, nil)
	writeJSON(w, http.StatusOK, map[string][]string{"recoveryCodes": codes})
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	p, ok := s.sessionPrincipal(w, r)
	if !ok {
		return
	}
	var in struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if len(in.New) < minPassword {
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("the new password needs at least %d characters", minPassword))
		return
	}
	u, err := s.store.UserByID(r.Context(), p.UserID)
	if err != nil {
		s.fail(w, err)
		return
	}
	account := strings.ToLower(u.Email)
	if s.accountLimiter.full(account) {
		writeError(w, http.StatusTooManyRequests, "too many failed attempts for this account; try again in 15 minutes")
		return
	}
	if !checkPassword(u.hash, in.Current) {
		s.accountLimiter.allow(account)
		writeError(w, http.StatusUnprocessableEntity, "the current password is not right")
		return
	}
	if in.New == in.Current {
		writeError(w, http.StatusUnprocessableEntity, "the new password is the same as the current one")
		return
	}
	ctx := r.Context()
	if _, err := s.store.db.Exec(ctx, `UPDATE users SET password_hash=$2, updated_at=now() WHERE id=$1`, u.ID, hashPassword(in.New)); err != nil {
		s.fail(w, err)
		return
	}
	_ = s.store.deleteOtherSessions(ctx, u.ID, currentSessionHash(r))
	s.store.Audit(ctx, nil, &u.ID, "user", "auth.password.change", "user", &u.ID, map[string]string{"ip": s.clientIP(r)})
	w.WriteHeader(http.StatusNoContent)
}

// deleteAccountSession signs out one session of the account, or every other one ("others").
func (s *Server) deleteAccountSession(w http.ResponseWriter, r *http.Request) {
	p, ok := s.sessionPrincipal(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	id := chi.URLParam(r, "sessionID")
	if id == "others" {
		if err := s.store.deleteOtherSessions(ctx, p.UserID, currentSessionHash(r)); err != nil {
			s.fail(w, err)
			return
		}
	} else {
		prefix, err := hex.DecodeString(id)
		if err != nil || len(prefix) != 12 {
			writeError(w, http.StatusNotFound, "no such session")
			return
		}
		tag, err := s.store.db.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1 AND substring(id_hash from 1 for 12)=$2`, p.UserID, prefix)
		if err != nil {
			s.fail(w, err)
			return
		}
		if tag.RowsAffected() == 0 {
			writeError(w, http.StatusNotFound, "no such session")
			return
		}
	}
	s.store.Audit(ctx, nil, &p.UserID, "user", "auth.session.end", "user", &p.UserID, map[string]string{"session": id})
	w.WriteHeader(http.StatusNoContent)
}

// ---- recovery on the server (servera-server account …) ---------------------------------------------------

// ResetPassword gives an account a new random password and signs it out everywhere; for whoever
// runs commands on the control plane's server (ADR 0034).
func ResetPassword(ctx context.Context, st *Store, email string) (string, error) {
	u, err := st.UserByEmail(ctx, email)
	if err != nil {
		return "", fmt.Errorf("no account with the email %s", email)
	}
	pw := base64.RawURLEncoding.EncodeToString(randomBytes(15))
	if _, err := st.db.Exec(ctx, `UPDATE users SET password_hash=$2, updated_at=now() WHERE id=$1`, u.ID, hashPassword(pw)); err != nil {
		return "", err
	}
	if err := st.deleteOtherSessions(ctx, u.ID, nil); err != nil {
		return "", err
	}
	st.Audit(ctx, nil, nil, "system", "auth.password.reset", "user", &u.ID, map[string]string{"via": "server"})
	return pw, nil
}

// ResetTwoStep turns an account's two-step sign-in off and signs it out everywhere.
func ResetTwoStep(ctx context.Context, st *Store, email string) error {
	u, err := st.UserByEmail(ctx, email)
	if err != nil {
		return fmt.Errorf("no account with the email %s", email)
	}
	if !u.TwoStep {
		return errors.New("two-step sign-in is already off for " + email)
	}
	if err := disableTwoStepFor(ctx, st, u.ID); err != nil {
		return err
	}
	if err := st.deleteOtherSessions(ctx, u.ID, nil); err != nil {
		return err
	}
	st.Audit(ctx, nil, nil, "system", "auth.two_step.reset", "user", &u.ID, map[string]string{"via": "server"})
	return nil
}
