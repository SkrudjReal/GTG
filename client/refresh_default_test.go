package client

import (
	"context"
	"errors"
	"runtime"
	"testing"

	"github.com/i-execute/GTG/schema"
)

func TestDefaultRefreshReachesLoader(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("LocalAppData", dir)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	// The old empty DesktopOptions failed before the loader saw cancellation.
	if err := schemaRefreshOnce(Config{}, new(Client))(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("default refresh: %v", err)
	}
}

func TestDefaultRefreshWithoutCacheUsesPinned(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux cache environment")
	}
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "")
	var c Client
	if err := schemaRefreshOnce(Config{}, &c)(t.Context()); err != nil {
		t.Fatal(err)
	}
	if snap := c.snapshot.Load(); snap == nil || snap.Schema != schema.Builtin() || snap.Layer != schema.BuiltinLayer() {
		t.Fatal("missing pinned snapshot")
	}
}
