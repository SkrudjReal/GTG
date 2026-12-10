package client

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/i-execute/GTG/schema"
	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
	"github.com/i-execute/GTG/views"
)

var ErrLifecycle = errors.New("gtg: client lifecycle failed")

type RPCSession interface {
	Call(context.Context, tl.Dynamic) (tl.Dynamic, error)
	Ping(uint64) error
	Close() error
}

type ObjectSession interface {
	RPCSession
	CallObject(context.Context, *tlpack.Object) (*ObjectResult, error)
}

type SessionDialer func(context.Context, Config) (RPCSession, error)
type DCResolver func(context.Context, Config, int) (Config, error)

type RetryPolicy struct {
	MaxAttempts  int
	Backoff      time.Duration
	MaxFloodWait time.Duration
}

type Managed struct {
	mu       sync.Mutex
	config   Config
	dial     SessionDialer
	resolve  DCResolver
	policy   RetryPolicy
	session  RPCSession
	schema   *tl.Schema
	registry *tlpack.Registry
	layer    int
	onUpdate func(*tlpack.Object)
	closed   bool
}

func hasDialTarget(config Config) bool {
	if config.WS != nil {
		return config.WS.DC != 0
	}
	if config.Proxy != nil {
		return config.DC != 0 && config.Proxy.Address != ""
	}
	return config.Endpoint != ""
}

func NewManaged(config Config, dialer SessionDialer, resolver DCResolver, policy RetryPolicy) (*Managed, error) {
	if !hasDialTarget(config) || len(config.AuthKey) != 256 || dialer == nil {
		return nil, ErrLifecycle
	}
	if policy.MaxAttempts < 1 {
		policy.MaxAttempts = 1
	}
	if policy.Backoff < 0 || policy.MaxFloodWait < 0 {
		return nil, ErrLifecycle
	}
	return &Managed{
		config:   cloneConfig(config),
		dial:     dialer,
		resolve:  resolver,
		policy:   policy,
		schema:   schema.Builtin(),
		registry: schema.BuiltinRegistry(),
		layer:    schema.BuiltinLayer(),
	}, nil
}

func DialManaged(config Config, resolver DCResolver, policy RetryPolicy) (*Managed, error) {
	return NewManaged(config, func(ctx context.Context, config Config) (RPCSession, error) {
		return Dial(ctx, config)
	}, resolver, policy)
}

