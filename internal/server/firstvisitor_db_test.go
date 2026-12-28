package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/servera-build/servera/internal/model"
	"github.com/servera-build/servera/internal/protocol"
	"github.com/servera-build/servera/internal/wire"
)

// visitFixture is an app that serves, a new version of it whose container is healthy, and the server
// both run on, with an agent the test answers for.
type visitFixture struct {
	s        *Server
	owner    User
	project  Project
	env      Environment
	service  Service
	node     Node
	old, new Deployment
	token    string
	url      string
}

const visitDomain = "shop.example.com"

func newVisitFixture(t *testing.T) *visitFixture {
	t.Helper()
	store := newTestStore(t)
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	f := &visitFixture{}
	f.s = &Server{store: store, log: slog.New(slog.DiscardHandler), cfg: Config{Version: "v-test", PanelDomain: "servera.test", ImageGCMinAge: 24 * time.Hour}}
	f.s.hub, f.s.deployer = newHub(f.s), newDeployer(f.s)
	owner, ws, err := store.CreateOwner(ctx, "owner@example.com", "Owner", "unused-password-hash")
	check(err)
	f.owner = *owner
	f.project, f.env, err = store.CreateProject(ctx, ws.ID, "Shop", "")
	check(err)
	cfg := model.ServiceConfig{Source: model.SourceConfig{Type: model.SourceImage, Image: "shop:1"}}
	f.service, err = store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "web", Kind: "app", Config: cfg})
	check(err)
	secret, hash := newToken("srvn_")
	f.node, err = store.CreateNode(ctx, "home", hash, true)
	check(err)
	f.url = secret
	_, err = store.CreateDomain(ctx, f.service.ID, f.env.ID, visitDomain, "custom", nil)
	check(err)
	for i, d := range []*Deployment{&f.old, &f.new} {
		*d = Deployment{ServiceID: f.service.ID, EnvironmentID: f.env.ID, NodeID: &f.node.ID, Trigger: "manual", Config: cfg}
		check(store.CreateDeployment(ctx, d))
		check(store.SetDeploymentEnv(ctx, d.ID, map[string]string{"PORT": "8080"}))
		check(store.SetDeploymentStatus(ctx, d.ID, []DeploymentStatus{StatusActive, StatusDeploying}[i], ""))
		*d, err = store.GetDeployment(ctx, d.ID)
		check(err)
	}
	token, tokenHash := newToken(tokenPrefix)
	_, err = store.CreateAPIToken(ctx, f.owner.ID, "test", tokenHash, token[:8])
	check(err)
	f.token = token

	hub := httptest.NewServer(http.HandlerFunc(f.s.hub.handleConnect))
	t.Cleanup(hub.Close)
	f.url = secret + " ws" + strings.TrimPrefix(hub.URL, "http")
	return f
}

func (f *visitFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.s.store.db.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// visitAgent is a server's agent: it reports both containers as healthy and leaves what the pages
// answer to the test. The pages people opened are saved too, so that nothing hangs on how fast it is.
type visitAgent struct {
	conn  *wire.Conn
	asked atomic.Int32
	last  atomic.Pointer[protocol.CheckPagesRequest]
	busy  atomic.Bool // with something else: it does not say that it did what it was told
	mute  atomic.Bool // its server lost its power: the connection stays, and nothing comes
	told  atomic.Pointer[protocol.DesiredState]
	did   func(revision int64)
}

var errNoAnswer = errors.New("say nothing")

func (f *visitFixture) agent(t *testing.T, boot string, features []string, pages []protocol.PageCount,
	answer func(protocol.CheckPagesRequest) (protocol.CheckPagesResult, error)) *visitAgent {
	t.Helper()
	ctx := t.Context()
	secret, url, _ := strings.Cut(f.url, " ")
	ws, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + secret}}})
	if err != nil {
		t.Fatal(err)
	}
	a := &visitAgent{conn: wire.New(ws)}
	t.Cleanup(func() { _ = a.conn.Close("the test is over") })
	send := func(typ, id string, data any) {
		if err := a.conn.Send(context.Background(), typ, id, data); err != nil && ctx.Err() == nil {
			t.Logf("agent: %v", err)
		}
	}
	if err := f.s.store.SavePages(ctx, pages); err != nil {
		t.Fatal(err)
	}
	send(protocol.TypeHello, "", protocol.Hello{ProtocolVersion: protocol.Version, AgentVersion: "v-test", Features: features, Boot: boot})
	var up []protocol.WorkloadStatus
	for _, d := range []Deployment{f.old, f.new} {
		up = append(up, protocol.WorkloadStatus{Name: workloadName("web", d.ID, 0), DeploymentID: d.ID.String(), State: protocol.StateHealthy, IP: "10.9.0.2"})
	}
	send(protocol.TypeNodeStatus, "", protocol.NodeStatus{Workloads: up})
	go func() { // it is heard every few seconds, without another report: a test may have changed the first
		for t := time.NewTicker(2 * time.Second); ctx.Err() == nil && !a.mute.Load(); <-t.C {
			if a.conn.Send(ctx, protocol.TypeLogs, "", []protocol.ShippedLog{}) != nil {
				return
			}
		}
	}()
	a.did = func(revision int64) {
		f.s.hub.mu.Lock() // in what it reported last, which a test may have changed
		defer f.s.hub.mu.Unlock()
		st := f.s.hub.status[f.node.ID]
		st.Revision = revision
		f.s.hub.status[f.node.ID] = st
	}
	go func() {
		for {
			env, err := a.conn.Recv(context.Background())
			if err != nil {
				return
			}
			var ds protocol.DesiredState
			if env.Type == protocol.TypeDesiredState && json.Unmarshal(env.Data, &ds) == nil {
				a.told.Store(&ds)
				if !a.busy.Load() {
					a.did(ds.Revision)
				}
			}
			var req protocol.Request
			if env.Type != protocol.TypeRequest || json.Unmarshal(env.Data, &req) != nil {
				continue
			}
			go func() {
				result := func(v any, err error) {
					if errors.Is(err, errNoAnswer) {
						return
					}
					r := protocol.Result{OK: err == nil}
					if err != nil {
						r.Error = err.Error()
					}
					r.Data, _ = json.Marshal(v)
					send(protocol.TypeResult, env.ID, r)
				}
				switch req.Kind {
				case protocol.RequestPages:
					result(pages, nil)
				case protocol.RequestCheckPages:
					var in protocol.CheckPagesRequest
					if err := json.Unmarshal(req.Payload, &in); err != nil {
						t.Error(err)
					}
					a.asked.Add(1)
					a.last.Store(&in)
					result(answer(in))
				default:
					result(nil, errors.New("not in this test"))
				}
			}()
		}
	}()
	deadline := time.Now().Add(10 * time.Second)
	for len(f.s.hub.healthyContainers(f.new)) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the agent did not connect")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return a
}

// same answers every page with 200 on both versions.
func same(req protocol.CheckPagesRequest) (out protocol.CheckPagesResult, err error) {
	for _, p := range req.Pages {
		out.Pages = append(out.Pages, protocol.CheckedPage{Path: p.Path, Before: 200, After: 200, MS: 12})
	}
	return out, nil
}

var withPageCheck = []string{protocol.FeaturePageCheck}

func (f *visitFixture) opened(path string, n int) protocol.PageCount {
	return protocol.PageCount{ServiceID: f.service.ID.String(), EnvironmentID: f.env.ID.String(), Host: visitDomain, Path: path, Opened: n, SeenAt: time.Now()}
}

