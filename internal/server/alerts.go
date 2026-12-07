package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/tayfunerbilen/servera/internal/ids"
	"github.com/tayfunerbilen/servera/internal/netguard"
	"github.com/tayfunerbilen/servera/internal/protocol"
)

// ---- events ---------------------------------------------------------------------------------
//
// Servera notifies the outside world through per-project webhooks. Events are emitted where
// state changes (deployer, crash detection, backups, monitors) and delivered asynchronously
// with retries; a slow or broken receiver never blocks a deployment.

const (
	EventDeploymentSucceeded = "deployment.succeeded"
	EventDeploymentFailed    = "deployment.failed"
	EventDeploymentCrashed   = "deployment.crashed"
	EventDeploymentRecovered = "deployment.recovered"
	EventBackupFailed        = "backup.failed"
	EventDrillFailed         = "backup.drill_failed"
	EventMonitorTriggered    = "monitor.triggered"
	EventMonitorResolved     = "monitor.resolved"
	EventTest                = "test"
)

var allEvents = []string{EventDeploymentSucceeded, EventDeploymentFailed, EventDeploymentCrashed, EventDeploymentRecovered,
	EventBackupFailed, EventDrillFailed, EventMonitorTriggered, EventMonitorResolved}

// Event is the JSON body of a webhook delivery.
type Event struct {
	ID          uuid.UUID      `json:"id"`
	Type        string         `json:"type"`
	Timestamp   time.Time      `json:"timestamp"`
	Message     string         `json:"message"` // one human-readable line
	URL         string         `json:"url,omitempty"`
	Project     *eventRef      `json:"project,omitempty"`
	Environment *eventRef      `json:"environment,omitempty"`
	Service     *eventRef      `json:"service,omitempty"`
	Deployment  map[string]any `json:"deployment,omitempty"`
	Backup      map[string]any `json:"backup,omitempty"`
	Monitor     map[string]any `json:"monitor,omitempty"`
	Node        map[string]any `json:"node,omitempty"`

	projectID uuid.UUID
}

type eventRef struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// newServiceEvent fills project, environment and service references.
func (s *Server) newServiceEvent(ctx context.Context, typ string, serviceID, envID uuid.UUID) (*Event, error) {
	sv, err := s.store.GetService(ctx, serviceID)
	if err != nil {
		return nil, err
	}
	p, err := s.store.GetProject(ctx, sv.ProjectID)
	if err != nil {
		return nil, err
	}
	env, err := s.store.GetEnvironment(ctx, envID)
	if err != nil {
		return nil, err
	}
	return &Event{ID: ids.New(), Type: typ, Timestamp: time.Now().UTC(), projectID: p.ID,
		URL:     fmt.Sprintf("%s/projects/%s?env=%s&service=%s", s.publicURL(), p.ID, env.ID, sv.ID),
		Project: &eventRef{p.ID, p.Name}, Environment: &eventRef{env.ID, env.Name}, Service: &eventRef{sv.ID, sv.Name}}, nil
}

// emitDeployment reports a deployment outcome.
func (s *Server) emitDeployment(dep Deployment, typ, detail string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		ev, err := s.newServiceEvent(ctx, typ, dep.ServiceID, dep.EnvironmentID)
		if err != nil {
			return
		}
		ev.Deployment = map[string]any{"id": dep.ID, "detail": detail, "commit": dep.Source.Commit, "trigger": dep.Trigger}
		verb := map[string]string{EventDeploymentSucceeded: "deployed", EventDeploymentFailed: "failed to deploy",
			EventDeploymentCrashed: "crashed", EventDeploymentRecovered: "recovered"}[typ]
		ev.Message = fmt.Sprintf("%s (%s/%s) %s", ev.Service.Name, ev.Project.Name, ev.Environment.Name, verb)
		if detail != "" && typ != EventDeploymentSucceeded {
			ev.Message += ": " + truncate(detail, 200)
		}
		s.dispatch(ctx, ev)
	}()
}

