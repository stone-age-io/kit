package natsx

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nats-io/jwt/v2"
	"github.com/nats-io/nats-server/v2/server"
	natstest "github.com/nats-io/nats-server/v2/test"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/nats-io/nats.go/micro"
	"github.com/nats-io/nkeys"

	"github.com/stone-age-io/kit/health"
)

// account is an operator-mode account with users signed by its key.
type account struct {
	t        *testing.T
	operator nkeys.KeyPair
	oc       *jwt.OperatorClaims
	kp       nkeys.KeyPair
	claims   *jwt.AccountClaims
}

func newAccount(t *testing.T) *account {
	okp, _ := nkeys.CreateOperator()
	opub, _ := okp.PublicKey()
	oc := jwt.NewOperatorClaims(opub)
	oc.Subject = opub
	akp, _ := nkeys.CreateAccount()
	apub, _ := akp.PublicKey()
	return &account{t: t, operator: okp, oc: oc, kp: akp, claims: jwt.NewAccountClaims(apub)}
}

// user returns a creds file for a new user, and the user's public key.
func (a *account) user() ([]byte, string) {
	ukp, _ := nkeys.CreateUser()
	upub, _ := ukp.PublicKey()
	seed, _ := ukp.Seed()
	ujwt, err := jwt.NewUserClaims(upub).Encode(a.kp)
	if err != nil {
		a.t.Fatal(err)
	}
	creds, err := jwt.FormatUserConfig(ujwt, seed)
	if err != nil {
		a.t.Fatal(err)
	}
	return creds, upub
}

// server starts a server on port that trusts the account as it is now.
func (a *account) server(port int) *server.Server {
	ajwt, err := a.claims.Encode(a.operator)
	if err != nil {
		a.t.Fatal(err)
	}
	r := &server.MemAccResolver{}
	if err := r.Store(a.claims.Subject, ajwt); err != nil {
		a.t.Fatal(err)
	}
	opts := natstest.DefaultTestOptions
	opts.Port = port
	opts.TrustedOperators = []*jwt.OperatorClaims{a.oc}
	opts.AccountResolver = r
	return natstest.RunServer(&opts)
}

