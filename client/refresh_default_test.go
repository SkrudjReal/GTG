package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/i-execute/GTG/schema"
)

func TestDefaultRefreshReachesLoader(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("LocalAppData", dir)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := schemaRefreshOnce(Config{}, new(Client))(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("default refresh: %v", err)
	}
}

func TestDefaultRefreshWithoutCacheKeepsActive(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux cache environment")
	}
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "")
	var c Client
	if err := schemaRefreshOnce(Config{}, &c)(t.Context()); err != nil {
		t.Fatal(err)
	}
	if c.snapshot.Load() != nil {
		t.Fatal("missing cache should skip refresh")
	}
}

func TestRefreshRetainsActiveSnapshot(t *testing.T) {
	store, err := schema.NewDesktop(schema.DesktopOptions{Dir: t.TempDir(), PrimaryBase: "http://127.0.0.1:0", MirrorBase: "http://127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []schema.Mode{schema.ModePinned, schema.ModeOffline, schema.ModeTrack} {
		t.Run(string(mode), func(t *testing.T) {
			loader, err := schema.NewLoader(schema.LoaderOptions{Mode: mode, Store: store})
			if err != nil {
				t.Fatal(err)
			}
			c := new(Client)
			if err = c.SetSchema(schema.Builtin(), schema.BuiltinLayer()+5); err != nil {
				t.Fatal(err)
			}
			before := c.ActiveSnapshot()
			c.initialized = true
			got, err := loader.Apply(t.Context(), c)
			if err != nil || c.ActiveSnapshot() != before || !c.initialized || got.Registry != before.Registry || got.Layer != before.Layer {
				t.Fatalf("loader replaced active layer %d with %d, initialized=%v err=%v", before.Layer, c.ActiveLayer(), c.initialized, err)
			}
			if loader.Current().Layer != schema.BuiltinLayer() {
				t.Fatal("target-specific revision leaked to other clients")
			}
			opts := schema.ResolveOptions{Mode: mode, Store: store, Fallback: true}
			if err = schemaRefreshOnce(Config{Schema: &opts}, c)(t.Context()); err != nil || c.ActiveSnapshot() != before || !c.initialized {
				t.Fatal("scheduled options replaced a newer layer", err)
			}
			m := new(Managed)
			m.snapshot.Store(before)
			m.mu.Lock()
			defer m.mu.Unlock()
			if _, err := loader.Apply(t.Context(), m); err != nil || m.ActiveSnapshot() != before {
				t.Fatal("unchanged layer required idle managed client", err)
			}
		})
	}
}
func TestRefreshSameLayerAndExplicitDowngrade(t *testing.T) {
	c := new(Client)
	c.snapshot.Store(builtinSnapshot())
	c.initialized = true
	l, err := schema.NewLoader(schema.LoaderOptions{Mode: schema.ModePinned})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = l.Apply(t.Context(), c); err != nil || !c.initialized || c.ActiveSnapshot() != builtinSnapshot() {
		t.Fatal("pinned refresh reset a live session", err)
	}
	custom, _ := tomorrowSchemas(t)
	if err = c.SetSchema(custom, schema.BuiltinLayer()); err != nil {
		t.Fatal(err)
	}
	before := c.ActiveSnapshot()
	if _, err = l.Apply(t.Context(), c); err != nil || c.ActiveSnapshot() != before {
		t.Fatal("same-layer fallback replaced custom schema", err)
	}
	if err = c.SetSchema(custom, schema.BuiltinLayer()+2); err != nil {
		t.Fatal(err)
	}
	l, err = schema.NewLoader(schema.LoaderOptions{Mode: schema.ModePinned, Validation: schema.ValidateOptions{AllowLower: true}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = l.Apply(t.Context(), c); err != nil || c.ActiveLayer() != schema.BuiltinLayer() || c.ActiveRegistry() != schema.BuiltinRegistry() {
		t.Fatal("explicit rollback did not use compiled registry", err)
	}
}

func TestInvalidCompiledTransferSchema(t *testing.T) {
	m := new(Managed)
	if err := m.setCompiledSchema(schema.Builtin(), nil, schema.BuiltinLayer()); !errors.Is(err, ErrLifecycle) || m.snapshot.Load() != nil {
		t.Fatal("nil registry accepted", err)
	}
	for _, snap := range []*SchemaSnapshot{nil, {}, {Schema: schema.Builtin(), Layer: 1}} {
		if _, _, err := dialManagedLanes(t.Context(), snap, Config{}, 0, nil, TransferOptions{}); !errors.Is(err, ErrTransfer) {
			t.Fatal(err)
		}
	}
}

func TestDefaultRefreshSharesOneFetch(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("LocalAppData", dir)
	dir, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	store, err := schema.NewDesktop(schema.DesktopOptions{Dir: t.TempDir(), PrimaryBase: server.URL, MirrorBase: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	loader, err := schema.NewLoader(schema.LoaderOptions{Mode: schema.ModeTrack, Store: store})
	if err != nil {
		t.Fatal(err)
	}
	scheduled.Lock()
	oldDir, oldLoader, oldLast := scheduled.dir, scheduled.loader, scheduled.last
	scheduled.dir, scheduled.loader, scheduled.last = dir, loader, time.Time{}
	scheduled.Unlock()
	defer func() {
		scheduled.Lock()
		scheduled.dir, scheduled.loader, scheduled.last = oldDir, oldLoader, oldLast
		scheduled.Unlock()
	}()
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			c := new(Client)
			c.initialized = true
			if err := schemaRefreshOnce(Config{}, c)(t.Context()); err != nil || !c.initialized {
				t.Error("fallback touched session", err)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 2 {
		t.Fatalf("expected one primary and mirror attempt, got %d", calls.Load())
	}
}
