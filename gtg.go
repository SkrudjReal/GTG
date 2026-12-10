package gtg

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"strings"
	"sync/atomic"

	"github.com/i-execute/GTG/runtime"
	"github.com/i-execute/GTG/schema"
	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
)

var ErrConfig = errors.New("gtg: client configuration rejected")

type Transport uint8

const MTProto Transport = 1

type ObjectInvoker interface {
	CallObject(context.Context, string, map[string]tlpack.Value) (*tlpack.Object, error)
	Close() error
}

type BotOption func(*botConfig) error
type UserOption func(*userConfig) error

type botConfig struct {
	caller    ObjectInvoker
	transport Transport
	token     string
	apiID     int
	apiHash   string
}

type userConfig struct{ caller ObjectInvoker }

type Bot struct {
	caller  ObjectInvoker
	token   string
	apiID   int
	apiHash string
}

type User struct{ caller ObjectInvoker }

func WithTransport(value Transport) BotOption {
	return func(config *botConfig) error {
		if value != MTProto {
			return ErrConfig
		}
		config.transport = value
		return nil
	}
}

func WithMTProto(value ObjectInvoker) BotOption {
	return func(config *botConfig) error {
		if value == nil {
			return ErrConfig
		}
		config.caller = value
		return nil
	}
}

func WithBotToken(value string) BotOption {
	return func(config *botConfig) error {
		if value == "" || strings.ContainsAny(value, " \t\r\n") {
			return ErrConfig
		}
		config.token = value
		return nil
	}
}

func WithAPI(identifier int, hash string) BotOption {
	return func(config *botConfig) error {
		if identifier <= 0 || hash == "" {
			return ErrConfig
		}
		config.apiID = identifier
		config.apiHash = hash
		return nil
	}
}

func WithUserMTProto(value ObjectInvoker) UserOption {
	return func(config *userConfig) error {
		if value == nil {
			return ErrConfig
		}
		config.caller = value
		return nil
	}
}

func NewBot(options ...BotOption) (*Bot, error) {
	config := botConfig{}
	for _, option := range options {
		if option == nil {
			return nil, ErrConfig
		}
		if err := option(&config); err != nil {
			return nil, err
		}
	}
	if config.transport != MTProto || config.caller == nil || config.token == "" || config.apiID <= 0 || config.apiHash == "" {
		return nil, ErrConfig
	}
	return &Bot{caller: config.caller, token: config.token, apiID: config.apiID, apiHash: config.apiHash}, nil
}

func NewUser(options ...UserOption) (*User, error) {
	config := userConfig{}
	for _, option := range options {
		if option == nil {
			return nil, ErrConfig
		}
		if err := option(&config); err != nil {
			return nil, err
		}
	}
	if config.caller == nil {
		return nil, ErrConfig
	}
	return &User{caller: config.caller}, nil
}

func (x *Bot) Authorize(ctx context.Context) (*tlpack.Object, error) {
	if x == nil || ctx == nil {
		return nil, ErrConfig
	}
	return x.caller.CallObject(ctx, "auth.importBotAuthorization", map[string]tlpack.Value{
		"api_id":         tlpack.VInt32(int32(x.apiID)),
		"api_hash":       tlpack.VString(x.apiHash),
		"bot_auth_token": tlpack.VString(x.token),
	})
}

func (x *Bot) GetMe(ctx context.Context) (*tlpack.Object, error) {
	if x == nil || ctx == nil {
		return nil, ErrConfig
	}
	name, fields, err := selfRequest()
	if err != nil {
		return nil, err
	}
	return x.caller.CallObject(ctx, name, fields)
}

func (x *User) GetMe(ctx context.Context) (*tlpack.Object, error) {
	if x == nil || ctx == nil {
		return nil, ErrConfig
	}
	name, fields, err := selfRequest()
	if err != nil {
		return nil, err
	}
	return x.caller.CallObject(ctx, name, fields)
}

var objectRegistry atomic.Pointer[tlpack.Registry]

func currentRegistry() (*tlpack.Registry, error) {
	if reg := tlpack.Current(); reg != nil {
		return reg, nil
	}
	if reg := objectRegistry.Load(); reg != nil {
		return reg, nil
	}
	reg, err := tlpack.Compile(schema.BuiltinSchema().Declarations())
	if err != nil {
		return nil, err
	}
	objectRegistry.Store(reg)
	return reg, nil
}

func selfRequest() (string, map[string]tlpack.Value, error) {
	reg, err := currentRegistry()
	if err != nil {
		return "", nil, err
	}
	self, err := tlpack.FromDynamic(reg, tl.Dynamic{Name: "inputUserSelf", Fields: map[string]any{}})
	if err != nil {
		return "", nil, err
	}
	return "users.getUsers", map[string]tlpack.Value{
		"id": tlpack.VList([]tlpack.Value{tlpack.VObject(self)}),
	}, nil
}

func (x *Bot) Call(ctx context.Context, name string, fields map[string]tlpack.Value) (*tlpack.Object, error) {
	if x == nil || name == "" {
		return nil, ErrConfig
	}
	return x.caller.CallObject(ctx, name, fields)
}

func (x *User) Call(ctx context.Context, name string, fields map[string]tlpack.Value) (*tlpack.Object, error) {
	if x == nil || name == "" {
		return nil, ErrConfig
	}
	return x.caller.CallObject(ctx, name, fields)
}

func (x *Bot) Send(ctx context.Context, peer tlpack.Value, text runtime.FormattedText) (*tlpack.Object, error) {
	if x == nil || peer.Kind() == tlpack.KindInvalid || text.Text == "" {
		return nil, ErrConfig
	}
	var value [8]byte
	if _, err := rand.Read(value[:]); err != nil {
		return nil, err
	}
	return x.Call(ctx, "messages.sendMessage", map[string]tlpack.Value{
		"peer":      peer,
		"message":   tlpack.VString(text.Text),
		"random_id": tlpack.VInt64(int64(binary.LittleEndian.Uint64(value[:]))),
	})
}

func (x *Bot) Close() error {
	if x == nil || x.caller == nil {
		return nil
	}
	return x.caller.Close()
}

func (x *User) Close() error {
	if x == nil || x.caller == nil {
		return nil
	}
	return x.caller.Close()
}
