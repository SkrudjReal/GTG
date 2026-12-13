package schema

import (
	"context"
	"fmt"
	"math"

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
// and returns the Accepted bundle. In ModeTrack, candidates are validated and
// compiled BEFORE persisting to cache so invalid upstream updates never corrupt
// a good on-disk cache. In ModeOffline, no HTTP requests are made (including
// TDLib cross-checks). When Fallback is true and network/cache loading fails,
// it falls back cleanly to a validated cache (if available) or Builtin().
func Resolve(ctx context.Context, opts ResolveOptions) (*Accepted, error) {
	mode := opts.Mode
	if mode == "" {
		mode = ModePinned
	}
	if _, err := ParseMode(string(mode)); err != nil {
		return nil, err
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

	validateAndCompile := func(bundle DesktopBundle, cached bool) (*Accepted, error) {
		if bundle.Meta.Layer <= 0 || bundle.Meta.Layer > math.MaxInt32 {
			return nil, fmt.Errorf("%w: invalid layer %d", ErrValidate, bundle.Meta.Layer)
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
		if mode == ModeOffline || cached {
			vopts.SkipTDLib = true
		}
		report, parsed, err := Validate(ctx, bundle, vopts)
		if err != nil {
			return nil, err
		}
		merged, err := Merge(parsed, Builtin())
		if err != nil {
			return nil, err
		}
		reg, err := tlpack.Compile(merged.Declarations())
		if err != nil {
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

	var freshErr error
	if mode == ModeTrack {
		bundle, err := store.FetchCandidate(ctx)
		if err == nil {
			accepted, valErr := validateAndCompile(bundle, false)
			if valErr == nil {
				if persistErr := store.Restore(bundle); persistErr != nil {
					accepted.Report.Warnings = append(accepted.Report.Warnings, "accepted schema could not be cached: "+persistErr.Error())
				}
				return accepted, nil
			}
			freshErr = valErr
		} else {
			freshErr = err
		}
		if !opts.Fallback {
			return nil, freshErr
		}
	}

	cachedBundle, loadErr := store.Load()
	if loadErr == nil {
		accepted, valErr := validateAndCompile(cachedBundle, true)
		if valErr == nil {
			if freshErr != nil {
				accepted.Report.Warnings = append(accepted.Report.Warnings, "using cached schema: "+freshErr.Error())
			}
			return accepted, nil
		}
		loadErr = valErr
	}
	if opts.Fallback {
		if freshErr != nil {
			builtinAcc.Report.Warnings = append(builtinAcc.Report.Warnings, "using builtin schema: "+freshErr.Error())
		} else if loadErr != nil {
			builtinAcc.Report.Warnings = append(builtinAcc.Report.Warnings, "using builtin schema: "+loadErr.Error())
		}
		return builtinAcc, nil
	}
	if freshErr != nil {
		return nil, freshErr
	}
	return nil, loadErr
}
