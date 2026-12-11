package main

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/i-execute/GTG/client"
	"github.com/i-execute/GTG/schema"
)

func schemaCacheDir(vaultPath string) string {
	return filepath.Join(filepath.Dir(vaultPath), "schema-cache")
}

func schemaValidateOptions() schema.ValidateOptions {
	return schema.ValidateOptions{
		BuiltinLayer: schema.BuiltinLayer(),
		BuiltinDecls: len(schema.Builtin().Declarations()),
	}
}

func resolveSchema(ctx context.Context, vaultPath, modeOverride string, refresh bool) (*schema.Accepted, schema.Report, schema.Mode, error) {
	dir := schemaCacheDir(vaultPath)
	mode := schema.ModeFromDirOr(dir, modeOverride)
	if mode == schema.ModePinned {
		return &schema.Accepted{Schema: schema.Builtin(), Registry: schema.BuiltinRegistry(), Layer: schema.BuiltinLayer()},
			schema.Report{Layer: schema.BuiltinLayer(), BuiltinLayer: schema.BuiltinLayer(), Declarations: len(schema.Builtin().Declarations()), CRCRatio: 1}, mode, nil
	}
	store, err := schema.NewDesktop(schema.DesktopOptions{Dir: dir})
	if err != nil {
		return nil, schema.Report{}, mode, err
	}
	var bundle schema.DesktopBundle
	if mode == schema.ModeTrack && refresh {
		bundle, err = store.Fetch(ctx)
	} else {
		bundle, err = store.Load()
	}
	if err != nil {
		return nil, schema.Report{}, mode, err
	}
	report, cacheSchema, err := schema.Validate(ctx, bundle, schemaValidateOptions())
	if err != nil {
		return nil, report, mode, err
	}
	merged, err := schema.Merge(cacheSchema, schema.Builtin())
	if err != nil {
		return nil, report, mode, err
	}
	return &schema.Accepted{Schema: merged, Layer: bundle.Meta.Layer, Report: report, Meta: bundle.Meta}, report, mode, nil
}

func runS1(ctx context.Context, rep *report, vaultPath, modeOverride string) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	dir := schemaCacheDir(vaultPath)
	accepted, report, usedMode, err := resolveSchema(ctx, vaultPath, modeOverride, true)
	if err != nil {
		st := fail
		if usedMode == schema.ModePinned {
			st = pass
		}
		rep.add("S1", "schema", st, fmt.Sprintf("mode=%s %v", usedMode, err), time.Since(start))
		return
	}
	detail := fmt.Sprintf("mode=%s layer=%d builtin=%d decls=%d crc=%.3f", usedMode, accepted.Layer, report.BuiltinLayer, report.Declarations, report.CRCRatio)
	if report.TDLibChecked {
		detail += fmt.Sprintf(" tdlib=%d", report.TDLibLayer)
	}
	for _, warning := range report.Warnings {
		rep.note("S1 schema: " + warning)
	}
	if usedMode != schema.ModePinned {
		store, storeErr := schema.NewDesktop(schema.DesktopOptions{Dir: dir})
		if storeErr == nil {
			if bundle, loadErr := store.Load(); loadErr == nil {
				if cacheSchema, buildErr := schema.BuildSchema(bundle.API, bundle.MTProto); buildErr == nil {
					diff := schema.DiffSchemas(cacheSchema, schema.Builtin())
					diff.CacheLayer = bundle.Meta.Layer
					diff.BuiltinLayer = schema.BuiltinLayer()
					detail += " | " + diff.Summary()
				}
			}
		}
	}
	rep.add("S1", "schema", pass, detail, time.Since(start))
}

func applySchemaToClient(connection *client.Client, vaultPath, modeOverride string, rep *report, step string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	accepted, _, mode, err := resolveSchema(ctx, vaultPath, modeOverride, false)
	if err != nil || accepted == nil {
		rep.add(step, "schema", skip, fmt.Sprintf("mode=%s builtin layer=%d (%v)", schema.ModeFromDirOr(schemaCacheDir(vaultPath), modeOverride), schema.BuiltinLayer(), err), 0)
		return schema.BuiltinLayer()
	}
	if err := connection.SetSchema(accepted.Schema, accepted.Layer); err != nil {
		rep.add(step, "schema", skip, fmt.Sprintf("apply rejected (%v), builtin layer=%d", err, schema.BuiltinLayer()), 0)
		return schema.BuiltinLayer()
	}
	rep.add(step, "schema", pass, fmt.Sprintf("mode=%s layer=%d", mode, accepted.Layer), 0)
	return connection.ActiveLayer()
}