// Connect eagerly syncs the schema (if Config.Schema is set), opens the
// underlying MTProto connection, and verifies it is ready.
func (x *Managed) Connect(ctx context.Context) error {
	if x == nil || ctx == nil {
		return ErrLifecycle
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.closed {
		return ErrLifecycle
	}
	if x.config.Schema != nil {
		accepted, err := schema.Resolve(ctx, *x.config.Schema)
		if err != nil {
			return err
		}
		x.schema = accepted.Schema
		x.registry = accepted.Registry
		x.layer = accepted.Layer
	}
	_, err := x.ensure(ctx)
	return err
}

// SyncSchema resolves and hot-swaps the schema/registry on this Managed client
// and its active connection (if connected).
func (x *Managed) SyncSchema(ctx context.Context, opts schema.ResolveOptions) (*schema.Accepted, error) {
	if x == nil || ctx == nil {
		return nil, ErrLifecycle
	}
	accepted, err := schema.Resolve(ctx, opts)
	if err != nil {
		return nil, err
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.closed {
		return nil, ErrLifecycle
	}
	x.schema = accepted.Schema
	x.registry = accepted.Registry
	x.layer = accepted.Layer
	if c, ok := x.session.(*Client); ok {
		if accepted.Schema != nil {
			_ = c.SetSchema(accepted.Schema, accepted.Layer)
		} else if accepted.Registry != nil {
			_ = c.SetRegistry(accepted.Registry, accepted.Layer)
		}
	}
	return accepted, nil
}

func (x *Managed) OnUpdate(fn func(*tlpack.Object)) {
	if x == nil {
		return
	}
	x.mu.Lock()
	x.onUpdate = fn
	if c, ok := x.session.(*Client); ok {
		c.OnUpdate(fn)
	}
	x.mu.Unlock()
}

func (x *Managed) ActiveRegistry() *tlpack.Registry {
	if x == nil {
		return schema.BuiltinRegistry()
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.registry != nil {
		return x.registry
	}
	return schema.BuiltinRegistry()
}

func (x *Managed) ActiveLayer() int {
	if x == nil {
		return schema.BuiltinLayer()
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.layer > 0 {
		return x.layer
	}
	return schema.BuiltinLayer()
}

func (x *Managed) Config() Config {
	if x == nil {
		return Config{}
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	return cloneConfig(x.config)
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
		action, handleErr := x.handleCallError(ctx, err, attempt)
		if handleErr != nil {
			return tl.Dynamic{}, handleErr
		}
		if action == retryStop {
			return tl.Dynamic{}, err
		}
	}
	if last == nil {
		last = ErrLifecycle
	}
	return tl.Dynamic{}, last
}

// CallObject executes a compiled tlpack.Object with Managed retry, FLOOD_WAIT,
// DC migration, and reconnect handling.
func (x *Managed) CallObject(ctx context.Context, req *tlpack.Object) (*ObjectResult, error) {
	if x == nil || req == nil || req.Plan() == nil {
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
			if osess, ok := session.(ObjectSession); ok {
				value, callErr := osess.CallObject(ctx, req)
				if callErr == nil {
					return value, nil
				}
				err = callErr
			} else {
				// Fallback for custom RPCSession test doubles implementing Call(tl.Dynamic).
				dyn, callErr := session.Call(ctx, tlpack.ObjectToDynamic(req))
				if callErr == nil {
					reg := x.registry
					if reg == nil {
						reg = schema.BuiltinRegistry()
					}
					obj, convErr := tlpack.DynamicToObject(reg, dyn)
					if convErr == nil {
						return &ObjectResult{object: obj}, nil
					}
					return nil, convErr
				}
				err = callErr
			}
		}
		last = err
		action, handleErr := x.handleCallError(ctx, err, attempt)
		if handleErr != nil {
			return nil, handleErr
		}
		if action == retryStop {
			return nil, err
		}
	}
	if last == nil {
		last = ErrLifecycle
	}
	return nil, last
}

func (x *Managed) InvokeObject(ctx context.Context, name string, fields map[string]tlpack.Value) (*ObjectResult, error) {
	if x == nil || name == "" {
		return nil, ErrLifecycle
	}
	reg := x.ActiveRegistry()
	plan, ok := reg.PlanByName(name)
	if !ok || !plan.Function {
		return nil, fmt.Errorf("%w: unknown method %q", ErrRPC, name)
	}
	obj, err := reg.Build(name, fields)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrParam, err)
	}
	return x.CallObject(ctx, obj)
}

func (x *Managed) InvokeAny(ctx context.Context, name string, params Params) (*ObjectResult, error) {
	if x == nil || name == "" {
		return nil, ErrLifecycle
	}
	reg := x.ActiveRegistry()
	plan, ok := reg.PlanByName(name)
	if !ok || !plan.Function {
		return nil, fmt.Errorf("%w: unknown method %q", ErrRPC, name)
	}
	obj, err := reg.BuildAny(name, map[string]any(params))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrParam, err)
	}
	return x.CallObject(ctx, obj)
}

func (x *Managed) AuthorizeBot(ctx context.Context, token []byte) (*ObjectResult, error) {
	if x == nil || len(token) == 0 {
		return nil, ErrLifecycle
	}
	cfg := x.Config()
	defer clear(cfg.AuthKey)
	defer clear(cfg.APIHash)
	if cfg.APIID <= 0 || len(cfg.APIHash) == 0 {
		return nil, ErrLifecycle
	}
	reg := x.ActiveRegistry()
	req, err := views.AuthImportBotAuthorization(reg, int32(cfg.APIID), string(cfg.APIHash), string(token))
	if err != nil {
		return nil, err
	}
	return x.CallObject(ctx, req)
}

func (x *Managed) GetMeUser(ctx context.Context) (views.User, error) {
	reg := x.ActiveRegistry()
	self, err := views.InputUserSelf(reg)
	if err != nil {
		return views.User{}, err
	}
	req, err := views.UsersGetUsers(reg, self)
	if err != nil {
		return views.User{}, err
	}
	res, err := x.CallObject(ctx, req)
	if err != nil {
		return views.User{}, err
	}
	list := res.List()
	if len(list) == 0 {
		return views.User{}, ErrRPC
	}
	obj, ok := list[0].Object()
	if !ok {
		return views.User{}, ErrRPC
	}
	user, ok := views.UserOf(obj)
	if !ok {
		return views.User{}, ErrRPC
	}
	return user, nil
}