// The Revoke flow of ADR 0007 §4: the server refuses the old key, the client
// keeps retrying through repeated auth errors, and it connects as soon as a
// new creds file is on disk.
func TestReconnectsWithNewCredsAfterRevoke(t *testing.T) {
	acc := newAccount(t)
	oldCreds, oldPub := acc.user()
	newCreds, newPub := acc.user()

	path := filepath.Join(t.TempDir(), "user.creds")
	if err := os.WriteFile(path, oldCreds, 0o600); err != nil {
		t.Fatal(err)
	}

	s := acc.server(-1)
	port := s.Addr().(*net.TCPAddr).Port
	nc, err := Connect(Options{URLs: []string{s.ClientURL()}, Creds: path, Name: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)

	// Revoke the old key, and restart the server so the client reconnects
	// with the old file.
	acc.claims.Revoke(oldPub)
	s.Shutdown()
	s = acc.server(port)
	t.Cleanup(s.Shutdown)

	// More than two refused attempts: without IgnoreAuthErrorAbort the
	// client would have given up by now. ReconnectWait is 2s.
	time.Sleep(5 * time.Second)
	if nc.IsClosed() {
		t.Fatal("client gave up after auth errors")
	}
	if nc.IsConnected() {
		t.Fatal("client connected with a revoked key")
	}

	if err := os.WriteFile(path, newCreds, 0o600); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for !nc.IsConnected() {
		if time.Now().After(deadline) {
			t.Fatal("did not reconnect with the new creds file")
		}
		time.Sleep(50 * time.Millisecond)
	}

	cz, err := s.Connz(&server.ConnzOptions{Username: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(cz.Conns) != 1 || cz.Conns[0].AuthorizedUser != newPub {
		t.Fatalf("want one connection as %s, got %+v", newPub, cz.Conns)
	}
}

func TestConnectNeedsAURL(t *testing.T) {
	if _, err := Connect(Options{}); err == nil {
		t.Fatal("connected with no URL")
	}
}

// plain starts a server with JetStream and no auth.
func plain(t *testing.T) *nats.Conn {
	t.Helper()
	opts := natstest.DefaultTestOptions
	opts.Port = -1
	opts.JetStream = true
	opts.StoreDir = t.TempDir()
	s := natstest.RunServer(&opts)
	t.Cleanup(s.Shutdown)
	nc, err := Connect(Options{URLs: []string{s.ClientURL()}, Name: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	return nc
}

func TestRegisterServiceCarriesTheThingCode(t *testing.T) {
	nc := plain(t)

	if _, err := RegisterService(nc, Service{Name: "kiosk"}); err == nil {
		t.Fatal("registered a service with no Thing code")
	}

	svc, err := RegisterService(nc, Service{
		Name:     "kiosk",
		Code:     "KI-9KD-4PX",
		Metadata: map[string]string{"code": "overridden", "site": "hq"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Stop() })

	msg, err := nc.Request("$SRV.INFO.kiosk", nil, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var info micro.Info
	if err := json.Unmarshal(msg.Data, &info); err != nil {
		t.Fatal(err)
	}
	if info.Metadata["code"] != "KI-9KD-4PX" {
		t.Errorf("metadata.code = %q, want the Thing code to win", info.Metadata["code"])
	}
	if info.Metadata["site"] != "hq" || info.Metadata["version"] == "" {
		t.Errorf("metadata = %v, want site kept and version set", info.Metadata)
	}
}

func TestPublishEvent(t *testing.T) {
	nc := plain(t)
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	stream, err := js.CreateStream(ctx, jetstream.StreamConfig{Name: "EVT", Subjects: []string{"app.*.evt.>"}})
	if err != nil {
		t.Fatal(err)
	}

	ev := map[string]any{"code": "K1", "ts": "2026-11-21T14:02:11Z"}
	if _, err := PublishEvent(ctx, js, "app.K1.evt.item.out", "line-1", ev); err != nil {
		t.Fatal(err)
	}
	ack, err := PublishEvent(ctx, js, "app.K1.evt.item.out", "line-1", ev)
	if err != nil {
		t.Fatal(err)
	}
	if !ack.Duplicate {
		t.Error("a second publish with the same id should be a duplicate")
	}
	info, err := stream.Info(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if info.State.Msgs != 1 {
		t.Errorf("stream holds %d messages, want 1", info.State.Msgs)
	}

	refused := map[string]struct {
		id string
		v  any
	}{
		"no id":         {"", ev},
		"not object":    {"x", []int{1}},
		"no ts":         {"x", map[string]any{"code": "K1"}},
		"ts as number":  {"x", map[string]any{"ts": 1700000000}},
		"ts not a time": {"x", map[string]any{"ts": "yesterday"}},
	}
	for name, tc := range refused {
		if _, err := PublishEvent(ctx, js, "app.K1.evt.item.out", tc.id, tc.v); err == nil {
			t.Errorf("%s: published an event that breaks ADR 0008 rule 3", name)
		}
	}
}

func TestReady(t *testing.T) {
	nc := plain(t)
	if res := Ready(func() *nats.Conn { return nc })(context.Background()); res.State != health.StateOK {
		t.Errorf("connected: state = %q, want ok", res.State)
	}
	if res := Ready(func() *nats.Conn { return nil })(context.Background()); res.State != health.StateFail {
		t.Errorf("no connection: state = %q, want fail", res.State)
	}
	nc.Close()
	if res := Ready(func() *nats.Conn { return nc })(context.Background()); res.State != health.StateFail {
		t.Errorf("closed: state = %q, want fail", res.State)
	}
}
