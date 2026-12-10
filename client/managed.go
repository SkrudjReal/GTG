package client

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
)

var ErrLifecycle = errors.New("gtg: client lifecycle failed")

type RPCSession interface {
	Call(context.Context, tl.Dynamic) (tl.Dynamic, error)
	Ping(uint64) error
	Close() error
}

type SessionDialer func(context.Context, Config) (RPCSession, error)
type DCResolver func(context.Context, Config, int) (Config, error)

type RetryPolicy struct {
	MaxAttempts  int
	Backoff      time.Duration
	MaxFloodWait time.Duration
}

type Managed struct {
	mu      sync.Mutex
	config  Config
	dial    SessionDialer
	resolve DCResolver
	policy  RetryPolicy
	session RPCSession
	schema  *tl.Schema
	layer   int
	closed  bool
}

func NewManaged(config Config, dialer SessionDialer, resolver DCResolver, policy RetryPolicy) (*Managed, error) {
	if config.Endpoint == "" || len(config.AuthKey) != 256 || dialer == nil {
		return nil, ErrLifecycle
	}
	if policy.MaxAttempts < 1 {
		policy.MaxAttempts = 1
	}
	if policy.Backoff < 0 || policy.MaxFloodWait < 0 {
		return nil, ErrLifecycle
	}
	return &Managed{config: cloneConfig(config), dial: dialer, resolve: resolver, policy: policy}, nil
}

func DialManaged(config Config, resolver DCResolver, policy RetryPolicy) (*Managed, error) {
	return NewManaged(config, func(ctx context.Context, config Config) (RPCSession, error) {
		return Dial(ctx, config)
	}, resolver, policy)
}

type objectSession interface {
	CallObject(context.Context, string, map[string]tlpack.Value) (*tlpack.Object, error)
}

