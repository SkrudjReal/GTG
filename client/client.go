package client

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/i-execute/GTG/internal/bootstrap"
	"github.com/i-execute/GTG/schema"
	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
	"github.com/i-execute/GTG/views"
)

var ErrRPC = errors.New("gtg: RPC response rejected")

type Transport uint8

const (
	Abridged Transport = iota
	Intermediate
	PaddedIntermediate
)

type ProxyConfig struct {
	Address string
	Secret  []byte
	Padded  bool
}

type Config struct {
	Endpoint      string
	Transport     Transport
	AuthKey       []byte
	ServerSalt    [8]byte
	TimeOffset    int64
	APIID         int
	APIHash       []byte
	DeviceModel   string
	SystemVersion string
	AppVersion    string
	Language      string
	DC            int
	Proxy         *ProxyConfig
	WS            *WSConfig
	// Schema optionally configures automatic schema fetching/loading before
	// initialization (ModePinned, ModeTrack, ModeOffline with fallback).
	Schema *schema.ResolveOptions
}

type WSConfig struct {
	DC int
}

type RPCError struct {
	Code      int
	Message   string
	FloodWait int
	MigrateDC int
}

func (x *RPCError) Error() string {
	if x == nil {
		return ""
	}
	return fmt.Sprintf("gtg: RPC %d %s", x.Code, x.Message)
}

type Client struct {
	mu            sync.Mutex
	session       *bootstrap.EncryptedSession
	schema        atomic.Pointer[tl.Schema]
	registry      atomic.Pointer[tlpack.Registry]
	layer         atomic.Int32
	onUpdate      atomic.Pointer[func(*tlpack.Object)]
	apiID         int
	apiHash       []byte
	deviceModel   string
	systemVersion string
	appVersion    string
	language      string
	initialized   bool
}

func Dial(ctx context.Context, config Config) (*Client, error) {
	if len(config.AuthKey) != 256 {
		return nil, ErrRPC
	}
	var session *bootstrap.EncryptedSession
	var err error
	if config.Proxy != nil {
		if config.DC == 0 {
			return nil, ErrRPC
		}
		proxyConfig := bootstrap.ProxyOptions{Address: config.Proxy.Address, Secret: config.Proxy.Secret, DC: config.DC, Padded: config.Proxy.Padded}
		session, err = bootstrap.DialProxyExistingAuth(ctx, config.Endpoint, bootstrap.Transport(config.Transport), config.AuthKey, config.ServerSalt, config.TimeOffset, proxyConfig)
	} else if config.WS != nil {
		if config.WS.DC == 0 {
			return nil, ErrRPC
		}
		session, err = bootstrap.DialWebSocketExistingAuth(ctx, config.WS.DC, bootstrap.Transport(config.Transport), config.AuthKey, config.ServerSalt, config.TimeOffset)
	} else {
		if config.Endpoint == "" {
			return nil, ErrRPC
		}
		session, err = bootstrap.DialExistingAuth(ctx, config.Endpoint, bootstrap.Transport(config.Transport), config.AuthKey, config.ServerSalt, config.TimeOffset)
	}
	if err != nil {
		return nil, err
	}
	client := &Client{
		session:       session,
		apiID:         config.APIID,
		apiHash:       append([]byte(nil), config.APIHash...),
		deviceModel:   config.DeviceModel,
		systemVersion: config.SystemVersion,
		appVersion:    config.AppVersion,
		language:      config.Language,
	}
	client.schema.Store(schema.Builtin())
	client.registry.Store(schema.BuiltinRegistry())
	client.layer.Store(int32(schema.BuiltinLayer()))
	if config.Schema != nil {
		if _, err := client.SyncSchema(ctx, *config.Schema); err != nil {
			_ = client.Close()
			return nil, err
		}
	}
	return client, nil
}

// OnUpdate registers a callback invoked whenever unsolicited update objects
// arrive (either piggybacked in RPC containers or via PollPush). Passing nil
// clears the handler.
func (x *Client) OnUpdate(fn func(*tlpack.Object)) {
	if x == nil {
		return
	}
	if fn == nil {
		x.onUpdate.Store(nil)
		return
	}
	x.onUpdate.Store(&fn)
}