func (s *Server) emitBackupFailed(b Backup, detail string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		ev, err := s.newServiceEvent(ctx, EventBackupFailed, b.ServiceID, b.EnvironmentID)
		if err != nil {
			return
		}
		ev.Backup = map[string]any{"id": b.ID, "kind": b.Kind, "trigger": b.Trigger, "detail": detail}
		ev.Message = fmt.Sprintf("Backup of %s (%s/%s) failed: %s", ev.Service.Name, ev.Project.Name, ev.Environment.Name, truncate(detail, 200))
		s.dispatch(ctx, ev)
	}()
}

// ---- webhooks: store ----------------------------------------------------------------------

type Webhook struct {
	ID             uuid.UUID  `json:"id"`
	ProjectID      uuid.UUID  `json:"projectId"`
	URLHint        string     `json:"url"`
	Events         []string   `json:"events"`
	Enabled        bool       `json:"enabled"`
	LastStatus     string     `json:"lastStatus"`
	LastError      string     `json:"lastError"`
	LastDeliveryAt *time.Time `json:"lastDeliveryAt"`
	CreatedAt      time.Time  `json:"createdAt"`
	Format         string     `json:"format"` // servera | slack | discord

	url, secret string
}

const webhookCols = `id,project_id,url_enc,url_hint,secret_enc,events,enabled,last_status,last_error,last_delivery_at,created_at`

func (s *Store) scanWebhook(r pgx.Row) (Webhook, error) {
	var w Webhook
	var urlEnc, secEnc []byte
	if err := r.Scan(&w.ID, &w.ProjectID, &urlEnc, &w.URLHint, &secEnc, &w.Events, &w.Enabled, &w.LastStatus, &w.LastError, &w.LastDeliveryAt, &w.CreatedAt); err != nil {
		return w, mapErr(err)
	}
	u, err := s.box.Open(urlEnc, w.ID[:])
	if err != nil {
		return w, err
	}
	sec, err := s.box.Open(secEnc, append(w.ID[:], 's'))
	if err != nil {
		return w, err
	}
	w.url, w.secret, w.Format = string(u), string(sec), webhookFormat(string(u))
	return w, nil
}

func (s *Store) ListWebhooks(ctx context.Context, projectID uuid.UUID) ([]Webhook, error) {
	rows, err := s.db.Query(ctx, `SELECT `+webhookCols+` FROM webhooks WHERE project_id=$1 ORDER BY created_at`, projectID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Webhook, error) { return s.scanWebhook(r) })
}

func (s *Store) GetWebhook(ctx context.Context, id uuid.UUID) (Webhook, error) {
	return s.scanWebhook(s.db.QueryRow(ctx, `SELECT `+webhookCols+` FROM webhooks WHERE id=$1`, id))
}

func (s *Store) CreateWebhook(ctx context.Context, projectID uuid.UUID, rawURL, secret string, events []string) (Webhook, error) {
	id := ids.New()
	return s.scanWebhook(s.db.QueryRow(ctx, `INSERT INTO webhooks (id,project_id,url_enc,url_hint,secret_enc,events) VALUES ($1,$2,$3,$4,$5,$6) RETURNING `+webhookCols,
		id, projectID, s.box.Seal([]byte(rawURL), id[:]), urlHint(rawURL), s.box.Seal([]byte(secret), append(id[:], 's')), events))
}

func (s *Store) UpdateWebhook(ctx context.Context, w Webhook, rawURL string) error {
	if rawURL != "" {
		_, err := s.db.Exec(ctx, `UPDATE webhooks SET url_enc=$2, url_hint=$3, updated_at=now() WHERE id=$1`, w.ID, s.box.Seal([]byte(rawURL), w.ID[:]), urlHint(rawURL))
		if err != nil {
			return err
		}
	}
	_, err := s.db.Exec(ctx, `UPDATE webhooks SET events=$2, enabled=$3, updated_at=now() WHERE id=$1`, w.ID, w.Events, w.Enabled)
	return err
}

func (s *Store) DeleteWebhook(ctx context.Context, id uuid.UUID) error {
	_, err := s.db.Exec(ctx, `DELETE FROM webhooks WHERE id=$1`, id)
	return err
}

type WebhookDelivery struct {
	ID         uuid.UUID `json:"id"`
	Event      string    `json:"event"`
	StatusCode int       `json:"statusCode"`
	Error      string    `json:"error"`
	Attempts   int       `json:"attempts"`
	DurationMS int       `json:"durationMs"`
	CreatedAt  time.Time `json:"createdAt"`
}