// watch runs the deployer's last step for the new version and returns both versions afterwards.
func (f *visitFixture) watch(t *testing.T) (was, is Deployment) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	f.s.deployer.watch(ctx, f.new)
	if ctx.Err() != nil {
		t.Fatal("the deployment came to no end")
	}
	return f.both(t)
}

func (f *visitFixture) both(t *testing.T) (was, is Deployment) {
	t.Helper()
	was, err := f.s.store.GetDeployment(t.Context(), f.old.ID)
	if err != nil {
		t.Fatal(err)
	}
	if is, err = f.s.store.GetDeployment(t.Context(), f.new.ID); err != nil {
		t.Fatal(err)
	}
	return was, is
}

func (f *visitFixture) log(t *testing.T) string {
	t.Helper()
	lines, err := f.s.store.DeploymentLogs(t.Context(), f.new.ID, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Line + "\n")
	}
	return b.String()
}

func (f *visitFixture) call(t *testing.T, method, path string, body any) (int, string) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequestWithContext(t.Context(), method, "/api/v1"+path, &buf)
	req.Header.Set("Authorization", "Bearer "+f.token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	f.s.routes().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestFirstVisitPasses(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	if err := f.s.store.UpsertVariables(t.Context(), f.project.ID, f.env.ID, &f.service.ID, map[string]string{"PLAIN": "x"}, nil); err != nil {
		t.Fatal(err)
	}
	a := f.agent(t, "1", withPageCheck, []protocol.PageCount{f.opened("/cart", 9), f.opened("/", 20)}, same)
	was, is := f.watch(t)
	if was.Status != StatusRemoved || is.Status != StatusActive || is.StatusDetail != "" {
		t.Fatalf("before %s, new %s (%s)", was.Status, is.Status, is.StatusDetail)
	}
	if c := is.Check; c == nil || c.Result != checkPassed || len(c.Pages) != 2 || c.Pages[1].Path != "/cart" || c.Pages[1].Host != "" || c.At.IsZero() {
		t.Errorf("check %+v", c)
	}
	req := a.last.Load()
	if req.Old.Container != workloadName("web", f.old.ID, 0) || req.New.Container != workloadName("web", f.new.ID, 0) || req.New.Network != networkName(f.env.ID) {
		t.Errorf("asked %+v and %+v", req.Old, req.New)
	}
	if a.asked.Load() != 1 {
		t.Errorf("visited %d times", a.asked.Load())
	}
	if log := f.log(t); !strings.Contains(log, "Opened 2 pages on both versions: the same\n") || !strings.Contains(log, "Deployment is live") {
		t.Errorf("log:\n%s", log)
	}
}

// A page that worked and does not any more: visitors keep the version they had, and everything a person needs
// is with the deployment.
func TestFirstVisitHolds(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	f.agent(t, "1", withPageCheck, []protocol.PageCount{f.opened("/checkout", 9)}, func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
		out, _ := same(req)
		out.Pages[1].After, out.Pages[1].Broken, out.Pages[1].Lines = 500, true, []string{"TypeError: total is undefined"}
		return out, nil
	})
	was, is := f.watch(t)
	const detail = "Not switched: /checkout answers 500 on the new version. Visitors still have the version before."
	if was.Status != StatusActive || is.Status != StatusFailed || is.StatusDetail != detail || is.FinishedAt == nil || is.LiveAt != nil {
		t.Fatalf("before %s, new %s: %s", was.Status, is.Status, is.StatusDetail)
	}
	if c := is.Check; c == nil || c.Result != checkHeld || !c.Pages[1].Broken || c.Pages[1].Before != 200 || c.Pages[1].After != 500 || !slices.Equal(c.Pages[1].Lines, []string{"TypeError: total is undefined"}) {
		t.Errorf("check %+v", c)
	}
	log := f.log(t)
	for _, want := range []string{"Opened 2 pages on both versions: /checkout answers 500, 200 before\n", "The app printed, while /checkout was opened:\n  │ TypeError: total is undefined\n", "✖ " + detail} {
		if !strings.Contains(log, want) {
			t.Errorf("the log lacks %q:\n%s", want, log)
		}
	}

	// Its image stays for Deploy Anyway, however long that takes somebody.
	ctx := t.Context()
	f.exec(t, `UPDATE deployments SET image='servera/x:held', created_at=now() - interval '9 days', finished_at=now() - interval '9 days' WHERE id=$1`, f.new.ID)
	f.exec(t, `UPDATE deployments SET created_at=now() - interval '10 days' WHERE id=$1`, f.old.ID)
	var kept bool
	if err := f.s.store.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM (`+imageGCKeepSQL+`) k WHERE k.image='servera/x:held')`, 86400.0, inUseStatuses()).Scan(&kept); err != nil || !kept {
		t.Errorf("the image of the version held back is removed (%v)", err)
	}
}

func TestFirstVisitFindsSecrets(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		leak   protocol.Leak
		status DeploymentStatus
		says   string
	}{
		"new":           {protocol.Leak{Name: "STRIPE_SECRET_KEY", Path: "/app.js"}, StatusFailed, "✖ Not switched: STRIPE_SECRET_KEY can be read in /app.js. Visitors still have the version before."},
		"there before":  {protocol.Leak{Name: "STRIPE_SECRET_KEY", Path: "/app.js", Before: true}, StatusActive, "warning: STRIPE_SECRET_KEY can be read in /app.js, on the version before too."},
		"the code":      {protocol.Leak{Name: ".git", Path: "/.git/config", Before: true}, StatusActive, "warning: the source code can be read in /.git, on the version before too"},
		"the code, new": {protocol.Leak{Name: ".git", Path: "/.git/config"}, StatusFailed, "✖ Not switched: the source code can be read in /.git. Visitors"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newVisitFixture(t)
			f.agent(t, "1", withPageCheck, nil, func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
				out, _ := same(req)
				out.Leaks = []protocol.Leak{c.leak}
				return out, nil
			})
			_, is := f.watch(t)
			if is.Status != c.status || is.Check == nil || len(is.Check.Leaks) != 1 || is.Check.Leaks[0].Before != c.leak.Before {
				t.Errorf("%s (%s), check %+v", is.Status, is.StatusDetail, is.Check)
			}
			if log := f.log(t); !strings.Contains(log, c.says) {
				t.Errorf("the log lacks %q:\n%s", c.says, log)
			}
		})
	}
}

// The sentence of a deployment counts more than two secrets; its log names every one.
func TestFirstVisitNamesEverySecret(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	f.agent(t, "1", withPageCheck, nil, func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
		out, _ := same(req)
		out.Leaks = []protocol.Leak{{Name: "A_KEY", Path: "/app.js"}, {Name: "B_KEY", Path: "/app.js"}, {Name: "C_KEY", Path: "/.env"}}
		return out, nil
	})
	_, is := f.watch(t)
	if want := "Not switched: A_KEY can be read in /app.js, and 2 other secrets can be read too. Visitors still have the version before."; is.StatusDetail != want {
		t.Errorf("detail %q", is.StatusDetail)
	}
	if log := f.log(t); !strings.Contains(log, "\nA_KEY can be read in /app.js\nB_KEY can be read in /app.js\nC_KEY can be read in /.env\n") {
		t.Errorf("log:\n%s", log)
	}
}

// A check that cannot be made never holds a deploy, and says that it was not made.
func TestFirstVisitThatCannotBeMade(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		features []string
		answer   func(protocol.CheckPagesRequest) (protocol.CheckPagesResult, error)
		why      string
	}{
		"an older agent": {nil, same, "The server home runs an older Servera: upgrade it to have deploys checked there."},
		"an error of ours": {withPageCheck, func(protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
			return protocol.CheckPagesResult{}, errors.New("the version before: its container is not running")
		}, "Servera could not open them."},
		"nothing to compare with": {withPageCheck, func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
			out, _ := same(req)
			out.Pages[0].Before, out.Pages[0].After, out.Pages[0].Note = 0, 0, "Does not work on the version before either."
			return out, nil
		}, "The version before did not answer."},
	} {
		t.Run(name, func(t *testing.T) {
			f := newVisitFixture(t)
			f.agent(t, "1", c.features, nil, c.answer)
			was, is := f.watch(t)
			if was.Status != StatusRemoved || is.Status != StatusActive || is.Check == nil || is.Check.Result != checkSkipped || is.Check.Why != c.why {
				t.Errorf("before %s, new %s, check %+v", was.Status, is.Status, is.Check)
			}
			if log := f.log(t); !strings.Contains(log, "Pages not checked. "+c.why+"\n") {
				t.Errorf("log:\n%s", log)
			}
		})
	}
}

// Where there is nothing to compare nothing happens, and nothing is said.
func TestFirstVisitDoesNotApply(t *testing.T) {
	t.Parallel()
	for name, prepare := range map[string]func(*testing.T, *visitFixture){
		"turned off": func(t *testing.T, f *visitFixture) {
			f.exec(t, `UPDATE deployments SET config=jsonb_set(config, '{deploy,pageCheck}', 'false') WHERE id=$1`, f.new.ID)
		},
		"a first deployment": func(t *testing.T, f *visitFixture) {
			f.exec(t, `UPDATE deployments SET status='removed' WHERE id=$1`, f.old.ID)
		},
		"the version before crashed": func(t *testing.T, f *visitFixture) {
			f.s.hub.mu.Lock()
			for node, st := range f.s.hub.status {
				st.Workloads = slices.Clone(st.Workloads) // a report is read without the lock and never changed
				for i := range st.Workloads {
					if st.Workloads[i].DeploymentID == f.old.ID.String() {
						st.Workloads[i].State = protocol.StateExited
					}
				}
				f.s.hub.status[node] = st
			}
			f.s.hub.mu.Unlock()
		},
		"a volume": func(t *testing.T, f *visitFixture) {
			if _, err := f.s.store.CreateVolume(t.Context(), f.project.ID, f.env.ID, f.service.ID, "data", "/data"); err != nil {
				t.Fatal(err)
			}
		},
		"no address": func(t *testing.T, f *visitFixture) { f.exec(t, `DELETE FROM domains`) },
		"a function": func(t *testing.T, f *visitFixture) {
			f.exec(t, `UPDATE deployments SET config=jsonb_set(config, '{source,type}', '"code"') WHERE id=$1`, f.new.ID)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newVisitFixture(t)
			a := f.agent(t, "1", withPageCheck, nil, func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
				out, _ := same(req)
				out.Pages[0].After, out.Pages[0].Broken = 500, true
				return out, nil
			})
			prepare(t, f)
			_, is := f.watch(t)
			if req := a.last.Load(); is.Status != StatusActive || is.Check != nil || req != nil && req.Old != nil { // looked at alone once it is live
				t.Errorf("%s (%s), check %+v, asked %+v", is.Status, is.StatusDetail, is.Check, req)
			}
			if log := f.log(t); strings.Contains(log, "Opened") || strings.Contains(log, "checked") {
				t.Errorf("log:\n%s", log)
			}
		})
	}
}

// What a database cannot keep is no reason to look again and again: the version is held without it.
func TestFirstVisitHoldsWhateverIsPrinted(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	a := f.agent(t, "1", withPageCheck, nil, func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
		out, _ := same(req)
		out.Pages[0].After, out.Pages[0].Broken, out.Pages[0].Lines = 500, true, []string{"zero \x00 byte"}
		return out, nil
	})
	if was, is := f.watch(t); was.Status != StatusActive || is.Status != StatusFailed || is.Check == nil || is.Check.Result != checkHeld || a.asked.Load() != 1 {
		t.Errorf("before %s, new %s (%s), visited %d times", was.Status, is.Status, is.StatusDetail, a.asked.Load())
	}
}

// A site pushed together with the API it needs: the site is looked at again once the API has ended. Two
// that wait for each other do not wait for ever. What the first look found counts when there is no second.
func TestFirstVisitWaitsForOthers(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		ends    DeploymentStatus // how the other one ends; "" when it waits itself
		status  DeploymentStatus
		visited int32
		fails   bool // the second look
	}{
		"it goes live":          {StatusActive, StatusActive, 2, false},
		"it does not help":      {StatusFailed, StatusFailed, 2, false},
		"it waits for this one": {"", StatusFailed, 1, false},
		"it waits for somebody": {StatusWaiting, StatusFailed, 1, false},
		"nobody can look again": {StatusActive, StatusFailed, 2, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newVisitFixture(t)
			ctx := t.Context()
			api, err := f.s.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "api", Kind: "app", Config: f.new.Config})
			if err != nil {
				t.Fatal(err)
			}
			other := Deployment{ServiceID: api.ID, EnvironmentID: f.env.ID, NodeID: &f.node.ID, Trigger: "manual", Config: f.new.Config}
			if err := f.s.store.CreateDeployment(ctx, &other); err != nil {
				t.Fatal(err)
			}
			switch c.ends {
			case "":
				f.s.deployer.waiting[other.ID] = true
			case StatusWaiting:
				f.exec(t, `UPDATE deployments SET status='waiting' WHERE id=$1`, other.ID)
			}
			var live atomic.Bool
			a := f.agent(t, "1", withPageCheck, nil, func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
				out, _ := same(req)
				if !live.Load() {
					out.Pages[0].After, out.Pages[0].Broken = 502, true
				} else if c.fails {
					return out, errors.New("the version before: its container is not running")
				}
				return out, nil
			})
			if c.visited == 2 {
				go func() {
					for !strings.Contains(f.log(t), "Waiting for api") {
						time.Sleep(20 * time.Millisecond)
					}
					live.Store(c.ends == StatusActive)
					f.exec(t, `UPDATE deployments SET status=$2 WHERE id=$1`, other.ID, c.ends)
				}()
			}
			_, is := f.watch(t)
			if is.Status != c.status || a.asked.Load() != c.visited {
				t.Errorf("%s (%s), visited %d times", is.Status, is.StatusDetail, a.asked.Load())
			}
			if held := is.Status == StatusFailed; is.Check == nil || (is.Check.Result == checkHeld) != held || held && !is.Check.Pages[0].Broken {
				t.Errorf("check %+v", is.Check)
			}
			if log := f.log(t); strings.Contains(log, "/ answers 502 on the new version. Waiting for api, then looking again\n") != (c.visited == 2) {
				t.Errorf("log:\n%s", log)
			}
		})
	}
}

// The agent restarts while it looks, and the next one too: the third is asked again, and a broken page is
// still found.
func TestFirstVisitAgentRestarts(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	broken := func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
		out, _ := same(req)
		out.Pages[0].After, out.Pages[0].Broken = 0, true
		return out, nil
	}
	cutOff := func(boot string) (asked chan struct{}, a *visitAgent) {
		asked = make(chan struct{})
		return asked, f.agent(t, boot, withPageCheck, nil, func(protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
			close(asked)
			return protocol.CheckPagesResult{}, errNoAnswer
		})
	}
	asked, a := cutOff("1")
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-asked
		_ = a.conn.Close("the agent restarts")
		time.Sleep(300 * time.Millisecond)
		asked, a = cutOff("2")
		<-asked
		_ = a.conn.Close("the agent restarts")
		time.Sleep(300 * time.Millisecond)
		f.agent(t, "3", withPageCheck, nil, broken)
	}()
	was, is := f.watch(t)
	<-done
	if was.Status != StatusActive || is.Status != StatusFailed || is.StatusDetail != "Not switched: / answers nothing on the new version. Visitors still have the version before." {
		t.Errorf("before %s, new %s: %s", was.Status, is.Status, is.StatusDetail)
	}
	if log := f.log(t); strings.Count(log, "Lost the connection to its server. Waiting for it, then opening the pages\n") != 1 {
		t.Errorf("log:\n%s", log)
	}
}

// A server that goes down ends the containers too, and its agent may still say that they do not run. That is
// no answer: it is asked again when it is back.
func TestFirstVisitWhileTheServerGoesDown(t *testing.T) {
	t.Parallel()
	nothing := func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
		out, _ := same(req)
		out.Pages[0].Before, out.Pages[0].After = 0, 0
		return out, nil
	}
	broken := func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
		out, _ := same(req)
		out.Pages[0].After, out.Pages[0].Broken = 500, true
		return out, nil
	}
	for name, last := range map[string]func(protocol.CheckPagesRequest) (protocol.CheckPagesResult, error){
		"the version before says nothing": nothing,
		"a container is gone": func(protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
			return protocol.CheckPagesResult{}, errors.New("the version before: its container is not running")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newVisitFixture(t)
			asked, back := make(chan struct{}), make(chan struct{})
			a := f.agent(t, "1", withPageCheck, nil, func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
				defer close(asked)
				return last(req)
			})
			go func() {
				defer close(back)
				<-asked
				time.Sleep(200 * time.Millisecond)
				_ = a.conn.Close("the server goes down")
				time.Sleep(300 * time.Millisecond)
				f.agent(t, "2", withPageCheck, nil, broken)
			}()
			was, is := f.watch(t)
			<-back
			if was.Status != StatusActive || is.Status != StatusFailed || is.Check == nil || is.Check.Result != checkHeld {
				t.Errorf("before %s, new %s, check %+v\n%s", was.Status, is.Status, is.Check, f.log(t))
			}
		})
	}

	t.Run("the server of the version before", func(t *testing.T) {
		t.Parallel()
		f := newVisitFixture(t)
		hub, other := f.s.hub, uuid.New()
		connect := func() {
			hub.mu.Lock()
			defer hub.mu.Unlock()
			hub.agents[other] = &agentConn{connected: time.Now()}
		}
		var again atomic.Bool
		f.agent(t, "1", withPageCheck, nil, func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
			if again.Swap(true) {
				return broken(req)
			}
			hub.mu.Lock()
			delete(hub.agents, other)
			hub.disconnectedAt[other] = time.Now()
			hub.mu.Unlock()
			time.AfterFunc(500*time.Millisecond, connect)
			return nothing(req)
		})
		hub.mu.Lock()
		st := hub.status[f.node.ID]
		of := func(d Deployment) (ws []protocol.WorkloadStatus) {
			for _, w := range st.Workloads {
				if w.DeploymentID == d.ID.String() {
					ws = append(ws, w)
				}
			}
			return ws
		}
		hub.status[other] = protocol.NodeStatus{Workloads: of(f.old)}
		hub.accepted[other] = map[string]bool{f.old.ID.String(): true}
		st.Workloads = of(f.new)
		hub.status[f.node.ID] = st
		hub.mu.Unlock()
		connect()
		if was, is := f.watch(t); was.Status != StatusActive || is.Status != StatusFailed {
			t.Errorf("before %s, new %s, check %+v\n%s", was.Status, is.Status, is.Check, f.log(t))
		}
	})
}

// It may wait for its server for days: neither a moment without the database nor a restart of Servera is the
// end of that, and none of them lets it go live.
func TestFirstVisitWaitsThroughTrouble(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	ctx, stop := context.WithCancel(t.Context())
	a := f.agent(t, "1", withPageCheck, nil, same)
	_ = a.conn.Close("the server is rebooted")
	for f.s.hub.Online(f.node.ID) {
		time.Sleep(10 * time.Millisecond)
	}
	go func() {
		defer stop()
		for !strings.Contains(f.log(t), "Lost the connection to its server") {
			time.Sleep(20 * time.Millisecond)
		}
		for _, table := range []string{"domains", "deployments"} { // one that the visit needs, and one that everything needs
			f.exec(t, `ALTER TABLE `+table+` RENAME TO away`)
			time.Sleep(4 * time.Second)
			f.exec(t, `ALTER TABLE away RENAME TO `+table)
		}
		time.Sleep(time.Second)
		if ctx.Err() != nil {
			t.Error("nobody waits any more")
		}
	}()
	f.s.deployer.watch(ctx, f.new)
	stop()
	_, is := f.both(t)
	if is.Status != StatusDeploying || is.StatusDetail != "Waiting for its server" || is.Check != nil {
		t.Fatalf("%s (%s), check %+v\n%s", is.Status, is.StatusDetail, is.Check, f.log(t))
	}

	f.new, f.s.hub = is, newHub(f.s) // the next Servera
	hub := httptest.NewServer(http.HandlerFunc(f.s.hub.handleConnect))
	t.Cleanup(hub.Close)
	secret, _, _ := strings.Cut(f.url, " ")
	f.url = secret + " ws" + strings.TrimPrefix(hub.URL, "http")
	f.agent(t, "2", withPageCheck, nil, func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
		if _, is := f.both(t); is.StatusDetail != "" {
			t.Errorf("%q while the pages are opened", is.StatusDetail)
		}
		out, _ := same(req)
		out.Pages[0].After, out.Pages[0].Broken = 500, true
		return out, nil
	})
	if was, is := f.watch(t); was.Status != StatusActive || is.Status != StatusFailed {
		t.Errorf("before %s, new %s", was.Status, is.Status)
	}
}

// When nobody can look, however often it is tried, the version goes live in the end; but not while its
// server is away, however long that takes: it would come back with a version nobody has looked at.
func TestFirstVisitHasPatience(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	ctx := t.Context()
	a := f.agent(t, "1", withPageCheck, nil, func(protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
		return protocol.CheckPagesResult{}, errors.New(protocol.AgentRestarted)
	})
	var fresh firstVisit
	if on := f.s.deployer.visit(ctx, f.new, &fresh); !on || fresh.over {
		t.Fatalf("one cut-off was the end of it: %v, %+v", on, fresh)
	}

	_ = a.conn.Close("the server is rebooted")
	for f.s.hub.Online(f.node.ID) {
		time.Sleep(10 * time.Millisecond)
	}
	worn := firstVisit{lost: visitPatience}
	for range 2 {
		if on := f.s.deployer.visit(ctx, f.new, &worn); !on || worn.over {
			t.Fatalf("not waited for its server: %v, %+v", on, worn)
		}
	}
	if _, is := f.both(t); is.Status != StatusDeploying || is.StatusDetail != "Waiting for its server" || is.Check != nil {
		t.Errorf("%s (%s), check %+v", is.Status, is.StatusDetail, is.Check)
	}

	f.agent(t, "2", withPageCheck, nil, func(protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
		return protocol.CheckPagesResult{}, errors.New(protocol.AgentRestarted)
	})
	if on := f.s.deployer.visit(ctx, f.new, &worn); !on || !worn.over {
		t.Fatalf("still tried: %v, %+v", on, worn)
	}
	if _, is := f.both(t); is.StatusDetail != "" || is.Check == nil || is.Check.Result != checkSkipped || is.Check.Why != "The server did not stay connected." {
		t.Errorf("%q, check %+v", is.StatusDetail, is.Check)
	}

	// Nor is a server asked for ever that every visit takes down, for longer than anybody waits after it.
	if worn = (firstVisit{cuts: visitCuts}); !f.s.deployer.visit(ctx, f.new, &worn) || !worn.over {
		t.Errorf("still tried: %+v", worn)
	}
}

// A lost server's services run elsewhere (ADR 0031) also when a new version waits there to be looked at, and
// when one on its way elsewhere came to nothing; not beside one whose server is away for a moment.
func TestRecoveryBesideANewerDeployment(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	ctx := t.Context()
	f.s.cfg.NodeLostAfter = 3 * time.Minute
	other, err := f.s.store.CreateNode(ctx, "other", []byte("other"), true)
	if err != nil {
		t.Fatal(err)
	}
	away := func(node uuid.UUID, since time.Duration) {
		f.s.hub.mu.Lock()
		defer f.s.hub.mu.Unlock()
		delete(f.s.hub.agents, node)
		f.s.hub.disconnectedAt[node] = time.Now().Add(-since)
	}
	recovered := func(rc *recovery) (n int) {
		t.Helper()
		f.s.recoverNode(ctx, rc, f.node)
		if err := f.s.store.db.QueryRow(ctx, `WITH gone AS (DELETE FROM deployments WHERE trigger='recover' RETURNING 1) SELECT count(*) FROM gone`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	fresh := func() *recovery {
		return &recovery{tried: map[uuid.UUID]map[[2]uuid.UUID]bool{}, report: map[uuid.UUID]*lostReport{}}
	}
	f.s.hub.started = time.Now().Add(-time.Hour)
	away(f.node.ID, time.Hour)
	third, err := f.s.store.CreateNode(ctx, "third", []byte("third"), true)
	if err != nil {
		t.Fatal(err)
	}
	answeringAgent(t, f.s.hub, third.ID, nil, func(string) (any, error) { return nil, nil })

	if n := recovered(fresh()); n != 1 {
		t.Errorf("beside one that waits for the lost server: recovered %d times", n)
	}
	f.exec(t, `UPDATE deployments SET node_id=$2 WHERE id=$1`, f.new.ID, other.ID)
	away(other.ID, time.Second)
	rc := fresh()
	if n := recovered(rc); n != 0 {
		t.Errorf("beside one whose server is away for a moment: recovered %d times", n)
	}
	f.exec(t, `UPDATE deployments SET status='failed' WHERE id=$1`, f.new.ID)
	if n := recovered(rc); n != 1 {
		t.Errorf("after that one failed: recovered %d times", n)
	}
	if n := recovered(rc); n != 0 {
		t.Errorf("recovered again")
	}
}

// A server that loses its power closes no connection. That is not a visit that took too long: it is made
// again when the server is back. One that is there and does not answer is not asked twice.
func TestFirstVisitWithoutAnAnswer(t *testing.T) {
	t.Parallel()
	for name, mute := range map[string]bool{"its server is silent": true, "it takes too long": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newVisitFixture(t)
			asked, back := make(chan struct{}), make(chan struct{})
			a := f.agent(t, "1", withPageCheck, nil, func(protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
				close(asked)
				return protocol.CheckPagesResult{}, errNoAnswer
			})
			go func() {
				defer close(back)
				<-asked
				if !mute {
					return
				}
				const late = 20 * time.Second // when the visit's time is up, the hub still counts it as connected
				time.Sleep(late)
				a.mute.Store(true)
				time.Sleep(visitLimit - late + time.Second)
				f.agent(t, "2", withPageCheck, nil, func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
					out, _ := same(req)
					out.Pages[0].After, out.Pages[0].Broken = 500, true
					return out, nil
				})
			}()
			was, is := f.watch(t)
			<-back
			if mute && (was.Status != StatusActive || is.Status != StatusFailed || is.Check.Result != checkHeld) ||
				!mute && (is.Status != StatusActive || is.Check.Why != "It took longer than 30 seconds.") {
				t.Errorf("before %s, new %s, check %+v\n%s", was.Status, is.Status, is.Check, f.log(t))
			}
		})
	}
}

// An agent that has just started calls every container "starting" until it has seen it answer. When the
// new version's is the first, the one before still serves: the visit waits for it. One that is really
// down is not waited for, so that whatever repairs it is live at once.
func TestFirstVisitWaitsForTheVersionBefore(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		state     string
		connected time.Duration // how long the agent has been there; 0 when it is away
		gone      time.Duration
		held      bool
	}{
		"the agent has just started":     {protocol.StateStarting, time.Second, 0, true},
		"its server was rebooted":        {protocol.StateStarting, 2 * time.Minute, 0, true},
		"it went away a moment ago":      {protocol.StateHealthy, 0, time.Second, true},
		"it has been starting for hours": {protocol.StateStarting, time.Hour, 0, false},
		"its server is gone for hours":   {protocol.StateHealthy, 0, time.Hour, false},
		"it does not come back":          {protocol.StateHealthy, 0, time.Minute - 2*time.Second, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newVisitFixture(t)
			f.agent(t, "1", withPageCheck, nil, func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
				out, _ := same(req)
				out.Pages[0].After, out.Pages[0].Broken = 500, true
				return out, nil
			})
			// The version before runs on a server of its own, whose agent the test speaks for.
			hub, other := f.s.hub, uuid.New()
			f.exec(t, `UPDATE deployments SET node_id=NULL WHERE id=$1`, f.old.ID)
			report := func(state string, agent *agentConn) {
				hub.mu.Lock()
				defer hub.mu.Unlock()
				for node, st := range hub.status {
					if node != other {
						st.Workloads = slices.DeleteFunc(slices.Clone(st.Workloads), func(w protocol.WorkloadStatus) bool { return w.DeploymentID == f.old.ID.String() })
						hub.status[node] = st
					}
				}
				hub.status[other] = protocol.NodeStatus{Workloads: []protocol.WorkloadStatus{{Name: "old", DeploymentID: f.old.ID.String(), State: state, IP: "10.9.0.2"}}}
				hub.accepted[other] = map[string]bool{f.old.ID.String(): true}
				if delete(hub.agents, other); agent != nil {
					hub.agents[other] = agent
				}
			}
			hub.mu.Lock()
			hub.started, hub.disconnectedAt[other] = time.Now().Add(-time.Hour), time.Now().Add(-c.gone)
			hub.mu.Unlock()
			var agent *agentConn
			if c.connected > 0 {
				agent = &agentConn{connected: time.Now().Add(-c.connected)}
			}
			report(c.state, agent)
			go func() {
				time.Sleep(1500 * time.Millisecond)
				if c.held {
					report(protocol.StateHealthy, &agentConn{connected: time.Now()})
				}
			}()
			start := time.Now()
			_, is := f.watch(t)
			if want := map[bool]DeploymentStatus{true: StatusFailed, false: StatusActive}[c.held]; is.Status != want {
				t.Errorf("%s (%s) after %s, check %+v\n%s", is.Status, is.StatusDetail, time.Since(start), is.Check, f.log(t))
			}
			if !c.held && is.Check != nil {
				t.Errorf("check %+v", is.Check)
			}
			if log := f.log(t); !c.held && strings.Contains(log, "Waiting for the version before") != strings.Contains(log, "Pages not checked. The version before did not answer.\n") {
				t.Errorf("log:\n%s", log)
			}
		})
	}
}

// Servera restarts while its agent looks: the deployment is neither held nor switched, and the next
// Servera makes the visit again.
func TestFirstVisitServeraRestarts(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	started := make(chan struct{}, 1)
	var broken atomic.Bool
	a := f.agent(t, "1", withPageCheck, nil, func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		if !broken.Load() {
			return protocol.CheckPagesResult{}, errNoAnswer
		}
		out, _ := same(req)
		out.Pages[0].After, out.Pages[0].Broken = 500, true
		return out, nil
	})
	ctx, stop := context.WithCancel(t.Context())
	go func() { <-started; stop() }()
	f.s.deployer.watch(ctx, f.new)
	if was, is := f.both(t); was.Status != StatusActive || is.Status != StatusDeploying || is.Check != nil {
		t.Fatalf("while it is away: before %s, new %s, check %+v", was.Status, is.Status, is.Check)
	}
	broken.Store(true)
	if was, is := f.watch(t); was.Status != StatusActive || is.Status != StatusFailed || a.asked.Load() != 2 {
		t.Errorf("before %s, new %s, visited %d times", was.Status, is.Status, a.asked.Load())
	}
}

// Cancelled, or overtaken by a newer one, while the pages are opened: that is its end, whatever they answer.
func TestFirstVisitOfACancelledDeployment(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	f.agent(t, "1", withPageCheck, nil, func(protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
		if err := f.s.store.SetDeploymentStatus(context.Background(), f.new.ID, StatusCancelled, "cancelled by user"); err != nil {
			t.Error(err)
		}
		return protocol.CheckPagesResult{}, errNoAnswer
	})
	was, is := f.watch(t)
	if was.Status != StatusActive || is.Status != StatusCancelled || is.StatusDetail != "cancelled by user" || is.Check != nil {
		t.Errorf("before %s, new %s (%s), check %+v", was.Status, is.Status, is.StatusDetail, is.Check)
	}
	if held, err := f.s.store.HoldDeployment(t.Context(), f.new.ID, "x", DeploymentCheck{}); held || err != nil {
		t.Errorf("a cancelled deployment was held back (%v)", err)
	}
}

// A pull request's preview goes live whatever the visit saw; the comment on it says what.
func TestFirstVisitOfAPreview(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	f.exec(t, `INSERT INTO previews (id, project_id, repo, number, environment_id, base_ref, head_ref, head_sha, state) VALUES ($1, $2, 'acme/shop', 7, $3, 'main', 'x', 'abcdef0', 'active')`,
		uuid.New(), f.project.ID, f.env.ID)
	f.agent(t, "1", withPageCheck, []protocol.PageCount{f.opened("/a_b_c", 9)}, func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
		out, _ := same(req)
		out.Pages[1].After, out.Pages[1].Broken = 500, true
		return out, nil
	})
	_, is := f.watch(t)
	if is.Status != StatusActive || is.Check == nil || is.Check.Result != checkBroken {
		t.Fatalf("%s, check %+v", is.Status, is.Check)
	}
	if log := f.log(t); !strings.Contains(log, "/a_b_c answers 500 on the new version. A preview goes live all the same.") {
		t.Errorf("log:\n%s", log)
	}
	body := f.s.previewCommentBody(t.Context(), f.project, &Preview{EnvironmentID: &f.env.ID, Number: 7, HeadRef: "x", HeadSHA: "abcdef0"}, "pull request")
	if !strings.Contains(body, "\n**web**: /a\\_b\\_c answers 500 on the new version.\n") {
		t.Errorf("comment:\n%s", body)
	}
}

// A secret is held back in a preview too, whose address is as public as any; and the pull request, which
// anybody may read, does not say where it stands.
func TestFirstVisitOfAPreviewWithASecret(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	f.exec(t, `INSERT INTO previews (id, project_id, repo, number, environment_id, base_ref, head_ref, head_sha, state) VALUES ($1, $2, 'acme/shop', 7, $3, 'main', 'x', 'abcdef0', 'active')`,
		uuid.New(), f.project.ID, f.env.ID)
	f.agent(t, "1", withPageCheck, nil, func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
		out, _ := same(req)
		out.Leaks = []protocol.Leak{{Name: "STRIPE_SECRET_KEY", Path: "/app.js"}}
		return out, nil
	})
	if _, is := f.watch(t); is.Status != StatusFailed || !strings.Contains(is.StatusDetail, "STRIPE_SECRET_KEY can be read in /app.js") {
		t.Fatalf("%s (%s)", is.Status, is.StatusDetail)
	}
	f.exec(t, `UPDATE deployments SET status='removed' WHERE id=$1`, f.old.ID)
	body := f.s.previewCommentBody(t.Context(), f.project, &Preview{EnvironmentID: &f.env.ID, Number: 7, HeadRef: "x", HeadSHA: "abcdef0"}, "pull request")
	if strings.Contains(body, "STRIPE") || strings.Contains(body, "app.js") || !strings.Contains(body, "**web**: a secret can be read by everybody.") {
		t.Errorf("comment:\n%s", body)
	}
}

// Putting a version back that was live is not looked at: it differs on purpose, and somebody may be in a hurry.
// One that never was is looked at like any other.
func TestFirstVisitOfARollback(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	f.exec(t, `UPDATE deployments SET live_at=now(), page_check='{"result":"passed","pages":[],"leaks":[{"name":"A_KEY","path":"/.env"}],"at":"2026-12-22T10:00:00Z"}' WHERE id=$1`, f.old.ID)
	back := func(id uuid.UUID) (d Deployment) {
		t.Helper()
		code, body := f.call(t, http.MethodPost, "/deployments/"+id.String()+"/redeploy?rollback=true", nil)
		if err := json.Unmarshal([]byte(body), &d); code != http.StatusCreated || err != nil {
			t.Fatalf("%d %s", code, body)
		}
		return d
	}
	if d := back(f.new.ID); d.Check != nil {
		t.Errorf("one that never was live: %+v", d.Check)
	}
	d := back(f.old.ID)
	if d.Check == nil || d.Check.Why != putBackWhy || len(d.Check.Leaks) != 1 {
		t.Fatalf("one that was: %+v", d.Check)
	}
	f.exec(t, `UPDATE deployments SET status='deploying', node_id=$2 WHERE id=$1`, d.ID, f.node.ID)
	f.new, _ = f.s.store.GetDeployment(t.Context(), d.ID)
	a := f.agent(t, "1", withPageCheck, nil, same)
	if _, is := f.watch(t); is.Status != StatusActive || a.asked.Load() != 0 || strings.Contains(f.log(t), "heck") {
		t.Errorf("%s, visited %d times:\n%s", is.Status, a.asked.Load(), f.log(t))
	}
}

// Deploy Anyway: the image and settings that were held back, without the check, and it is written down who
// wanted that.
func TestDeployAnyway(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	ctx := t.Context()
	image := "servera/" + f.service.ID.String() + ":" + f.new.ID.String()
	f.exec(t, `UPDATE deployments SET image=$2, status='failed', config=jsonb_set(config, '{deploy,startCommand}', '"held"'),
		source='{"commit":"0123456789abcdef0123456789abcdef01234567"}' WHERE id=$1`, f.new.ID, image)
	path := "/deployments/" + f.new.ID.String() + "/redeploy?unchecked=true"
	code, body := f.call(t, http.MethodPost, path, nil)
	var d Deployment
	if err := json.Unmarshal([]byte(body), &d); code != http.StatusCreated || err != nil {
		t.Fatalf("%d %s", code, body)
	}
	if d.Check == nil || d.Check.Result != checkSkipped || d.Check.Why != uncheckedWhy || d.Source.ReuseOf != f.new.ID.String() ||
		d.Config.Deploy.StartCommand != "held" || d.Trigger != "redeploy" {
		t.Errorf("answer %+v", d)
	}
	saved, err := f.s.store.GetDeployment(ctx, d.ID)
	if err != nil || saved.Check == nil || saved.Check.Why != uncheckedWhy {
		t.Errorf("saved %+v %v", saved.Check, err)
	}
	var data string
	if err := f.s.store.db.QueryRow(ctx, `SELECT data::text FROM audit_log WHERE action='deployment.redeploy' AND target_id=$1`, d.ID).Scan(&data); err != nil ||
		!strings.Contains(data, `"unchecked": true`) || !strings.Contains(data, f.new.ID.String()) {
		t.Errorf("activity log %s %v", data, err)
	}

	// It goes live although the page is still broken: nobody is asked.
	f.exec(t, `UPDATE deployments SET status='deploying', node_id=$2 WHERE id=$1`, d.ID, f.node.ID)
	f.new, _ = f.s.store.GetDeployment(ctx, d.ID)
	a := f.agent(t, "1", withPageCheck, nil, func(req protocol.CheckPagesRequest) (protocol.CheckPagesResult, error) {
		out, _ := same(req)
		out.Pages[0].Broken = true
		return out, nil
	})
	if was, is := f.watch(t); was.Status != StatusRemoved || is.Status != StatusActive || a.asked.Load() != 0 {
		t.Errorf("before %s, new %s, visited %d times", was.Status, is.Status, a.asked.Load())
	}
	if log := f.log(t); !strings.Contains(log, uncheckedWhy) {
		t.Errorf("log:\n%s", log)
	}

	// The one held back is history now: deploying it anyway would take visitors back without a look.
	if code, body := f.call(t, http.MethodPost, path, nil); code != http.StatusConflict {
		t.Errorf("an old one: %d %s", code, body)
	}
	if code, body := f.call(t, http.MethodPost, path+"&rollback=true", nil); code != http.StatusCreated {
		t.Errorf("rolling back to it on purpose: %d %s", code, body)
	}
}

// Two pushes at once: the one that knows less does not win by being the slower one.
func TestAnOlderStateIsNotSentAfterANewerOne(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	f.exec(t, `UPDATE deployments SET image='shop:1'`)
	a := f.agent(t, "1", nil, nil, same)
	ctx := t.Context()
	runs := func() int {
		n := 0
		if ds := a.told.Load(); ds != nil {
			for _, w := range ds.Workloads {
				if w.DeploymentID == f.new.ID.String() {
					n++
				}
			}
		}
		return n
	}
	before, err := f.s.loadClusterSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE deployments SET status='cancelled' WHERE id=$1`, f.new.ID)
	f.s.hub.PushAll(ctx)
	f.s.hub.pushWithSnapshot(ctx, f.node.ID, before)
	for until := time.Now().Add(5 * time.Second); a.told.Load() == nil || runs() > 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatal("it was not told that the deployment is over")
		}
	}
	if time.Sleep(200 * time.Millisecond); runs() > 0 {
		t.Error("the older state was sent last")
	}
}

