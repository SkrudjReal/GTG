package client

import (
	"context"
	"os"
	"path/filepath"
	"sync"

	"github.com/i-execute/GTG/internal/sched"
	"github.com/i-execute/GTG/schema"
	"github.com/i-execute/GTG/tl"
)

const EnvRefreshMTProtoCron = "GTG_SCHEMA_REFRESH_MTPROTO_CRON"

type schemaSyncTarget interface {
	SetSchema(*tl.Schema, int) error
	SyncSchema(context.Context, schema.ResolveOptions) (*schema.Accepted, error)
}

func defaultRefreshLoader() (*schema.Loader, error) {
	dir, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(dir) {
		// Avoid sharing a predictable cache in a world-writable temp directory.
		return schema.NewLoader(schema.LoaderOptions{Mode: schema.ModePinned})
	}
	store, err := schema.NewDesktop(schema.DesktopOptions{Dir: filepath.Join(dir, "gtg", "schema")})
	if err != nil {
		return nil, err
	}
	return schema.NewLoader(schema.LoaderOptions{Mode: schema.ModeTrack, Store: store})
}

func schemaRefreshOnce(config Config, target schemaSyncTarget) func(context.Context) error {
	// Preserve the last accepted schema between scheduled refreshes.
	defaultLoader := sync.OnceValues(defaultRefreshLoader)
	return func(ctx context.Context) error {
		if config.SchemaLoader != nil {
			_, err := config.SchemaLoader.Apply(ctx, target)
			return err
		}
		if config.Schema != nil {
			_, err := target.SyncSchema(ctx, *config.Schema)
			return err
		}
		loader, err := defaultLoader()
		if err != nil {
			return err
		}
		_, err = loader.Apply(ctx, target)
		return err
	}
}

func startSchemaRefresh(ctx context.Context, config Config, target schemaSyncTarget) {
	if config.skipSchemaRefresh {
		return
	}
	sched.StartAuto(ctx, EnvRefreshMTProtoCron, schemaRefreshOnce(config, target))
}