func (s *Store) RecordDelivery(ctx context.Context, webhookID uuid.UUID, d WebhookDelivery) {
	status := "ok"
	if d.Error != "" {
		status = "failed"
	}
	_, _ = s.db.Exec(ctx, `INSERT INTO webhook_deliveries (id,webhook_id,event,status_code,error,attempts,duration_ms) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		ids.New(), webhookID, d.Event, d.StatusCode, d.Error, d.Attempts, d.DurationMS)
	_, _ = s.db.Exec(ctx, `UPDATE webhooks SET last_status=$2, last_error=$3, last_delivery_at=now() WHERE id=$1`, webhookID, status, d.Error)
	// Keep the last 100 deliveries per webhook.
	_, _ = s.db.Exec(ctx, `DELETE FROM webhook_deliveries WHERE webhook_id=$1 AND id NOT IN
		(SELECT id FROM webhook_deliveries WHERE webhook_id=$1 ORDER BY created_at DESC LIMIT 100)`, webhookID)
}

func (s *Store) ListDeliveries(ctx context.Context, webhookID uuid.UUID) ([]WebhookDelivery, error) {
	rows, err := s.db.Query(ctx, `SELECT id,event,status_code,error,attempts,duration_ms,created_at FROM webhook_deliveries WHERE webhook_id=$1 ORDER BY created_at DESC LIMIT 100`, webhookID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (WebhookDelivery, error) {
		var d WebhookDelivery
		return d, r.Scan(&d.ID, &d.Event, &d.StatusCode, &d.Error, &d.Attempts, &d.DurationMS, &d.CreatedAt)
	})
}

// urlHint shows where a webhook goes without its secret path or query.
func urlHint(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	hint := u.Scheme + "://" + u.Host
	if u.Path != "" && u.Path != "/" {
		hint += "/…"
	}
	return hint
}

func webhookFormat(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "servera"
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case host == "hooks.slack.com":
		return "slack"
	case (host == "discord.com" || host == "discordapp.com" || strings.HasSuffix(host, ".discord.com")) && strings.HasPrefix(u.Path, "/api/webhooks/"):
		return "discord"
	}
	return "servera"
}

func validateWebhookURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return errors.New("url must be an http(s) URL")
	}
	if u.User != nil {
		return errors.New("put credentials in the path or a header-free URL, not user:password@")
	}
	return nil
}

// checkOutboundURL validates a webhook or channel URL when it is saved: the format, and that it
// does not point at a private or local address (unless the installation allows that).
func (s *Server) checkOutboundURL(ctx context.Context, raw string) error {
	if err := validateWebhookURL(raw); err != nil {
		return err
	}
	if err := netguard.CheckURL(ctx, raw, s.cfg.AllowPrivateDestinations); err != nil {
		return fmt.Errorf("url %w; set SERVERA_ALLOW_PRIVATE_DESTINATIONS=true to allow receivers on your network", err)
	}
	return nil
}

func randomSecret() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return "whsec_" + hex.EncodeToString(b)
}

// ---- webhooks: delivery -------------------------------------------------------------------

// webhookRetryDelays are the waits before the 2nd and 3rd attempt.
var webhookRetryDelays = []time.Duration{10 * time.Second, time.Minute}

// dispatch delivers ev to every enabled webhook of its project that subscribed to it.
func (s *Server) dispatch(ctx context.Context, ev *Event) {
	s.dispatchChannels(ctx, ev)
	hooks, err := s.store.ListWebhooks(ctx, ev.projectID)
	if err != nil {
		s.log.Error("list webhooks", "err", err)
		return
	}
	for _, w := range hooks {
		if !w.Enabled || (ev.Type != EventTest && !slices.Contains(w.Events, ev.Type)) {
			continue
		}
		go s.deliver(w, ev)
	}
}

// webhookBody renders the event for the receiver: Slack and Discord get their own formats,
// everything else Servera's JSON.
func webhookBody(format string, ev *Event) []byte {
	var v any = ev
	text := ev.Message
	if ev.URL != "" {
		text += "\n" + ev.URL
	}
	switch format {
	case "slack":
		v = map[string]any{"text": text}
	case "discord":
		v = map[string]any{"content": truncate(text, 2000)}
	}
	raw, _ := json.Marshal(v)
	return raw
}

func signPayload(secret string, ts int64, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(m, "%d.", ts)
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

func (s *Server) deliver(w Webhook, ev *Event) WebhookDelivery {
	body := webhookBody(w.Format, ev)
	d := WebhookDelivery{Event: ev.Type}
	start := time.Now()
	for attempt := 1; ; attempt++ {
		d.Attempts = attempt
		d.StatusCode, d.Error = s.postWebhook(w, ev, body)
		if d.Error == "" || attempt > len(webhookRetryDelays) || ev.Type == EventTest {
			break
		}
		time.Sleep(webhookRetryDelays[attempt-1])
	}
	d.DurationMS = int(time.Since(start).Milliseconds())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s.store.RecordDelivery(ctx, w.ID, d)
	return d
}

func (s *Server) postWebhook(w Webhook, ev *Event, body []byte) (int, string) {
	req, err := http.NewRequest(http.MethodPost, w.url, bytes.NewReader(body))
	if err != nil {
		return 0, err.Error()
	}
	ts := time.Now().Unix()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Servera-Webhooks/1")
	req.Header.Set("X-Servera-Event", ev.Type)
	req.Header.Set("X-Servera-Delivery", ev.ID.String())
	req.Header.Set("X-Servera-Timestamp", fmt.Sprint(ts))
	req.Header.Set("X-Servera-Signature", signPayload(w.secret, ts, body))
	resp, err := s.outbound.Do(req)
	if err != nil {
		return 0, netguard.Redact(err)
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Sprintf("%s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	return resp.StatusCode, ""
}

// ---- webhooks: API --------------------------------------------------------------------------

type webhookInput struct {
	URL     string   `json:"url"`
	Events  []string `json:"events"`
	Enabled *bool    `json:"enabled"`
}

func normalizeEvents(in []string) ([]string, error) {
	if len(in) == 0 {
		return append([]string(nil), allEvents...), nil
	}
	out := []string{}
	for _, e := range in {
		if e == "*" {
			return append([]string(nil), allEvents...), nil
		}
		if !slices.Contains(allEvents, e) {
			return nil, fmt.Errorf("unknown event %q (one of %s)", e, strings.Join(allEvents, ", "))
		}
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (s *Server) listWebhooks(w http.ResponseWriter, r *http.Request) {
	p, err := s.projectFromURL(r, "viewer")
	if err != nil {
		s.fail(w, err)
		return
	}
	hooks, err := s.store.ListWebhooks(r.Context(), p.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"webhooks": hooks, "events": allEvents})
}

func (s *Server) createWebhook(w http.ResponseWriter, r *http.Request) {
	p, err := s.projectFromURL(r, "admin")
	if err != nil {
		s.fail(w, err)
		return
	}
	var in webhookInput
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if err := s.checkOutboundURL(r.Context(), in.URL); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	events, err := normalizeEvents(in.Events)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	secret := randomSecret()
	hook, err := s.store.CreateWebhook(r.Context(), p.ID, in.URL, secret, events)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, &p.ID, "webhook.create", "webhook", &hook.ID, map[string]any{"url": hook.URLHint, "events": events})
	// The signing secret is shown once, like an API token.
	writeJSON(w, http.StatusCreated, map[string]any{"webhook": hook, "secret": secret})
}

func (s *Server) webhookFromURL(r *http.Request, min string) (Webhook, error) {
	id, err := uuidParam(r, "webhookID")
	if err != nil {
		return Webhook{}, err
	}
	hook, err := s.store.GetWebhook(r.Context(), id)
	if err != nil {
		return hook, err
	}
	return hook, s.authorizeProject(r, hook.ProjectID, min)
}

func (s *Server) updateWebhook(w http.ResponseWriter, r *http.Request) {
	hook, err := s.webhookFromURL(r, "admin")
	if err != nil {
		s.fail(w, err)
		return
	}
	var in webhookInput
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if in.URL != "" {
		if err := s.checkOutboundURL(r.Context(), in.URL); err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
	}
	if in.Events != nil {
		if hook.Events, err = normalizeEvents(in.Events); err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
	}
	if in.Enabled != nil {
		hook.Enabled = *in.Enabled
	}
	if err := s.store.UpdateWebhook(r.Context(), hook, in.URL); err != nil {
		s.fail(w, err)
		return
	}
	hook, _ = s.store.GetWebhook(r.Context(), hook.ID)
	s.audit(r, &hook.ProjectID, "webhook.update", "webhook", &hook.ID, map[string]any{"events": hook.Events, "enabled": hook.Enabled})
	writeJSON(w, http.StatusOK, hook)
}

func (s *Server) deleteWebhook(w http.ResponseWriter, r *http.Request) {
	hook, err := s.webhookFromURL(r, "admin")
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := s.store.DeleteWebhook(r.Context(), hook.ID); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, &hook.ProjectID, "webhook.delete", "webhook", &hook.ID, nil)
	w.WriteHeader(http.StatusNoContent)
}

// testWebhook delivers a test event synchronously and returns the outcome.
func (s *Server) testWebhook(w http.ResponseWriter, r *http.Request) {
	hook, err := s.webhookFromURL(r, "member")
	if err != nil {
		s.fail(w, err)
		return
	}
	p, _ := s.store.GetProject(r.Context(), hook.ProjectID)
	ev := &Event{ID: ids.New(), Type: EventTest, Timestamp: time.Now().UTC(), projectID: p.ID, Project: &eventRef{p.ID, p.Name},
		Message: fmt.Sprintf("Test notification from Servera for project %s", p.Name), URL: fmt.Sprintf("%s/projects/%s", s.publicURL(), p.ID)}
	writeJSON(w, http.StatusOK, s.deliver(hook, ev))
}

func (s *Server) listWebhookDeliveries(w http.ResponseWriter, r *http.Request) {
	hook, err := s.webhookFromURL(r, "viewer")
	if err != nil {
		s.fail(w, err)
		return
	}
	ds, err := s.store.ListDeliveries(r.Context(), hook.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ds)
}

// ---- monitors -------------------------------------------------------------------------------

type Monitor struct {
	ID              uuid.UUID  `json:"id"`
	ProjectID       uuid.UUID  `json:"projectId"`
	ServiceID       uuid.UUID  `json:"serviceId"`
	EnvironmentID   uuid.UUID  `json:"environmentId"`
	Name            string     `json:"name"`
	Metric          string     `json:"metric"`
	Comparison      string     `json:"comparison"`
	Threshold       float64    `json:"threshold"`
	DurationMinutes int        `json:"durationMinutes"`
	Enabled         bool       `json:"enabled"`
	State           string     `json:"state"`
	LastValue       *float64   `json:"lastValue"`
	LastCheckedAt   *time.Time `json:"lastCheckedAt"`
	StateChangedAt  *time.Time `json:"stateChangedAt"`
	CreatedAt       time.Time  `json:"createdAt"`
}

var monitorMetrics = map[string]string{
	"cpu_percent":     "CPU usage in % of one core, summed over replicas",
	"memory_mb":       "memory usage in MB, summed over replicas",
	"memory_percent":  "memory usage in % of the memory limit (or of the node's memory without a limit)",
	"restarts":        "container restarts within the window",
	"http_error_rate": "share of 5xx responses in % within the window",
	"http_p95_ms":     "95th percentile response time in ms within the window",
	"http_requests":   "requests per minute, averaged over the window",
}

const monitorCols = `id,project_id,service_id,environment_id,name,metric,comparison,threshold,duration_minutes,enabled,state,last_value,last_checked_at,state_changed_at,created_at`

func scanMonitor(r pgx.Row) (Monitor, error) {
	var m Monitor
	err := r.Scan(&m.ID, &m.ProjectID, &m.ServiceID, &m.EnvironmentID, &m.Name, &m.Metric, &m.Comparison, &m.Threshold, &m.DurationMinutes,
		&m.Enabled, &m.State, &m.LastValue, &m.LastCheckedAt, &m.StateChangedAt, &m.CreatedAt)
	return m, mapErr(err)
}

func (s *Store) ListMonitors(ctx context.Context, serviceID, envID *uuid.UUID) ([]Monitor, error) {
	q, args := `SELECT `+monitorCols+` FROM monitors`, []any{}
	if serviceID != nil {
		q += ` WHERE service_id=$1 AND environment_id=$2`
		args = append(args, *serviceID, *envID)
	}
	rows, err := s.db.Query(ctx, q+` ORDER BY created_at`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Monitor, error) { return scanMonitor(r) })
}

func (s *Store) GetMonitor(ctx context.Context, id uuid.UUID) (Monitor, error) {
	return scanMonitor(s.db.QueryRow(ctx, `SELECT `+monitorCols+` FROM monitors WHERE id=$1`, id))
}

func (s *Store) SaveMonitor(ctx context.Context, m Monitor) (Monitor, error) {
	if m.ID == uuid.Nil {
		m.ID = ids.New()
	}
	return scanMonitor(s.db.QueryRow(ctx, `INSERT INTO monitors (id,project_id,service_id,environment_id,name,metric,comparison,threshold,duration_minutes,enabled)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (id) DO UPDATE SET name=$5, metric=$6, comparison=$7, threshold=$8, duration_minutes=$9, enabled=$10, updated_at=now()
		RETURNING `+monitorCols, m.ID, m.ProjectID, m.ServiceID, m.EnvironmentID, m.Name, m.Metric, m.Comparison, m.Threshold, m.DurationMinutes, m.Enabled))
}

func (s *Store) DeleteMonitor(ctx context.Context, id uuid.UUID) error {
	_, err := s.db.Exec(ctx, `DELETE FROM monitors WHERE id=$1`, id)
	return err
}

func (s *Store) SetMonitorState(ctx context.Context, id uuid.UUID, value *float64, state string, changed bool) error {
	_, err := s.db.Exec(ctx, `UPDATE monitors SET last_value=$2, last_checked_at=now(), state=$3,
		state_changed_at=CASE WHEN $4 THEN now() ELSE state_changed_at END WHERE id=$1`, id, value, state, changed)
	return err
}

type monitorInput struct {
	Name            string   `json:"name"`
	Metric          string   `json:"metric"`
	Comparison      string   `json:"comparison"`
	Threshold       *float64 `json:"threshold"`
	DurationMinutes int      `json:"durationMinutes"`
	Enabled         *bool    `json:"enabled"`
}

func (in monitorInput) apply(m *Monitor) error {
	if in.Metric != "" {
		if _, ok := monitorMetrics[in.Metric]; !ok {
			return fmt.Errorf("unknown metric %q", in.Metric)
		}
		m.Metric = in.Metric
	}
	if in.Comparison != "" {
		if in.Comparison != "above" && in.Comparison != "below" {
			return errors.New("comparison must be above or below")
		}
		m.Comparison = in.Comparison
	}
	if in.Threshold != nil {
		m.Threshold = *in.Threshold
	}
	if in.DurationMinutes != 0 {
		if in.DurationMinutes < 1 || in.DurationMinutes > 1440 {
			return errors.New("durationMinutes must be between 1 and 1440")
		}
		m.DurationMinutes = in.DurationMinutes
	}
	if in.Enabled != nil {
		m.Enabled = *in.Enabled
	}
	if in.Name != "" {
		m.Name = strings.TrimSpace(in.Name)
	}
	if m.Metric == "" {
		return errors.New("metric is required")
	}
	if m.Name == "" {
		m.Name = fmt.Sprintf("%s %s %g", m.Metric, m.Comparison, m.Threshold)
	}
	return nil
}

func (s *Server) listMonitors(w http.ResponseWriter, r *http.Request) {
	sv, env, err := s.serviceCtx(r, "viewer", true)
	if err != nil {
		s.fail(w, err)
		return
	}
	ms, err := s.store.ListMonitors(r.Context(), &sv.ID, &env.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"monitors": ms, "metrics": monitorMetrics})
}

func (s *Server) createMonitor(w http.ResponseWriter, r *http.Request) {
	sv, env, err := s.serviceCtx(r, "member", true)
	if err != nil {
		s.fail(w, err)
		return
	}
	var in monitorInput
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if in.Threshold == nil {
		writeError(w, http.StatusUnprocessableEntity, "threshold is required")
		return
	}
	m := Monitor{ProjectID: sv.ProjectID, ServiceID: sv.ID, EnvironmentID: env.ID, Comparison: "above", DurationMinutes: 5, Enabled: true}
	if err := in.apply(&m); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	m, err = s.store.SaveMonitor(r.Context(), m)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, &sv.ProjectID, "monitor.create", "monitor", &m.ID, m)
	writeJSON(w, http.StatusCreated, m)
}

func (s *Server) monitorFromURL(r *http.Request, min string) (Monitor, error) {
	id, err := uuidParam(r, "monitorID")
	if err != nil {
		return Monitor{}, err
	}
	m, err := s.store.GetMonitor(r.Context(), id)
	if err != nil {
		return m, err
	}
	return m, s.authorizeProject(r, m.ProjectID, min)
}

func (s *Server) updateMonitor(w http.ResponseWriter, r *http.Request) {
	m, err := s.monitorFromURL(r, "member")
	if err != nil {
		s.fail(w, err)
		return
	}
	var in monitorInput
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if err := in.apply(&m); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if m, err = s.store.SaveMonitor(r.Context(), m); err != nil {
		s.fail(w, err)
		return
	}
	s.monitors.forget(m.ID)
	s.audit(r, &m.ProjectID, "monitor.update", "monitor", &m.ID, m)
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) deleteMonitor(w http.ResponseWriter, r *http.Request) {
	m, err := s.monitorFromURL(r, "member")
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := s.store.DeleteMonitor(r.Context(), m.ID); err != nil {
		s.fail(w, err)
		return
	}
	s.monitors.forget(m.ID)
	s.audit(r, &m.ProjectID, "monitor.delete", "monitor", &m.ID, nil)
	w.WriteHeader(http.StatusNoContent)
}

// ---- monitor evaluation ---------------------------------------------------------------------

// monitorTracker remembers per-monitor history between evaluations: consecutive breaches
// for gauges and restart samples for the restart window.
type monitorTracker struct {
	mu       sync.Mutex
	breaches map[uuid.UUID]int
	oks      map[uuid.UUID]int
	restarts map[uuid.UUID][]restartSample
}

type restartSample struct {
	at    time.Time
	total int
}

func newMonitorTracker() *monitorTracker {
	return &monitorTracker{breaches: map[uuid.UUID]int{}, oks: map[uuid.UUID]int{}, restarts: map[uuid.UUID][]restartSample{}}
}

func (t *monitorTracker) forget(id uuid.UUID) {
	t.mu.Lock()
	delete(t.breaches, id)
	delete(t.oks, id)
	delete(t.restarts, id)
	t.mu.Unlock()
}

func (s *Server) runMonitors(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.evaluateMonitors(ctx)
		}
	}
}

func (s *Server) evaluateMonitors(ctx context.Context) {
	ms, err := s.store.ListMonitors(ctx, nil, nil)
	if err != nil {
		s.log.Error("list monitors", "err", err)
		return
	}
	for _, m := range ms {
		if !m.Enabled {
			continue
		}
		value, ok := s.monitorValue(ctx, m)
		s.applyMonitorResult(ctx, m, value, ok)
	}
}

// windowed metrics are already aggregated over the monitor's duration, so one breach is
// enough; gauges must breach on every check for the whole duration.
func windowedMetric(metric string) bool {
	return strings.HasPrefix(metric, "http_") || metric == "restarts"
}

func breached(m Monitor, v float64) bool {
	if m.Comparison == "below" {
		return v < m.Threshold
	}
	return v > m.Threshold
}

func (s *Server) applyMonitorResult(ctx context.Context, m Monitor, value float64, ok bool) {
	var vp *float64
	if ok {
		vp = &value
	}
	s.monitors.mu.Lock()
	state := m.State
	switch {
	case !ok:
		// No data (service stopped): resolve open alerts, keep quiet otherwise.
		s.monitors.breaches[m.ID] = 0
		if state == "alerting" {
			state = "ok"
		}
	case breached(m, value):
		s.monitors.oks[m.ID] = 0
		s.monitors.breaches[m.ID]++
		need := 1
		if !windowedMetric(m.Metric) {
			need = m.DurationMinutes
		}
		if s.monitors.breaches[m.ID] >= need {
			state = "alerting"
		}
	default:
		s.monitors.breaches[m.ID] = 0
		s.monitors.oks[m.ID]++
		// Two healthy checks in a row before resolving, to avoid flapping.
		if state == "alerting" && s.monitors.oks[m.ID] >= 2 {
			state = "ok"
		}
	}
	s.monitors.mu.Unlock()
	changed := state != m.State
	if err := s.store.SetMonitorState(ctx, m.ID, vp, state, changed); err != nil {
		s.log.Error("save monitor state", "err", err)
		return
	}
	if !changed {
		return
	}
	typ := EventMonitorTriggered
	if state == "ok" {
		typ = EventMonitorResolved
	}
	ev, err := s.newServiceEvent(ctx, typ, m.ServiceID, m.EnvironmentID)
	if err != nil {
		return
	}
	ev.Monitor = map[string]any{"id": m.ID, "name": m.Name, "metric": m.Metric, "comparison": m.Comparison, "threshold": m.Threshold,
		"durationMinutes": m.DurationMinutes, "value": vp, "state": state}
	if state == "alerting" {
		ev.Message = fmt.Sprintf("🔴 %s on %s (%s/%s): %s is %.4g (%s %g)", m.Name, ev.Service.Name, ev.Project.Name, ev.Environment.Name, m.Metric, value, m.Comparison, m.Threshold)
	} else {
		ev.Message = fmt.Sprintf("🟢 Resolved: %s on %s (%s/%s)", m.Name, ev.Service.Name, ev.Project.Name, ev.Environment.Name)
	}
	s.dispatch(ctx, ev)
}

// monitorValue measures a monitor's metric now; ok is false when there is nothing to measure.
func (s *Server) monitorValue(ctx context.Context, m Monitor) (float64, bool) {
	dep, err := s.store.ActiveDeployment(ctx, m.ServiceID, m.EnvironmentID)
	if err != nil {
		return 0, false
	}
	ws := s.hub.WorkloadStatuses(dep.ID)
	switch m.Metric {
	case "cpu_percent", "memory_mb", "memory_percent", "restarts":
		if len(ws) == 0 {
			return 0, false
		}
		var cpu float64
		var mem uint64
		restarts := 0
		for _, w := range ws {
			cpu += w.CPUPercent
			mem += w.MemoryBytes
			restarts += w.Restarts
		}
		switch m.Metric {
		case "cpu_percent":
			return cpu, true
		case "memory_mb":
			return float64(mem) / (1 << 20), true
		case "memory_percent":
			limit := float64(dep.Config.Defaults().Deploy.Resources.MemoryMB) * float64(len(ws)) * (1 << 20)
			if limit == 0 && dep.NodeID != nil {
				if st, ok := s.hub.NodeStatus(*dep.NodeID); ok {
					limit = float64(st.Capacity.MemoryBytes)
				}
			}
			if limit == 0 {
				return 0, false
			}
			return 100 * float64(mem) / limit, true
		default: // restarts within the window
			now := time.Now()
			s.monitors.mu.Lock()
			defer s.monitors.mu.Unlock()
			samples := append(s.monitors.restarts[m.ID], restartSample{now, restarts})
			cut := now.Add(-time.Duration(m.DurationMinutes) * time.Minute)
			for len(samples) > 1 && samples[0].at.Before(cut) {
				samples = samples[1:]
			}
			s.monitors.restarts[m.ID] = samples
			return float64(max(restarts-samples[0].total, 0)), true
		}
	}
	// HTTP metrics over the monitor's window, from every node's edge.
	since := time.Now().Add(-time.Duration(m.DurationMinutes) * time.Minute)
	answers, _ := s.askAllNodes(ctx, protocol.RequestHTTPMetrics, protocol.HTTPMetricsRequest{ServiceID: m.ServiceID.String(), EnvironmentID: m.EnvironmentID.String(), Since: since})
	var all []protocol.HTTPMetricBucket
	for _, raw := range answers {
		var bs []protocol.HTTPMetricBucket
		if json.Unmarshal(raw, &bs) == nil {
			all = append(all, bs...)
		}
	}
	sum, _ := mergeHTTPMetrics(all, since, time.Minute, time.Now())
	switch m.Metric {
	case "http_requests":
		return float64(sum.Requests) / float64(m.DurationMinutes), true
	case "http_error_rate":
		return sum.ErrorRate * 100, true
	case "http_p95_ms":
		if sum.Requests == 0 {
			return 0, false
		}
		return sum.P95MS, true
	}
	return 0, false
}
