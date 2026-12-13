package schema_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/i-execute/GTG/schema"
)

func TestBuiltinSchemaAndRegistry(t *testing.T) {
	s := schema.Builtin()
	if s == nil {
		t.Fatal("Builtin() returned nil")
	}
	if layer := schema.BuiltinLayer(); layer < 236 {
		t.Fatalf("BuiltinLayer() = %d, want >= 236", layer)
	}
	reg := schema.BuiltinRegistry()
	if reg == nil || reg.Len() < 2000 {
		t.Fatalf("BuiltinRegistry() len = %d", reg.Len())
	}
	for _, required := range []string{
		"rpc_result", "rpc_error", "gzip_packed", "msgs_ack",
		"initConnection", "invokeWithLayer", "help.getConfig",
		"auth.importBotAuthorization", "messages.sendMessage",
		"updates.getState", "updates.getDifference", "users.getUsers",
		"upload.getFile", "upload.saveFilePart", "upload.saveBigFilePart",
	} {
		if _, ok := reg.PlanByName(required); !ok {
			t.Fatalf("builtin registry missing %q", required)
		}
	}
	if len(schema.BuiltinSHA256()) != 64 {
		t.Fatalf("BuiltinSHA256() = %q", schema.BuiltinSHA256())
	}
}

func TestResolveTrackOfflineAndFallback(t *testing.T) {
	ctx := context.Background()
	bundle237 := desktopBundle(t, 237)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api.tl":
			_, _ = w.Write(bundle237.API)
		case "/mtproto.tl":
			_, _ = w.Write(bundle237.MTProto)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	store, err := schema.NewDesktop(schema.DesktopOptions{
		Dir:           dir,
		PrimaryBase:   srv.URL,
		MirrorBase:    srv.URL,
		ResolveCommit: func(context.Context, string) string { return "testcommit" },
	})
	if err != nil {
		t.Fatalf("NewDesktop: %v", err)
	}

	// Track mode pulls layer 237, validates, merges wire decls, compiles tlpack.Registry.
	acc, err := schema.Resolve(ctx, schema.ResolveOptions{
		Mode:  schema.ModeTrack,
		Store: store,
		Validate: schema.ValidateOptions{
			SkipTDLib: true,
		},
	})
	if err != nil {
		t.Fatalf("Resolve track: %v", err)
	}
	if acc.Layer != 237 || acc.Registry == nil {
		t.Fatalf("unexpected resolved bundle: layer=%d reg=%v", acc.Layer, acc.Registry)
	}
	if _, ok := acc.Registry.PlanByName("messages.sendFuture"); !ok {
		t.Fatal("resolved layer 237 registry missing messages.sendFuture")
	}
	if _, ok := acc.Registry.PlanByName("rpc_result"); !ok {
		t.Fatal("resolved layer 237 registry missing merged wire rpc_result")
	}

	// Offline mode loads from cache without network.
	srv.Close()
	offline, err := schema.Resolve(ctx, schema.ResolveOptions{
		Mode:  schema.ModeOffline,
		Store: store,
		Validate: schema.ValidateOptions{
			SkipTDLib: true,
		},
	})
	if err != nil {
		t.Fatalf("Resolve offline: %v", err)
	}
	if offline.Layer != 237 || offline.Registry == nil {
		t.Fatalf("offline layer=%d", offline.Layer)
	}

	// Fallback mode recovers cleanly to builtin on empty cache + dead server.
	emptyStore, err := schema.NewDesktop(schema.DesktopOptions{
		Dir:           t.TempDir(),
		PrimaryBase:   srv.URL,
		MirrorBase:    srv.URL,
		ResolveCommit: func(context.Context, string) string { return "" },
	})
	if err != nil {
		t.Fatal(err)
	}
	fb, err := schema.Resolve(ctx, schema.ResolveOptions{
		Mode:     schema.ModeTrack,
		Store:    emptyStore,
		Fallback: true,
		Validate: schema.ValidateOptions{SkipTDLib: true},
	})
	if err != nil {
		t.Fatalf("Resolve fallback: %v", err)
	}
	if fb.Layer != schema.BuiltinLayer() || fb.Registry == nil {
		t.Fatalf("fallback layer=%d want %d", fb.Layer, schema.BuiltinLayer())
	}
}
