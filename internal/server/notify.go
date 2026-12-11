package server

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/tayfunerbilen/servera/internal/ids"
	"github.com/tayfunerbilen/servera/internal/netguard"
	"github.com/tayfunerbilen/servera/internal/protocol"
)

// ---- notification channels --------------------------------------------------------------------
//
// Channels are installation-wide destinations an owner sets up once: a webhook, Slack, Discord,
// Telegram or an email address. They receive platform events (a node went offline, a disk is
// filling up) and, if subscribed, the events of every project (or of selected ones), so the team
// does not need a webhook per project. Project webhooks keep working alongside.

const (
	EventNodeOffline      = "node.offline"
	EventNodeOnline       = "node.online"
	EventNodeDiskLow      = "node.disk_low"
	EventNodeDiskOK       = "node.disk_ok"
	EventNodeMemoryHigh   = "node.memory_high"
	EventNodeMemoryOK     = "node.memory_ok"
	EventNodeRAIDDegraded = "node.raid_degraded"
	EventNodeRAIDOK       = "node.raid_ok"
	EventNodeDiskFailing  = "node.disk_failing"
	EventNodeDiskHealthy  = "node.disk_healthy"
	EventControlPlaneBkp  = "platform.backup_failed"
	settingSMTP           = "smtp" // sealed smtpSettings JSON
	telegramAPIDefault    = "https://api.telegram.org"
	platformCheckInterval = time.Minute
)

var platformEvents = []string{EventNodeOffline, EventNodeOnline, EventNodeDiskLow, EventNodeDiskOK, EventNodeMemoryHigh, EventNodeMemoryOK,
	EventNodeRAIDDegraded, EventNodeRAIDOK, EventNodeDiskFailing, EventNodeDiskHealthy, EventControlPlaneBkp}

func channelEvents() []string { return append(append([]string(nil), platformEvents...), allEvents...) }

type channelConfig struct {
	URL      string `json:"url,omitempty"`      // webhook, slack, discord
	Secret   string `json:"secret,omitempty"`   // webhook signing secret
	BotToken string `json:"botToken,omitempty"` // telegram
	ChatID   string `json:"chatId,omitempty"`   // telegram
	Email    string `json:"email,omitempty"`    // email
}

type NotificationChannel struct {
	ID             uuid.UUID   `json:"id"`
	Name           string      `json:"name"`
	Kind           string      `json:"kind"`
	Target         string      `json:"target"` // what it points at, without secrets
	Events         []string    `json:"events"`
	Projects       []uuid.UUID `json:"projects"`
	Enabled        bool        `json:"enabled"`
	LastStatus     string      `json:"lastStatus"`
	LastError      string      `json:"lastError"`
	LastDeliveryAt *time.Time  `json:"lastDeliveryAt"`
	CreatedAt      time.Time   `json:"createdAt"`

	cfg channelConfig
}

const channelCols = `id,name,kind,config_enc,events,project_ids,enabled,last_status,last_error,last_delivery_at,created_at`

func (s *Store) scanChannel(r pgx.Row) (NotificationChannel, error) {
	var c NotificationChannel
	var enc []byte
	if err := r.Scan(&c.ID, &c.Name, &c.Kind, &enc, &c.Events, &c.Projects, &c.Enabled, &c.LastStatus, &c.LastError, &c.LastDeliveryAt, &c.CreatedAt); err != nil {
		return c, mapErr(err)
	}
	raw, err := s.box.Open(enc, c.ID[:])
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(raw, &c.cfg); err != nil {
		return c, err
	}
	switch c.Kind {
	case "telegram":
		c.Target = "chat " + c.cfg.ChatID
	case "email":
		c.Target = c.cfg.Email
	default:
		c.Target = urlHint(c.cfg.URL)
	}
	return c, nil
}

