package natsx

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/nats-io/nats-server/v2/server"
	natstest "github.com/nats-io/nats-server/v2/test"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// TestSized asks a real server, with and without the setting Synadia Cloud has.
func TestSized(t *testing.T) {
	for _, required := range []bool{false, true} {
		t.Run(fmt.Sprintf("required=%v", required), func(t *testing.T) {
			dir := t.TempDir()
			conf := filepath.Join(dir, "nats.conf")
			text := fmt.Sprintf(`
listen: "127.0.0.1:-1"
jetstream { store_dir: %q }
accounts { A { jetstream { max_file: 1G, max_bytes_required: %v }, users [ { user: u, password: p } ] } }
`, filepath.ToSlash(dir), required)
			if err := os.WriteFile(conf, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			opts, err := server.ProcessConfigFile(conf)
			if err != nil {
				t.Fatal(err)
			}
			srv := natstest.RunServer(opts)
			t.Cleanup(func() { srv.Shutdown(); srv.WaitForShutdown() })
			nc, err := nats.Connect(srv.ClientURL(), nats.UserInfo("u", "p"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(nc.Close)
			js, err := jetstream.New(nc)
			if err != nil {
				t.Fatal(err)
			}
			ctx := t.Context()

			check := func(what, stream string, want int64) {
				t.Helper()
				if !required {
					want = -1
				}
				s, err := js.Stream(ctx, stream)
				if err != nil {
					t.Fatalf("%s: %v", what, err)
				}
				if got := s.CachedInfo().Config.MaxBytes; got != want {
					t.Errorf("%s: max bytes %d, want %d", what, got, want)
				}
			}
			ensureStream := func() error {
				_, err := Sized(ctx, js, "EVT", 1<<20, func(max int64) (jetstream.Stream, error) {
					return js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{Name: "EVT", Subjects: []string{"evt.>"}, MaxBytes: max})
				})
				return err
			}
			ensureKV := func() error {
				_, err := Sized(ctx, js, "KV_cfg", 1<<20, func(max int64) (jetstream.KeyValue, error) {
					return js.CreateOrUpdateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: "cfg", MaxBytes: max})
				})
				return err
			}

			// Twice each: every application start updates what is there.
			for _, what := range []string{"new", "again"} {
				if err := ensureStream(); err != nil {
					t.Fatalf("%s stream: %v", what, err)
				}
				if err := ensureKV(); err != nil {
					t.Fatalf("%s bucket: %v", what, err)
				}
				check(what+" stream", "EVT", 1<<20)
				check(what+" bucket", "KV_cfg", 1<<20)
			}

			if _, err := js.UpdateStream(ctx, jetstream.StreamConfig{Name: "EVT", Subjects: []string{"evt.>"}, MaxBytes: 5 << 20}); err != nil {
				t.Fatal(err)
			}
			if err := ensureStream(); err != nil {
				t.Fatal(err)
			}
			check("a stream somebody made bigger", "EVT", 5<<20)
		})
	}
}