// "Live" is said once the address leads to the new version: whoever presses Open at that word sees it.
func TestLiveOnceItIsServed(t *testing.T) {
	t.Parallel()
	leadsTo := func(a *visitAgent, d Deployment) bool {
		ds := a.told.Load()
		return ds != nil && slices.ContainsFunc(ds.Routes, func(r protocol.Route) bool {
			return r.Host == visitDomain && len(r.Upstreams) == 1 && strings.HasPrefix(r.Upstreams[0], workloadName("web", d.ID, 0))
		})
	}
	start := func(t *testing.T) (*visitFixture, *visitAgent, chan struct{}) {
		f := newVisitFixture(t)
		f.exec(t, `UPDATE deployments SET image='shop:1'`)
		a := f.agent(t, "1", nil, nil, same)
		a.busy.Store(true)
		over := make(chan struct{})
		go func() { defer close(over); f.s.deployer.watch(t.Context(), f.new) }()
		for until := time.Now().Add(10 * time.Second); !leadsTo(a, f.new); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(until) {
				t.Fatal("no server was told to send visitors to the new version")
			}
		}
		return f, a, over
	}
	t.Run("in time", func(t *testing.T) {
		t.Parallel()
		f, a, over := start(t)
		time.Sleep(300 * time.Millisecond)
		if was, is := f.both(t); was.Status != StatusActive || is.Status != StatusDeploying || strings.Contains(f.log(t), "is live") {
			t.Errorf("before the server serves it: old %s, new %s", was.Status, is.Status)
		}
		a.busy.Store(false)
		a.did(a.told.Load().Revision)
		<-over
		if was, is := f.both(t); was.Status != StatusRemoved || is.Status != StatusActive {
			t.Errorf("served: old %s, new %s", was.Status, is.Status)
		}
		if !leadsTo(a, f.new) {
			t.Error("the address leads somewhere else once it is live")
		}
	})
	t.Run("a server that is busy", func(t *testing.T) {
		t.Parallel()
		f, _, over := start(t)
		select {
		case <-over:
		case <-time.After(switchLimit + 10*time.Second):
			t.Fatal("it waits for ever")
		}
		if _, is := f.both(t); is.Status != StatusActive {
			t.Errorf("new %s", is.Status)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		t.Parallel()
		f, a, over := start(t)
		if code, body := f.call(t, http.MethodPost, "/deployments/"+f.new.ID.String()+"/cancel", nil); code >= 300 {
			t.Fatalf("cancel: %d %s", code, body)
		}
		for until := time.Now().Add(5 * time.Second); !leadsTo(a, f.old); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(until) {
				t.Fatal("the address did not go back to the version before")
			}
		}
		<-over
		if was, is := f.both(t); was.Status != StatusActive || is.Status != StatusCancelled {
			t.Errorf("old %s, new %s", was.Status, is.Status)
		}
	})
}