func (x *Managed) CallObject(ctx context.Context, name string, fields map[string]tlpack.Value) (*tlpack.Object, error) {
	if x == nil || name == "" {
		return nil, ErrLifecycle
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.closed {
		return nil, ErrLifecycle
	}
	var last error
	for attempt := 0; attempt < x.policy.MaxAttempts; attempt++ {
		session, err := x.ensure(ctx)
		if err == nil {
			caller, ok := session.(objectSession)
			if !ok {
				err = ErrLifecycle
			} else {
				var object *tlpack.Object
				object, err = caller.CallObject(ctx, name, fields)
				if err == nil {
					return object, nil
				}
			}
		}
		last = err
		var rpc *RPCError
		if errors.As(err, &rpc) {
			if rpc.MigrateDC > 0 && x.resolve != nil {
				if err := x.migrate(ctx, rpc.MigrateDC); err != nil {
					return nil, err
				}
				continue
			}
			if rpc.FloodWait > 0 {
				wait := time.Duration(rpc.FloodWait) * time.Second
				if x.policy.MaxFloodWait == 0 || wait > x.policy.MaxFloodWait {
					return nil, err
				}
				if waitContext(ctx, wait) != nil {
					return nil, ctx.Err()
				}
				continue
			}
			return nil, err
		}
		x.drop()
		if attempt+1 < x.policy.MaxAttempts && x.policy.Backoff != 0 {
			if waitContext(ctx, x.policy.Backoff) != nil {
				return nil, ctx.Err()
			}
		}
	}
	if last == nil {
		last = ErrLifecycle
	}
	return nil, last
}

func (x *Managed) Call(ctx context.Context, request tl.Dynamic) (tl.Dynamic, error) {
	if x == nil {
		return tl.Dynamic{}, ErrLifecycle
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.closed {
		return tl.Dynamic{}, ErrLifecycle
	}
	var last error
	for attempt := 0; attempt < x.policy.MaxAttempts; attempt++ {
		session, err := x.ensure(ctx)
		if err == nil {
			value, callErr := session.Call(ctx, request)
			if callErr == nil {
				return value, nil
			}
			err = callErr
		}
		last = err
		var rpc *RPCError
		if errors.As(err, &rpc) {
			if rpc.MigrateDC > 0 && x.resolve != nil {
				if err := x.migrate(ctx, rpc.MigrateDC); err != nil {
					return tl.Dynamic{}, err
				}
				continue
			}
			if rpc.FloodWait > 0 {
				wait := time.Duration(rpc.FloodWait) * time.Second
				if x.policy.MaxFloodWait == 0 || wait > x.policy.MaxFloodWait {
					return tl.Dynamic{}, err
				}
				if waitContext(ctx, wait) != nil {
					return tl.Dynamic{}, ctx.Err()
				}
				continue
			}
			return tl.Dynamic{}, err
		}
		x.drop()
		if attempt+1 < x.policy.MaxAttempts && x.policy.Backoff != 0 {
			if waitContext(ctx, x.policy.Backoff) != nil {
				return tl.Dynamic{}, ctx.Err()
			}
		}
	}
	if last == nil {
		last = ErrLifecycle
	}
	return tl.Dynamic{}, last
}

func (x *Managed) SetSchema(value *tl.Schema, layer int) error {
	if x == nil || value == nil || layer <= 0 {
		return ErrLifecycle
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.closed {
		return ErrLifecycle
	}
	x.schema = value
	x.layer = layer
	if client, ok := x.session.(*Client); ok {
		return client.SetSchema(value, layer)
	}
	return nil
}

func (x *Managed) Ping(ctx context.Context, id uint64) error {
	if x == nil {
		return ErrLifecycle
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.closed {
		return ErrLifecycle
	}
	session, err := x.ensure(ctx)
	if err != nil {
		return err
	}
	if err := session.Ping(id); err != nil {
		x.drop()
		return err
	}
	return nil
}

func (x *Managed) Disconnect() error {
	if x == nil {
		return ErrLifecycle
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.closed {
		return ErrLifecycle
	}
	x.drop()
	return nil
}

func (x *Managed) SessionState() (salt [8]byte, offset int64, ok bool) {
	if x == nil {
		return [8]byte{}, 0, false
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.closed || x.session == nil {
		return [8]byte{}, 0, false
	}
	state, has := x.session.(interface {
		SessionState() ([8]byte, int64, bool)
	})
	if !has {
		return [8]byte{}, 0, false
	}
	return state.SessionState()
}

func (x *Managed) KeepAlive(ctx context.Context, interval time.Duration) error {
	if x == nil || ctx == nil || interval < 100*time.Millisecond {
		return ErrLifecycle
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := x.Ping(ctx, uint64(time.Now().UnixNano())); err != nil {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(100 * time.Millisecond):
					return err
				}
			}
		}
	}
}

func (x *Managed) Close() error {
	if x == nil {
		return nil
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.closed {
		return nil
	}
	x.closed = true
	err := x.closeSession()
	clear(x.config.AuthKey)
	clear(x.config.APIHash)
	return err
}

func (x *Managed) ensure(ctx context.Context) (RPCSession, error) {
	if x.session != nil {
		return x.session, nil
	}
	config := cloneConfig(x.config)
	defer clear(config.AuthKey)
	defer clear(config.APIHash)
	session, err := x.dial(ctx, config)
	if err != nil {
		return nil, err
	}
	if x.schema != nil {
		if client, ok := session.(*Client); ok {
			_ = client.SetSchema(x.schema, x.layer)
		}
	}
	x.session = session
	return session, nil
}

func (x *Managed) migrate(ctx context.Context, dc int) error {
	current := cloneConfig(x.config)
	next, err := x.resolve(ctx, current, dc)
	if err != nil {
		clear(current.AuthKey)
		clear(current.APIHash)
		return err
	}
	if next.Endpoint == "" || len(next.AuthKey) != 256 {
		clear(current.AuthKey)
		clear(current.APIHash)
		return ErrLifecycle
	}
	replacement := cloneConfig(next)
	clear(current.AuthKey)
	clear(current.APIHash)
	x.drop()
	clear(x.config.AuthKey)
	clear(x.config.APIHash)
	x.config = replacement
	return nil
}

func (x *Managed) drop() {
	_ = x.closeSession()
}

func (x *Managed) closeSession() error {
	if x.session == nil {
		return nil
	}
	err := x.session.Close()
	x.session = nil
	return err
}

func waitContext(ctx context.Context, wait time.Duration) error {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func cloneConfig(value Config) Config {
	result := value
	result.AuthKey = append([]byte(nil), value.AuthKey...)
	result.APIHash = append([]byte(nil), value.APIHash...)
	return result
}