func (s *Store) ListChannels(ctx context.Context) ([]NotificationChannel, error) {
	rows, err := s.db.Query(ctx, `SELECT `+channelCols+` FROM notification_channels ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (NotificationChannel, error) { return s.scanChannel(r) })
}

func (s *Store) GetChannel(ctx context.Context, id uuid.UUID) (NotificationChannel, error) {
	return s.scanChannel(s.db.QueryRow(ctx, `SELECT `+channelCols+` FROM notification_channels WHERE id=$1`, id))
}

func (s *Store) SaveChannel(ctx context.Context, c NotificationChannel) (NotificationChannel, error) {
	if c.ID == uuid.Nil {
		c.ID = ids.New()
	}
	raw, _ := json.Marshal(c.cfg)
	return s.scanChannel(s.db.QueryRow(ctx, `INSERT INTO notification_channels (id,name,kind,config_enc,events,project_ids,enabled) VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (id) DO UPDATE SET name=$2, config_enc=$4, events=$5, project_ids=$6, enabled=$7 RETURNING `+channelCols,
		c.ID, c.Name, c.Kind, s.box.Seal(raw, c.ID[:]), c.Events, c.Projects, c.Enabled))
}

func (s *Store) DeleteChannel(ctx context.Context, id uuid.UUID) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM notification_channels WHERE id=$1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Store) recordChannelDelivery(ctx context.Context, id uuid.UUID, errMsg string) {
	status := "ok"
	if errMsg != "" {
		status = "failed"
	}
	_, _ = s.db.Exec(ctx, `UPDATE notification_channels SET last_status=$2, last_error=$3, last_delivery_at=now() WHERE id=$1`, id, status, errMsg)
}

// ---- SMTP ---------------------------------------------------------------------------------------

type smtpSettings struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	From     string `json:"from"`
	// TLS: "starttls" (default, port 587), "tls" (implicit, port 465) or "none" (local relays only).
	TLS string `json:"tls"`
}

func (st smtpSettings) validate() error {
	if st.Host == "" || st.Port <= 0 || st.Port > 65535 || !strings.Contains(st.From, "@") {
		return errors.New("smtp needs host, port and a from address")
	}
	switch st.TLS {
	case "", "starttls", "tls", "none":
	default:
		return errors.New(`tls must be "starttls", "tls" or "none"`)
	}
	return nil
}

func sendMail(ctx context.Context, st smtpSettings, to, subject, body string) error {
	addr := net.JoinHostPort(st.Host, strconv.Itoa(st.Port))
	d := &net.Dialer{Timeout: 15 * time.Second}
	var conn net.Conn
	var err error
	if st.TLS == "tls" {
		conn, err = tls.DialWithDialer(d, "tcp", addr, &tls.Config{ServerName: st.Host})
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	c, err := smtp.NewClient(conn, st.Host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if st.TLS == "" || st.TLS == "starttls" {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("the SMTP server does not offer STARTTLS; set tls to \"tls\" or, for a local relay, \"none\"")
		}
		if err := c.StartTLS(&tls.Config{ServerName: st.Host}); err != nil {
			return err
		}
	}
	if st.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", st.Username, st.Password, st.Host)); err != nil {
			return err
		}
	}
	if err := c.Mail(st.From); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	msg := "From: " + st.From + "\r\nTo: " + to + "\r\nSubject: " + strings.ReplaceAll(subject, "\n", " ") +
		"\r\nDate: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" +
		strings.ReplaceAll(body, "\n", "\r\n") + "\r\n"
	if _, err := io.WriteString(w, msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// ---- delivery ------------------------------------------------------------------------------------

func (c NotificationChannel) wants(ev *Event) bool {
	if !c.Enabled {
		return false
	}
	if ev.Type != EventTest && !slices.Contains(c.Events, ev.Type) {
		return false
	}
	if ev.projectID != uuid.Nil && c.Projects != nil && !slices.Contains(c.Projects, ev.projectID) {
		return false
	}
	return true
}

func (s *Server) dispatchChannels(ctx context.Context, ev *Event) {
	chs, err := s.store.ListChannels(ctx)
	if err != nil {
		s.log.Error("list notification channels", "err", err)
		return
	}
	for _, c := range chs {
		if c.wants(ev) {
			go func(c NotificationChannel) {
				err := s.deliverChannel(context.Background(), c, ev)
				msg := ""
				if err != nil {
					msg = err.Error()
					s.log.Warn("notification failed", "channel", c.Name, "err", err)
				}
				s.store.recordChannelDelivery(context.Background(), c.ID, msg)
			}(c)
		}
	}
}

// deliverChannel sends one event, retrying twice on failure (tests are not retried).
func (s *Server) deliverChannel(ctx context.Context, c NotificationChannel, ev *Event) error {
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			if ev.Type == EventTest {
				break
			}
			time.Sleep(webhookRetryDelays[attempt-1])
		}
		if err = s.sendChannel(ctx, c, ev); err == nil {
			return nil
		}
	}
	return err
}

func (s *Server) sendChannel(ctx context.Context, c NotificationChannel, ev *Event) error {
	text := ev.Message
	if ev.URL != "" {
		text += "\n" + ev.URL
	}
	switch c.Kind {
	case "webhook", "slack", "discord":
		format := map[string]string{"webhook": "servera", "slack": "slack", "discord": "discord"}[c.Kind]
		w := Webhook{ID: c.ID, url: c.cfg.URL, secret: c.cfg.Secret, Format: format}
		_, msg := s.postWebhook(w, ev, webhookBody(format, ev))
		if msg != "" {
			return errors.New(msg)
		}
		return nil
	case "telegram":
		base := os.Getenv("SERVERA_TELEGRAM_API") // tests point this at a fake server
		if base == "" {
			base = telegramAPIDefault
		}
		body, _ := json.Marshal(map[string]any{"chat_id": c.cfg.ChatID, "text": truncate(text, 4000), "disable_web_page_preview": true})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(base, "/")+"/bot"+c.cfg.BotToken+"/sendMessage", bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := s.outbound.Do(req)
		if err != nil {
			// The URL contains the bot token: never let it reach logs.
			return errors.New("telegram: " + strings.ReplaceAll(netguard.Redact(err), c.cfg.BotToken, "<token>"))
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
			return fmt.Errorf("telegram: %s: %s", resp.Status, strings.TrimSpace(string(raw)))
		}
		return nil
	case "email":
		var st smtpSettings
		ok, err := s.loadSealed(ctx, settingSMTP, &st)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("set up SMTP in Settings → Notifications first")
		}
		subject := "[Servera] " + truncate(strings.SplitN(ev.Message, "\n", 2)[0], 120)
		return sendMail(ctx, st, c.cfg.Email, subject, text+"\n\nEvent: "+ev.Type+"\nTime: "+ev.Timestamp.Format(time.RFC1123))
	}
	return fmt.Errorf("unknown channel kind %q", c.Kind)
}

// ---- platform health -----------------------------------------------------------------------------

type platformMonitor struct {
	mu          sync.Mutex
	memoryHigh  map[uuid.UUID]int // consecutive checks above 95%
	memoryOK    map[uuid.UUID]int
	offlineSeen map[uuid.UUID]time.Time
}

func newPlatformMonitor() *platformMonitor {
	return &platformMonitor{memoryHigh: map[uuid.UUID]int{}, memoryOK: map[uuid.UUID]int{}, offlineSeen: map[uuid.UUID]time.Time{}}
}

// Thresholds, overridable for tests with SERVERA_ALERT_* variables.
func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}

func (s *Server) runPlatformMonitor(ctx context.Context) {
	tick := time.NewTicker(platformCheckInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.checkPlatform(ctx)
		}
	}
}

// setPlatformAlert records a condition's state and notifies on changes. It returns true when
// the state changed.
func (s *Server) setPlatformAlert(ctx context.Context, key string, alerting bool, typ, message string, node *Node) bool {
	state := "ok"
	if alerting {
		state = "alerting"
	}
	var prev string
	err := s.store.db.QueryRow(ctx, `SELECT state FROM platform_alerts WHERE key=$1`, key).Scan(&prev)
	if errors.Is(err, pgx.ErrNoRows) {
		prev = "ok"
	} else if err != nil {
		return false
	}
	if prev == state {
		// Still raised: what it says may have grown (a lost node's services found later), without
		// notifying again.
		if alerting {
			_, _ = s.store.db.Exec(ctx, `UPDATE platform_alerts SET message=$2, updated_at=now() WHERE key=$1 AND message<>$2`, key, message)
		}
		return false
	}
	_, _ = s.store.db.Exec(ctx, `INSERT INTO platform_alerts (key,state,message,since) VALUES ($1,$2,$3,now())
		ON CONFLICT (key) DO UPDATE SET state=$2, message=$3, since=now(), updated_at=now()`, key, state, message)
	ev := &Event{ID: ids.New(), Type: typ, Timestamp: time.Now().UTC(), Message: message, URL: s.publicURL() + "/nodes"}
	if node != nil {
		ev.Node = map[string]any{"id": node.ID, "name": node.Name}
	}
	s.dispatchChannels(ctx, ev)
	return true
}

func (s *Server) checkPlatform(ctx context.Context) {
	nodes, err := s.store.ListNodes(ctx)
	if err != nil {
		return
	}
	offlineAfter := time.Duration(envInt("SERVERA_ALERT_OFFLINE_SECONDS", 120)) * time.Second
	diskLowPct := float64(envInt("SERVERA_ALERT_DISK_PERCENT", 10))
	pm := s.platform
	for _, n := range nodes {
		if n.Status == "pending" {
			continue
		}
		n := n
		// Offline: agent disconnected for longer than offlineAfter.
		online := s.hub.Online(n.ID)
		pm.mu.Lock()
		if online {
			delete(pm.offlineSeen, n.ID)
		} else if _, ok := pm.offlineSeen[n.ID]; !ok {
			pm.offlineSeen[n.ID] = time.Now()
		}
		since, off := pm.offlineSeen[n.ID]
		pm.mu.Unlock()
		key := "node:" + n.ID.String() + ":offline"
		if off && time.Since(since) >= offlineAfter {
			s.setPlatformAlert(ctx, key, true, EventNodeOffline, fmt.Sprintf("🔴 Node %s is offline: its agent has not been connected for %s. Services on it may be down.", n.Name, time.Since(since).Round(time.Second)), &n)
		} else if online {
			s.setPlatformAlert(ctx, key, false, EventNodeOnline, fmt.Sprintf("🟢 Node %s is back online.", n.Name), &n)
		}
		st, ok := s.hub.NodeStatus(n.ID)
		if !online || !ok {
			continue
		}
		c := st.Capacity
		// Disk: below 10% (or 5 GB) free; clear above 15% and 7.5 GB (hysteresis).
		if c.DiskBytes > 0 {
			pct := 100 * float64(c.DiskFree) / float64(c.DiskBytes)
			key := "node:" + n.ID.String() + ":disk"
			const gb = 1 << 30
			if pct < diskLowPct || c.DiskFree < 5*gb {
				s.setPlatformAlert(ctx, key, true, EventNodeDiskLow, fmt.Sprintf("🔴 Node %s is running out of disk: %.1f%% free (%s of %s). Backups, builds and databases fail when it is full.", n.Name, pct, humanSize(c.DiskFree), humanSize(c.DiskBytes)), &n)
			} else if pct > diskLowPct*1.5 && c.DiskFree > 7.5*gb {
				s.setPlatformAlert(ctx, key, false, EventNodeDiskOK, fmt.Sprintf("🟢 Disk space on node %s is fine again: %.1f%% free.", n.Name, pct), &n)
			}
		}
		// Memory: above 95% for 10 consecutive minutes; clear below 90% twice.
		if c.MemoryBytes > 0 && c.MemoryUsed > 0 {
			pct := 100 * float64(c.MemoryUsed) / float64(c.MemoryBytes)
			key := "node:" + n.ID.String() + ":memory"
			need := envInt("SERVERA_ALERT_MEMORY_MINUTES", 10)
			pm.mu.Lock()
			if pct > 95 {
				pm.memoryHigh[n.ID]++
				pm.memoryOK[n.ID] = 0
			} else {
				pm.memoryHigh[n.ID] = 0
				if pct < 90 {
					pm.memoryOK[n.ID]++
				}
			}
			high, okCount := pm.memoryHigh[n.ID], pm.memoryOK[n.ID]
			pm.mu.Unlock()
			if high >= need {
				s.setPlatformAlert(ctx, key, true, EventNodeMemoryHigh, fmt.Sprintf("🔴 Node %s has used %.0f%% of its memory for %d minutes; the kernel may start killing containers.", n.Name, pct, need), &n)
			} else if okCount >= 2 {
				s.setPlatformAlert(ctx, key, false, EventNodeMemoryOK, fmt.Sprintf("🟢 Memory on node %s is back to %.0f%%.", n.Name, pct), &n)
			}
		}
		if c.Storage != nil {
			s.checkStorage(ctx, n, c.Storage)
		}
	}
}

// checkStorage alerts on a degraded RAID array and on a disk that fails or shows warning signs,
// and once more when each is healthy again. A rebuild after a disk swap keeps the array degraded
// until it completes, so it alerts once and clears once.
func (s *Server) checkStorage(ctx context.Context, n Node, h *protocol.StorageHealth) {
	for _, a := range h.Arrays {
		key := "node:" + n.ID.String() + ":raid:" + a.Name
		if a.Degraded() {
			sync := ""
			if a.Sync != "" {
				sync = " (" + a.Sync + ")"
			}
			s.setPlatformAlert(ctx, key, true, EventNodeRAIDDegraded, fmt.Sprintf("🔴 RAID array %s on node %s is degraded: %d of %d disks active%s. Its data now lives on fewer disks than it should; replace the failed disk before another one fails.", a.Name, n.Name, a.Active, a.Devices, sync), &n)
		} else {
			s.setPlatformAlert(ctx, key, false, EventNodeRAIDOK, fmt.Sprintf("🟢 RAID array %s on node %s has all %d disks again.", a.Name, n.Name, a.Devices), &n)
		}
	}
	for _, d := range h.Disks {
		key := "node:" + n.ID.String() + ":smart:" + d.Device
		name := d.Device
		if d.Model != "" {
			name += " (" + d.Model + ")"
		}
		if !d.Passed || d.Problem != "" {
			s.setPlatformAlert(ctx, key, true, EventNodeDiskFailing, fmt.Sprintf("🔴 Disk %s on node %s shows signs of failing: %s. Check that backups are current and plan to replace it.", name, n.Name, d.Problem), &n)
		} else {
			s.setPlatformAlert(ctx, key, false, EventNodeDiskHealthy, fmt.Sprintf("🟢 Disk %s on node %s reports healthy again.", name, n.Name), &n)
		}
	}
}

func humanSize(b uint64) string {
	const gb = 1 << 30
	if b >= gb {
		return fmt.Sprintf("%.1f GB", float64(b)/gb)
	}
	return fmt.Sprintf("%d MB", b>>20)
}

// ---- API (owners) ---------------------------------------------------------------------------------

type channelInput struct {
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	URL      string   `json:"url"`
	BotToken string   `json:"botToken"`
	ChatID   string   `json:"chatId"`
	Email    string   `json:"email"`
	Events   []string `json:"events"`
	Projects []string `json:"projects"`
	Enabled  *bool    `json:"enabled"`
}

func (s *Server) listChannels(w http.ResponseWriter, r *http.Request) {
	if !s.isInstanceAdmin(r) {
		s.fail(w, errForbidden)
		return
	}
	chs, err := s.store.ListChannels(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	var st smtpSettings
	hasSMTP, _ := s.loadSealed(r.Context(), settingSMTP, &st)
	alerts := []map[string]any{}
	rows, err := s.store.db.Query(r.Context(), `SELECT key, message, since FROM platform_alerts WHERE state='alerting' ORDER BY since`)
	if err == nil {
		for rows.Next() {
			var k, m string
			var since time.Time
			if rows.Scan(&k, &m, &since) == nil {
				alerts = append(alerts, map[string]any{"key": k, "message": m, "since": since})
			}
		}
		rows.Close()
	}
	smtpOut := map[string]any{"configured": hasSMTP}
	if hasSMTP {
		smtpOut["host"], smtpOut["port"], smtpOut["from"], smtpOut["tls"], smtpOut["username"] = st.Host, st.Port, st.From, st.TLS, st.Username
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": chs, "events": channelEvents(), "platformEvents": platformEvents, "smtp": smtpOut, "activeAlerts": alerts})
}

func (s *Server) applyChannelInput(r *http.Request, c *NotificationChannel, in channelInput) error {
	if in.Name != "" {
		c.Name = strings.TrimSpace(in.Name)
	}
	if c.Kind == "" {
		c.Kind = in.Kind
	}
	switch c.Kind {
	case "webhook", "slack", "discord":
		if in.URL != "" {
			if err := s.checkOutboundURL(r.Context(), in.URL); err != nil {
				return err
			}
			c.cfg.URL = in.URL
		}
		if c.cfg.URL == "" {
			return errors.New("url is required")
		}
		if c.Kind == "webhook" && c.cfg.Secret == "" {
			c.cfg.Secret = randomSecret()
		}
	case "telegram":
		if in.BotToken != "" {
			c.cfg.BotToken = strings.TrimSpace(in.BotToken)
		}
		if in.ChatID != "" {
			c.cfg.ChatID = strings.TrimSpace(in.ChatID)
		}
		if c.cfg.BotToken == "" || c.cfg.ChatID == "" || strings.ContainsAny(c.cfg.BotToken, "/?# ") {
			return errors.New("telegram needs botToken (from @BotFather) and chatId")
		}
	case "email":
		if in.Email != "" {
			c.cfg.Email = strings.TrimSpace(in.Email)
		}
		if !strings.Contains(c.cfg.Email, "@") || strings.ContainsAny(c.cfg.Email, "\r\n ") {
			return errors.New("a valid email address is required")
		}
	default:
		return errors.New("kind must be webhook, slack, discord, telegram or email")
	}
	if in.Events != nil || len(c.Events) == 0 {
		all := channelEvents()
		if len(in.Events) == 0 || slices.Contains(in.Events, "*") {
			c.Events = all
		} else {
			c.Events = nil
			for _, e := range in.Events {
				if !slices.Contains(all, e) {
					return fmt.Errorf("unknown event %q", e)
				}
				if !slices.Contains(c.Events, e) {
					c.Events = append(c.Events, e)
				}
			}
		}
	}
	if in.Projects != nil {
		c.Projects = nil
		if len(in.Projects) > 0 {
			for _, p := range in.Projects {
				id, err := uuid.Parse(p)
				if err != nil {
					return fmt.Errorf("invalid project id %q", p)
				}
				c.Projects = append(c.Projects, id)
			}
		}
	}
	if in.Enabled != nil {
		c.Enabled = *in.Enabled
	}
	if c.Name == "" {
		c.Name = c.Kind
	}
	return nil
}

func (s *Server) createChannel(w http.ResponseWriter, r *http.Request) {
	if !s.isInstanceAdmin(r) {
		s.fail(w, errForbidden)
		return
	}
	var in channelInput
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	c := NotificationChannel{Enabled: true}
	if err := s.applyChannelInput(r, &c, in); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	c, err := s.store.SaveChannel(r.Context(), c)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, nil, "notification_channel.create", "notification_channel", &c.ID, map[string]any{"kind": c.Kind, "target": c.Target})
	out := map[string]any{"channel": c}
	if c.Kind == "webhook" {
		out["secret"] = c.cfg.Secret // shown once
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) updateChannel(w http.ResponseWriter, r *http.Request) {
	if !s.isInstanceAdmin(r) {
		s.fail(w, errForbidden)
		return
	}
	id, err := uuidParam(r, "channelID")
	if err != nil {
		s.fail(w, err)
		return
	}
	c, err := s.store.GetChannel(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	var in channelInput
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	in.Kind = ""
	if err := s.applyChannelInput(r, &c, in); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if c, err = s.store.SaveChannel(r.Context(), c); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, nil, "notification_channel.update", "notification_channel", &c.ID, map[string]any{"events": c.Events, "enabled": c.Enabled})
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) deleteChannel(w http.ResponseWriter, r *http.Request) {
	if !s.isInstanceAdmin(r) {
		s.fail(w, errForbidden)
		return
	}
	id, err := uuidParam(r, "channelID")
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := s.store.DeleteChannel(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, nil, "notification_channel.delete", "notification_channel", &id, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) testChannel(w http.ResponseWriter, r *http.Request) {
	if !s.isInstanceAdmin(r) {
		s.fail(w, errForbidden)
		return
	}
	id, err := uuidParam(r, "channelID")
	if err != nil {
		s.fail(w, err)
		return
	}
	c, err := s.store.GetChannel(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	ev := &Event{ID: ids.New(), Type: EventTest, Timestamp: time.Now().UTC(), Message: "Test notification from Servera (" + c.Name + ")", URL: s.publicURL()}
	start := time.Now()
	err = s.sendChannel(r.Context(), c, ev)
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	s.store.recordChannelDelivery(r.Context(), c.ID, msg)
	writeJSON(w, http.StatusOK, map[string]any{"error": msg, "durationMs": time.Since(start).Milliseconds()})
}

func (s *Server) putSMTP(w http.ResponseWriter, r *http.Request) {
	if !s.isInstanceAdmin(r) {
		s.fail(w, errForbidden)
		return
	}
	var in smtpSettings
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if in.Password == "" { // keep the stored password when the form leaves it empty
		var cur smtpSettings
		if ok, _ := s.loadSealed(r.Context(), settingSMTP, &cur); ok && cur.Host == in.Host && cur.Username == in.Username {
			in.Password = cur.Password
		}
	}
	if err := in.validate(); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err := s.saveSealed(r.Context(), settingSMTP, in); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, nil, "settings.smtp", "settings", nil, map[string]any{"host": in.Host, "port": in.Port, "from": in.From})
	w.WriteHeader(http.StatusNoContent)
}