// What got its end while it waited for the servers does not go live after all.
func TestAnEndIsKept(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	ctx := t.Context()
	f.exec(t, `UPDATE deployments SET status='cancelled' WHERE id=$1`, f.new.ID)
	if err := f.s.store.ActivateDeployment(ctx, f.new); !errors.Is(err, errOver) {
		t.Errorf("a cancelled one: %v", err)
	}
	if was, is := f.both(t); was.Status != StatusActive || is.Status != StatusCancelled {
		t.Errorf("cancelled: old %s, new %s", was.Status, is.Status)
	}
	f.exec(t, `UPDATE deployments SET status='deploying'`)
	if err := f.s.store.ActivateDeployment(ctx, f.old); !errors.Is(err, errSuperseded) {
		t.Errorf("an overtaken one: %v", err)
	}
	if was, is := f.both(t); was.Status != StatusCancelled || is.Status != StatusDeploying {
		t.Errorf("overtaken: old %s, new %s", was.Status, is.Status)
	}
}

func TestPublicVariables(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	path := "/services/" + f.service.ID.String() + "/public-variables"
	for _, c := range []struct {
		body any
		code int
		want string
	}{
		{map[string]any{"name": "MAPS_KEY"}, 200, `{"names":["MAPS_KEY"]}`},
		{map[string]any{"name": "MAPS_KEY"}, 200, `{"names":["MAPS_KEY"]}`}, // twice is once
		{map[string]any{"name": ".git", "public": true}, 200, `{"names":["MAPS_KEY",".git"]}`},
		{map[string]any{"name": ".git", "public": false}, 200, `{"names":["MAPS_KEY"]}`},
		{map[string]any{"name": "not a name"}, 422, ""},
		{map[string]any{}, 422, ""},
	} {
		code, body := f.call(t, http.MethodPost, path, c.body)
		if code != c.code || c.want != "" && strings.TrimSpace(body) != c.want {
			t.Errorf("%v: %d %s", c.body, code, body)
		}
	}
	if _, body := f.call(t, http.MethodGet, "/services/"+f.service.ID.String()+"/variables?environment="+f.env.ID.String(), nil); !strings.Contains(body, `"public":["MAPS_KEY"]`) {
		t.Errorf("variables: %s", body)
	}
	a := f.agent(t, "1", withPageCheck, nil, same)
	f.watch(t)
	if req := a.last.Load(); req == nil || !slices.Equal(req.PublicNames, []string{"MAPS_KEY"}) {
		t.Errorf("asked %+v", req)
	}
}

