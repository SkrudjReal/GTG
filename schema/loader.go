package schema

import (
	"context"
	"fmt"
	"math"
	"sync"
	"sync/atomic"

	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
)

type Target interface{ SetSchema(*tl.Schema, int) error }

type LoaderOptions struct {
	Mode       Mode
	Store      *DesktopStore
	Validation ValidateOptions
}

// Loader fetches and validates schemas at explicit startup/refresh boundaries.
// Track falls back to validated cache or the last accepted/builtin schema.
// Offline never makes HTTP requests, including the TDLib cross-check.
type Loader struct {
	mu         sync.Mutex
	mode       Mode
	store      *DesktopStore
	validation ValidateOptions
	current    atomic.Pointer[Accepted]
}

func NewLoader(options LoaderOptions) (*Loader, error) {
	if options.Mode == "" {
		options.Mode = ModeTrack
	}
	mode, err := ParseMode(string(options.Mode))
	if err != nil {
		return nil, err
	}
	if mode != ModePinned && options.Store == nil {
		return nil, fmt.Errorf("%w: schema store required", ErrValidate)
	}
	validation := options.Validation
	validation.BuiltinLayer = BuiltinLayer()
	validation.BuiltinDecls = len(Builtin().Declarations())
	x := &Loader{mode: mode, store: options.Store, validation: validation}
	x.current.Store(&Accepted{
		Schema:   Builtin(),
		Registry: BuiltinRegistry(),
		Layer:    BuiltinLayer(),
	})
	return x, nil
}

func (x *Loader) Current() *Accepted {
	if x == nil {
		return nil
	}
	return copyAccepted(x.current.Load())
}

// Apply publishes only a validated, compilable schema accepted by target.
// Fallbacks and cache-write failures are returned in Report.Warnings. A target
// rejection returns an error without changing the loader or on-disk cache.
func (x *Loader) Apply(ctx context.Context, target Target) (*Accepted, error) {
	if x == nil || ctx == nil || target == nil {
		return nil, ErrValidate
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	accepted := copyAccepted(x.current.Load())
	var fetched *DesktopBundle
	if x.mode != ModePinned {
		var candidate *Accepted
		var err error
		if x.mode == ModeTrack {
			bundle, fetchErr := x.store.FetchCandidate(ctx)
			err = fetchErr
			if err == nil {
				candidate, err = x.validate(ctx, bundle, false)
				if err == nil {
					fetched = &bundle
				}
			}
		}
		if x.mode == ModeOffline || err != nil {
			freshErr := err
			bundle, loadErr := x.store.Load()
			err = loadErr
			if err == nil {
				candidate, err = x.validate(ctx, bundle, true)
			}
			if candidate != nil && freshErr != nil {
				candidate.Report.Warnings = append(candidate.Report.Warnings, "using cached schema: "+freshErr.Error())
			}
		}
		if err == nil && candidate != nil {
			accepted = candidate
		} else if err != nil {
			accepted.Report.Warnings = append(accepted.Report.Warnings, "keeping last accepted schema: "+err.Error())
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := target.SetSchema(accepted.Schema, accepted.Layer); err != nil {
		return nil, err
	}
	if fetched != nil {
		if err := x.store.Restore(*fetched); err != nil {
			accepted.Report.Warnings = append(accepted.Report.Warnings, "accepted schema could not be cached: "+err.Error())
		}
	}
	x.current.Store(copyAccepted(accepted))
	return copyAccepted(accepted), nil
}

func (x *Loader) validate(ctx context.Context, bundle DesktopBundle, cached bool) (*Accepted, error) {
	if bundle.Meta.Layer <= 0 || bundle.Meta.Layer > math.MaxInt32 {
		return nil, ErrValidate
	}
	opts := x.validation
	if x.mode == ModeOffline || cached {
		opts.SkipTDLib = true
	}
	report, parsed, err := Validate(ctx, bundle, opts)
	if err != nil {
		return nil, err
	}
	if active := x.current.Load(); active != nil && bundle.Meta.Layer < active.Layer && !opts.AllowLower {
		return nil, fmt.Errorf("%w: refusing layer downgrade", ErrValidate)
	}
	merged, err := Merge(parsed, Builtin())
	if err != nil {
		return nil, err
	}
	reg, err := tlpack.Compile(merged.Declarations())
	if err != nil {
		return nil, err
	}
	return &Accepted{Schema: merged, Registry: reg, Layer: bundle.Meta.Layer, Report: report, Meta: bundle.Meta}, nil
}

func copyAccepted(value *Accepted) *Accepted {
	if value == nil {
		return nil
	}
	result := *value
	result.Report.Warnings = append([]string(nil), value.Report.Warnings...)
	if value.Meta.Files != nil {
		result.Meta.Files = make(map[string]DesktopFileMeta, len(value.Meta.Files))
		for key, item := range value.Meta.Files {
			result.Meta.Files[key] = item
		}
	}
	return &result
}