func (x *Managed) GetConfig(ctx context.Context) (views.Config, error) {
	reg := x.ActiveRegistry()
	req, err := views.HelpGetConfig(reg)
	if err != nil {
		return views.Config{}, err
	}
	res, err := x.CallObject(ctx, req)
	if err != nil {
		return views.Config{}, err
	}
	cfg, ok := views.ConfigOf(res.Object())
	if !ok {
		return views.Config{}, ErrRPC
	}
	return cfg, nil
}

func (x *Managed) ExportAuthorization(ctx context.Context, targetDC int) (views.ExportedAuthorization, error) {
	if targetDC <= 0 {
		return views.ExportedAuthorization{}, ErrParam
	}
	reg := x.ActiveRegistry()
	req, err := views.AuthExportAuthorization(reg, int32(targetDC))
	if err != nil {
		return views.ExportedAuthorization{}, err
	}
	res, err := x.CallObject(ctx, req)
	if err != nil {
		return views.ExportedAuthorization{}, err
	}
	exp, ok := views.ExportedAuthorizationOf(res.Object())
	if !ok {
		return views.ExportedAuthorization{}, ErrRPC
	}
	return exp, nil
}

type retryAction uint8

const (
	retryContinue retryAction = iota
	retryStop
)

func (x *Managed) handleCallError(ctx context.Context, err error, attempt int) (retryAction, error) {
	var rpc *RPCError
	if errors.As(err, &rpc) {
		if rpc.MigrateDC > 0 && x.resolve != nil {
			if migErr := x.migrate(ctx, rpc.MigrateDC); migErr != nil {
				return retryStop, migErr
			}
			return retryContinue, nil
		}
		if rpc.FloodWait > 0 {
			wait := time.Duration(rpc.FloodWait) * time.Second
			if x.policy.MaxFloodWait == 0 || wait > x.policy.MaxFloodWait {
				return retryStop, err
			}
			if waitContext(ctx, wait) != nil {
				return retryStop, ctx.Err()
			}
			return retryContinue, nil
		}
		return retryStop, err
	}
	x.drop()
	if attempt+1 < x.policy.MaxAttempts && x.policy.Backoff != 0 {
		if waitContext(ctx, x.policy.Backoff) != nil {
			return retryStop, ctx.Err()
		}
	}
	return retryContinue, nil
}

func (x *Managed) SetSchema(value *tl.Schema, layer int) error {
	if x == nil || value == nil || layer <= 0 {
		return ErrLifecycle
	}
	reg, err := tlpack.Compile(value.Declarations())
	if err != nil {
		return err
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.closed {
		return ErrLifecycle
	}
	x.schema = value
	x.registry = reg
	x.layer = layer
	if client, ok := x.session.(*Client); ok {
		return client.SetSchema(value, layer)
	}
	return nil
}

func (x *Managed) SetRegistry(reg *tlpack.Registry, layer int) error {
	if x == nil || reg == nil || layer <= 0 {
		return ErrLifecycle
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.closed {
		return ErrLifecycle
	}
	x.registry = reg
	x.layer = layer
	if client, ok := x.session.(*Client); ok {
		return client.SetRegistry(reg, layer)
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

func (x *Managed) PollPush(ctx context.Context) error {
	if x == nil || ctx == nil {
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
	if c, ok := session.(*Client); ok {
		if err := c.PollPush(ctx); err != nil {
			x.drop()
			return err
		}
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
	// Managed applies schema once via Connect/SyncSchema/SetSchema; avoid
	// repeating network schema fetch on every redial.
	config.Schema = nil
	defer clear(config.AuthKey)
	defer clear(config.APIHash)
	session, err := x.dial(ctx, config)
	if err != nil {
		return nil, err
	}
	if c, ok := session.(*Client); ok {
		if x.schema != nil && x.layer > 0 {
			_ = c.SetSchema(x.schema, x.layer)
		} else if x.registry != nil && x.layer > 0 {
			_ = c.SetRegistry(x.registry, x.layer)
		}
		if x.onUpdate != nil {
			c.OnUpdate(x.onUpdate)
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
	if !hasDialTarget(next) || len(next.AuthKey) != 256 {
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
	if value.Proxy != nil {
		p := *value.Proxy
		p.Secret = append([]byte(nil), value.Proxy.Secret...)
		result.Proxy = &p
	}
	if value.WS != nil {
		w := *value.WS
		result.WS = &w
	}
	if value.Schema != nil {
		s := *value.Schema
		result.Schema = &s
	}
	return result
}