// Sealed variables and those that hold a database's password are secret whatever they look like.
func TestSecretNames(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	ctx := t.Context()
	db, err := f.s.store.CreateService(ctx, NewService{ProjectID: f.project.ID, Name: "Postgres", Kind: "database", Template: "postgres",
		Variables: map[string]string{"POSTGRES_PASSWORD": "tr0ub4dor-and-3", "DATABASE_URL": "postgres://app:${{POSTGRES_PASSWORD}}@db/app"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.store.UpsertVariablesSealing(ctx, f.project.ID, f.env.ID, &f.service.ID, map[string]string{
		"DATABASE_URL": "${{" + db.Slug + ".DATABASE_URL}}", "SEALED": "Zx81-spectrum", "VIA": "x-${{SEALED}}", "PLAIN": "hello world"}, nil, []string{"SEALED"}); err != nil {
		t.Fatal(err)
	}
	env, _, err := f.s.ResolvedEnv(ctx, f.project.ID, f.env.ID, f.service.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	names, err := f.s.secretNames(ctx, f.service, f.env.ID, env)
	if err != nil || !slices.Equal(names, []string{"DATABASE_URL", "SEALED", "VIA"}) {
		t.Errorf("%v %v", names, err)
	}
}

func TestSavedPages(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	ctx := t.Context()
	st := f.s.store
	now := time.Now()
	page := func(path string, opened int, ago time.Duration) protocol.PageCount {
		p := f.opened(path, opened)
		p.SeenAt = now.Add(-ago)
		return p
	}
	save := func(pages ...protocol.PageCount) {
		t.Helper()
		if err := st.SavePages(ctx, pages); err != nil {
			t.Fatal(err)
		}
	}
	saved := func() map[string]int {
		t.Helper()
		pages, err := st.ServicePages(ctx, f.service.ID, f.env.ID)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]int{}
		for _, p := range pages {
			out[p.Path] = p.Opened
		}
		return out
	}
	gone := page("/x", 5, 0)
	gone.ServiceID = uuid.NewString()
	save(page("/", 100, 24*time.Hour), page("/cart", 10, 24*time.Hour), page("/old", 500, 31*24*time.Hour), gone, page("/reset/4f9d1c7ab2e84d0f9c3b", 9, 0))
	if got := saved(); len(got) != 2 || got["/"] != 100 || got["/cart"] != 10 {
		t.Fatalf("saved %v", got)
	}
	// A day later the agent, restarted meanwhile, has counted less of one page and more of the other.
	save(page("/", 3, 0), page("/cart", 40, 0))
	if got := saved(); got["/"] != 37 || got["/cart"] != 40 {
		t.Errorf("merged %v", got)
	}
	many := []protocol.PageCount{}
	for i := range 80 {
		many = append(many, page("/p"+string(rune('a'+i%26))+string(rune('a'+i/26)), i+1, 0))
	}
	save(many...)
	if got := saved(); len(got) != pagesKept || got["/pbd"] != 80 || got["/paa"] != 0 {
		t.Errorf("%d kept: %v", len(got), got)
	}
	// What the agents count now and what was saved are one list. A busy test machine may take longer
	// to answer than a deployment waits.
	f.agent(t, "1", withPageCheck, []protocol.PageCount{page("/new", 90, 0), page("/pbd", 5, 0)}, same)
	f.exec(t, `DELETE FROM service_pages WHERE path='/new'`)
	var got map[string]int
	for deadline := time.Now().Add(30 * time.Second); got["/new"] == 0 && time.Now().Before(deadline); {
		opened, err := f.s.pagesOpened(ctx, f.service.ID, f.env.ID)
		if err != nil {
			t.Fatal(err)
		}
		got = map[string]int{}
		for _, p := range opened {
			got[p.Path] = p.Opened
		}
	}
	if got["/new"] != 90 || got["/pbd"] != 80 {
		t.Errorf("opened %v", got)
	}
	// And they outlive the agent, which may restart during the very visit they were asked for.
	if got := saved(); got["/new"] != 90 {
		t.Errorf("not saved when they were asked for: %v", got)
	}
}

// An app from before the check saves a service's settings without its switch: that does not turn it on.
func TestSavingSettingsKeepsPageCheckOff(t *testing.T) {
	t.Parallel()
	f := newVisitFixture(t)
	path := "/services/" + f.service.ID.String() + "/config?environment=" + f.env.ID.String()
	put := func(deploy map[string]any) string {
		t.Helper()
		code, body := f.call(t, http.MethodPut, path, map[string]any{"source": map[string]any{"type": "image", "image": "shop:1"},
			"build": map[string]any{}, "deploy": deploy, "networking": map[string]any{}, "backup": map[string]any{}})
		if code != http.StatusOK {
			t.Fatalf("%d %s", code, body)
		}
		return body
	}
	res := map[string]any{}
	if body := put(map[string]any{"resources": res}); strings.Contains(body, "pageCheck") {
		t.Errorf("not said, and on: %s", body)
	}
	if body := put(map[string]any{"resources": res, "pageCheck": false}); !strings.Contains(body, `"pageCheck":false`) {
		t.Errorf("turned off: %s", body)
	}
	if body := put(map[string]any{"resources": res, "replicas": 2}); !strings.Contains(body, `"pageCheck":false`) {
		t.Errorf("an older app's save turned it on: %s", body)
	}
	if body := put(map[string]any{"resources": res, "pageCheck": true}); strings.Contains(body, `"pageCheck":false`) {
		t.Errorf("turned on: %s", body)
	}
}
