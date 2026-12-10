package schema

import (
	"context"
	"fmt"

	"github.com/i-execute/GTG/tlpack"
)

// ResolveOptions configures automatic schema resolution (pinned, offline cache,
// or live tracking against Telegram Desktop with validation and fallback).
type ResolveOptions struct {
	Mode       Mode
	CacheDir   string
	Store      *DesktopStore
	Validate   ValidateOptions
	AllowLower bool
	Fallback   bool
}

// Resolve fetches or loads the active schema according to Mode, validates it,
// merges MTProto wire declarations from Builtin(), compiles a tlpack.Registry,
// and returns the Accepted bundle. When Fallback is true and network/cache
// loading fails, it falls back cleanly to cache (if available) or Builtin().
func Resolve(ctx context.Context, opts ResolveOptions) (*Accepted, error) {
	mode := opts.Mode
	if mode == "" {
		mode = ModePinned
	}
	builtinAcc := &Accepted{
		Schema:   Builtin(),
		Registry: BuiltinRegistry(),
		Layer:    BuiltinLayer(),
		Report: Report{
			Layer:        BuiltinLayer(),
			BuiltinLayer: BuiltinLayer(),
			Declarations: len(Builtin().Declarations()),
			CRCRatio:     1,
			Source:       "builtin",
		},
	}
	if mode == ModePinned {
		return builtinAcc, nil
	}
	store := opts.Store
	if store == nil {
		if opts.CacheDir == "" {
			if opts.Fallback {
				return builtinAcc, nil
			}
			return nil, fmt.Errorf("%w: cache dir required for mode %s", ErrValidate, mode)
		}
		var err error
		store, err = NewDesktop(DesktopOptions{Dir: opts.CacheDir})
		if err != nil {
			if opts.Fallback {
				return builtinAcc, nil
			}
			return nil, err
		}
	}

	var bundle DesktopBundle
	var err error
	if mode == ModeTrack {
		prev, prevErr := store.Load()
		bundle, err = store.Fetch(ctx)
		if err != nil && opts.Fallback && prevErr == nil {
			bundle = prev
			err = nil
		}
	} else {
		bundle, err = store.Load()
	}
	if err != nil {
		if opts.Fallback {
			return builtinAcc, nil
		}
		return nil, err
	}

	vopts := opts.Validate
	if vopts.BuiltinLayer <= 0 {
		vopts.BuiltinLayer = BuiltinLayer()
	}
	if vopts.BuiltinDecls <= 0 {
		vopts.BuiltinDecls = len(Builtin().Declarations())
	}
	if opts.AllowLower {
		vopts.AllowLower = true
	}

	report, parsed, err := Validate(ctx, bundle, vopts)
	if err != nil {
		if opts.Fallback {
			return builtinAcc, nil
		}
		return nil, err
	}
	merged, err := Merge(parsed, Builtin())
	if err != nil {
		if opts.Fallback {
			return builtinAcc, nil
		}
		return nil, err
	}
	reg, err := tlpack.Compile(merged.Declarations())
	if err != nil {
		if opts.Fallback {
			return builtinAcc, nil
		}
		return nil, fmt.Errorf("%w: compile registry: %v", ErrValidate, err)
	}
	return &Accepted{
		Schema:   merged,
		Registry: reg,
		Layer:    bundle.Meta.Layer,
		Report:   report,
		Meta:     bundle.Meta,
	}, nil
}