func (x *Client) emitPushMessages(messages [][]byte, reg *tlpack.Registry, excludeReqID uint64) {
	cb := x.onUpdate.Load()
	if cb == nil || *cb == nil {
		return
	}
	rpcResult, hasRPC := reg.PlanByName("rpc_result")
	for _, msg := range messages {
		if len(msg) < 4 {
			continue
		}
		cid := binaryLittle(msg[:4])
		if hasRPC && cid == rpcResult.Constructor {
			if excludeReqID != 0 && len(msg) >= 12 && binaryLittle64(msg[4:12]) == excludeReqID {
				continue
			}
			continue
		}
		if isMTProtoServiceCID(cid) {
			continue
		}
		obj, _, err := tlpack.DecodeWith(reg, msg, tlpack.DefaultLimits())
		if err != nil || obj == nil {
			continue
		}
		(*cb)(obj.Copy())
	}
}

func isMTProtoServiceCID(cid uint32) bool {
	switch cid {
	case 0xedab447b, // bad_server_salt
		0xa7eff811, // bad_msg_notification
		0x9ec20908, // new_session_created
		0x62d6b459, // msgs_ack
		0xae500895, // future_salts
		0x347773c5: // pong
		return true
	}
	return false
}

// PollPush checks for server-pushed frames until ctx expires (or 250ms),
// forwarding any decoded update objects to the registered OnUpdate handler.
func (x *Client) PollPush(ctx context.Context) error {
	if x == nil || ctx == nil {
		return ErrRPC
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.session == nil {
		return ErrRPC
	}
	messages, err := x.session.ReadPush(ctx)
	if err != nil {
		return err
	}
	if len(messages) == 0 {
		return nil
	}
	defer clearMessages(messages)
	x.emitPushMessages(messages, x.registryNow(), 0)
	return nil
}

func (x *Client) Close() error {
	if x == nil {
		return nil
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.session == nil {
		return nil
	}
	err := x.session.Close()
	x.session = nil
	clear(x.apiHash)
	x.apiHash = nil
	return err
}

func (x *Client) Ping(id uint64) error {
	if x == nil {
		return ErrRPC
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.session == nil {
		return ErrRPC
	}
	return x.session.Ping(id)
}

func (x *Client) SessionState() (salt [8]byte, offset int64, ok bool) {
	if x == nil {
		return [8]byte{}, 0, false
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.session == nil {
		return [8]byte{}, 0, false
	}
	return x.session.Salt(), x.session.TimeOffset(), true
}

func (x *Client) Call(ctx context.Context, request tl.Dynamic) (tl.Dynamic, error) {
	if x == nil {
		return tl.Dynamic{}, ErrRPC
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.session == nil {
		return tl.Dynamic{}, ErrRPC
	}
	if !x.initialized {
		if err := x.initialize(ctx); err != nil {
			return tl.Dynamic{}, err
		}
	}
	return x.callRaw(ctx, request)
}

func (x *Client) initialize(ctx context.Context) error {
	if x.apiID <= 0 || x.apiID > math.MaxInt32 {
		return ErrRPC
	}
	device := x.deviceModel
	if device == "" {
		device = "GTG"
	}
	system := x.systemVersion
	if system == "" {
		system = "Go"
	}
	version := x.appVersion
	if version == "" {
		version = "0.2"
	}
	language := x.language
	if language == "" {
		language = "en"
	}
	reg := x.registryNow()
	query, err := views.HelpGetConfig(reg)
	if err != nil {
		return err
	}
	connection, err := views.InitConnection(reg, int32(x.apiID), device, system, version, language, query)
	if err != nil {
		return err
	}
	wrapped, err := views.InvokeWithLayer(reg, int32(x.ActiveLayer()), connection)
	if err != nil {
		return err
	}
	_, err = x.callObjectLocked(ctx, reg, wrapped)
	if err == nil {
		x.initialized = true
	}
	return err
}

func (x *Client) AuthorizeBot(ctx context.Context, token []byte) (tl.Dynamic, error) {
	if x == nil || len(token) == 0 {
		return tl.Dynamic{}, ErrRPC
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.session == nil || len(x.apiHash) == 0 {
		return tl.Dynamic{}, ErrRPC
	}
	if !x.initialized {
		if err := x.initialize(ctx); err != nil {
			return tl.Dynamic{}, err
		}
	}
	if x.apiID <= 0 || x.apiID > math.MaxInt32 {
		return tl.Dynamic{}, ErrRPC
	}
	reg := x.registryNow()
	req, err := views.AuthImportBotAuthorization(reg, int32(x.apiID), string(x.apiHash), string(token))
	if err != nil {
		return tl.Dynamic{}, err
	}
	res, err := x.callObjectLocked(ctx, reg, req)
	if err != nil {
		return tl.Dynamic{}, err
	}
	clear(x.apiHash)
	x.apiHash = nil
	return res.Dynamic(), nil
}

func (x *Client) GetMe(ctx context.Context) (tl.Dynamic, error) {
	reg := x.registryNow()
	self, err := views.InputUserSelf(reg)
	if err != nil {
		return tl.Dynamic{}, err
	}
	req, err := views.UsersGetFullUser(reg, self)
	if err != nil {
		return tl.Dynamic{}, err
	}
	res, err := x.CallObject(ctx, req)
	if err != nil {
		return tl.Dynamic{}, err
	}
	return res.Dynamic(), nil
}

// GetMeUser fetches the current account via users.getUsers(inputUserSelf)
// and returns it as a typed views.User.
func (x *Client) GetMeUser(ctx context.Context) (views.User, error) {
	reg := x.registryNow()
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

// GetConfig fetches help.getConfig and returns a typed views.Config.
func (x *Client) GetConfig(ctx context.Context) (views.Config, error) {
	reg := x.registryNow()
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

// ExportAuthorization exports authorization bytes for migrating/opening a lane
// on targetDC.
func (x *Client) ExportAuthorization(ctx context.Context, targetDC int) (views.ExportedAuthorization, error) {
	if targetDC <= 0 {
		return views.ExportedAuthorization{}, ErrParam
	}
	reg := x.registryNow()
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

// ImportAuthorization imports exported authorization bytes on this connection.
func (x *Client) ImportAuthorization(ctx context.Context, id int64, data []byte) (views.Authorization, error) {
	if id == 0 || len(data) == 0 {
		return views.Authorization{}, ErrParam
	}
	reg := x.registryNow()
	req, err := views.AuthImportAuthorization(reg, id, data)
	if err != nil {
		return views.Authorization{}, err
	}
	res, err := x.CallObject(ctx, req)
	if err != nil {
		return views.Authorization{}, err
	}
	authz, ok := views.AuthorizationOf(res.Object())
	if !ok {
		return views.Authorization{}, ErrRPC
	}
	return authz, nil
}

func (x *Client) callRaw(ctx context.Context, request tl.Dynamic) (tl.Dynamic, error) {
	encoded, err := x.schemaNow().Encode(request)
	if err != nil {
		return tl.Dynamic{}, err
	}
	requestID, messages, err := x.session.Exchange(ctx, encoded)
	if err != nil {
		return tl.Dynamic{}, err
	}
	defer clearMessages(messages)
	x.emitPushMessages(messages, x.registryNow(), requestID)
	expect := ""
	if declaration, ok := x.schemaNow().Declaration(request.Name); ok {
		expect = declaration.Result
	}
	for _, message := range messages {
		response, matched, err := x.decodeRPCResult(message, requestID, expect)
		if err != nil {
			return tl.Dynamic{}, err
		}
		if matched {
			return response, nil
		}
	}
	return tl.Dynamic{}, fmt.Errorf("%w: response did not match request", ErrRPC)
}

func (x *Client) decodeRPCResult(message []byte, requestID uint64, expect string) (tl.Dynamic, bool, error) {
	result, ok := x.schemaNow().Declaration("rpc_result")
	if !ok || len(message) < 12 || binaryLittle(message[:4]) != result.Constructor {
		return tl.Dynamic{}, false, nil
	}
	if binaryLittle64(message[4:12]) != requestID {
		return tl.Dynamic{}, false, nil
	}
	return x.decodeResult(message[12:], expect)
}

func (x *Client) decodeResult(data []byte, expect string) (tl.Dynamic, bool, error) {
	gzipPacked, hasGzip := x.schemaNow().Declaration("gzip_packed")
	if hasGzip && len(data) >= 4 && binaryLittle(data[:4]) == gzipPacked.Constructor {
		packed, err := tlBytes(data[4:])
		if err != nil {
			return tl.Dynamic{}, true, ErrRPC
		}
		plain, err := unpackGzip(packed)
		clear(packed)
		if err != nil {
			return tl.Dynamic{}, true, ErrRPC
		}
		defer clear(plain)
		return x.decodeResult(plain, expect)
	}
	value, unknown, err := x.schemaNow().DecodeExpect(data, expect)
	if err != nil {
		return tl.Dynamic{}, true, fmt.Errorf("%w: cannot decode %q: %v", ErrRPC, expect, err)
	}
	if unknown != nil {
		name := expect
		if name == "" {
			name = "unknown"
		}
		return tl.Dynamic{Name: name, Fields: map[string]any{
			"_":    "unknownConstructor",
			"_cid": unknown.Constructor,
			"_raw": append([]byte(nil), unknown.Data...),
		}}, true, nil
	}
	decoded, ok := value.(tl.Dynamic)
	if !ok {
		items, ok := value.([]any)
		if !ok {
			return tl.Dynamic{}, true, fmt.Errorf("%w: decode %q did not produce dynamic or item list", ErrRPC, expect)
		}
		return tl.Dynamic{Name: expect, Fields: map[string]any{"items": items}}, true, nil
	}
	if decoded.Name == "rpc_error" {
		code, ok := decoded.Fields["error_code"].(int32)
		if !ok {
			return tl.Dynamic{}, true, fmt.Errorf("%w: rpc_error code did not decode (expect %q)", ErrRPC, expect)
		}
		message, ok := decoded.Fields["error_message"].(string)
		if !ok {
			return tl.Dynamic{}, true, fmt.Errorf("%w: rpc_error message did not decode (expect %q)", ErrRPC, expect)
		}
		return tl.Dynamic{}, true, parseRPCError(int(code), message)
	}
	return decoded, true, nil
}

func parseRPCError(code int, message string) error {
	result := &RPCError{Code: code, Message: message}
	for _, prefix := range []string{"FLOOD_WAIT_", "SLOWMODE_WAIT_"} {
		if strings.HasPrefix(message, prefix) {
			result.FloodWait, _ = strconv.Atoi(strings.TrimPrefix(message, prefix))
			return result
		}
	}
	for _, prefix := range []string{"PHONE_MIGRATE_", "NETWORK_MIGRATE_", "USER_MIGRATE_", "BOT_MIGRATE_", "FILE_MIGRATE_"} {
		if strings.HasPrefix(message, prefix) {
			result.MigrateDC, _ = strconv.Atoi(strings.TrimPrefix(message, prefix))
			return result
		}
	}
	return result
}

func unpackGzip(data []byte) ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return io.ReadAll(io.LimitReader(reader, 16<<20))
}

func tlBytes(data []byte) ([]byte, error) {
	if len(data) < 1 {
		return nil, ErrRPC
	}
	length := int(data[0])
	header := 1
	position := 1
	if length == 254 {
		if len(data) < 4 {
			return nil, ErrRPC
		}
		length = int(data[1]) | int(data[2])<<8 | int(data[3])<<16
		header = 4
		position = 4
	} else if length == 255 {
		return nil, ErrRPC
	}
	padding := (4 - (length+header)&3) & 3
	if length < 0 || len(data) != header+length+padding {
		return nil, ErrRPC
	}
	for _, value := range data[position+length:] {
		if value != 0 {
			return nil, ErrRPC
		}
	}
	return append([]byte(nil), data[position:position+length]...), nil
}

func binaryLittle(data []byte) uint32 {
	return uint32(data[0]) | uint32(data[1])<<8 | uint32(data[2])<<16 | uint32(data[3])<<24
}

func binaryLittle64(data []byte) uint64 {
	return uint64(binaryLittle(data)) | uint64(binaryLittle(data[4:]))<<32
}

func clearMessages(messages [][]byte) {
	for _, message := range messages {
		clear(message)
	}
}
