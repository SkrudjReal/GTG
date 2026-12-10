package gtg

import (
	"context"
	"errors"
	"strings"

	"github.com/i-execute/GTG/botapi"
	"github.com/i-execute/GTG/client"
	"github.com/i-execute/GTG/runtime"
	"github.com/i-execute/GTG/schema"
	"github.com/i-execute/GTG/tlpack"
	"github.com/i-execute/GTG/views"
)

var ErrConfig = errors.New("gtg: client configuration rejected")

type Transport uint8

const (
	MTProto Transport = 1
	BotAPI  Transport = 2
)

// Caller is the dynamic-first MTProto RPC interface implemented by both
// *client.Client and *client.Managed.
type Caller interface {
	CallObject(context.Context, *tlpack.Object) (*client.ObjectResult, error)
	InvokeAny(context.Context, string, client.Params) (*client.ObjectResult, error)
	ActiveRegistry() *tlpack.Registry
	Close() error
}

type BotOption func(*botConfig) error
type UserOption func(*userConfig) error

type botConfig struct {
	caller    Caller
	botAPI    *botapi.Client
	transport Transport
	token     string
	apiID     int
	apiHash   string
}

type userConfig struct {
	caller Caller
}

type Bot struct {
	transport Transport
	caller    Caller
	botAPI    *botapi.Client
	token     string
	apiID     int
	apiHash   string
}

type User struct {
	caller Caller
}

func WithTransport(value Transport) BotOption {
	return func(config *botConfig) error {
		if value != MTProto && value != BotAPI {
			return ErrConfig
		}
		config.transport = value
		return nil
	}
}

func WithMTProto(value Caller) BotOption {
	return func(config *botConfig) error {
		if value == nil {
			return ErrConfig
		}
		config.caller = value
		return nil
	}
}

func WithBotAPI(value *botapi.Client) BotOption {
	return func(config *botConfig) error {
		if value == nil {
			return ErrConfig
		}
		config.botAPI = value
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

func WithUserMTProto(value Caller) UserOption {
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
	switch config.transport {
	case MTProto:
		if config.caller == nil || config.token == "" || config.apiID <= 0 || config.apiHash == "" {
			return nil, ErrConfig
		}
	case BotAPI:
		if config.botAPI == nil {
			if config.token == "" {
				return nil, ErrConfig
			}
			bc, err := botapi.New(config.token)
			if err != nil {
				return nil, err
			}
			config.botAPI = bc
		}
	default:
		return nil, ErrConfig
	}
	return &Bot{
		transport: config.transport,
		caller:    config.caller,
		botAPI:    config.botAPI,
		token:     config.token,
		apiID:     config.apiID,
		apiHash:   config.apiHash,
	}, nil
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

func (x *Bot) registry() *tlpack.Registry {
	if x != nil && x.caller != nil {
		if reg := x.caller.ActiveRegistry(); reg != nil {
			return reg
		}
	}
	return schema.BuiltinRegistry()
}

func (x *User) registry() *tlpack.Registry {
	if x != nil && x.caller != nil {
		if reg := x.caller.ActiveRegistry(); reg != nil {
			return reg
		}
	}
	return schema.BuiltinRegistry()
}

// Authorize imports the bot token over MTProto, or validates the Bot API token
// via getMe when running on BotAPI transport.
func (x *Bot) Authorize(ctx context.Context) (*client.ObjectResult, error) {
	if x == nil || ctx == nil {
		return nil, ErrConfig
	}
	if x.transport == BotAPI {
		if x.botAPI == nil {
			return nil, ErrConfig
		}
		_, err := x.botAPI.Call(ctx, "getMe", botapi.Params{})
		return nil, err
	}
	req, err := views.AuthImportBotAuthorization(x.registry(), int32(x.apiID), x.apiHash, x.token)
	if err != nil {
		return nil, err
	}
	return x.caller.CallObject(ctx, req)
}

func (x *Bot) GetMe(ctx context.Context) (*client.ObjectResult, error) {
	if x == nil || ctx == nil || x.caller == nil {
		return nil, ErrConfig
	}
	req, err := selfRequest(x.registry())
	if err != nil {
		return nil, err
	}
	return x.caller.CallObject(ctx, req)
}

func (x *Bot) GetMeBotAPI(ctx context.Context) (botapi.Object, error) {
	if x == nil || ctx == nil || x.botAPI == nil {
		return nil, ErrConfig
	}
	res, err := x.botAPI.Call(ctx, "getMe", botapi.Params{})
	if err != nil {
		return nil, err
	}
	return res.Object()
}

func (x *User) GetMe(ctx context.Context) (*client.ObjectResult, error) {
	if x == nil || ctx == nil || x.caller == nil {
		return nil, ErrConfig
	}
	req, err := selfRequest(x.registry())
	if err != nil {
		return nil, err
	}
	return x.caller.CallObject(ctx, req)
}

func (x *User) GetMeUser(ctx context.Context) (views.User, error) {
	res, err := x.GetMe(ctx)
	if err != nil {
		return views.User{}, err
	}
	list := res.List()
	if len(list) == 0 {
		return views.User{}, client.ErrRPC
	}
	obj, ok := list[0].Object()
	if !ok {
		return views.User{}, client.ErrRPC
	}
	user, ok := views.UserOf(obj)
	if !ok {
		return views.User{}, client.ErrRPC
	}
	return user, nil
}

func selfRequest(reg *tlpack.Registry) (*tlpack.Object, error) {
	self, err := views.InputUserSelf(reg)
	if err != nil {
		return nil, err
	}
	return views.UsersGetUsers(reg, self)
}

func (x *Bot) Call(ctx context.Context, req *tlpack.Object) (*client.ObjectResult, error) {
	if x == nil || req == nil || x.caller == nil {
		return nil, ErrConfig
	}
	return x.caller.CallObject(ctx, req)
}

func (x *Bot) Invoke(ctx context.Context, method string, params client.Params) (*client.ObjectResult, error) {
	if x == nil || method == "" || x.caller == nil {
		return nil, ErrConfig
	}
	return x.caller.InvokeAny(ctx, method, params)
}

func (x *Bot) CallBotAPI(ctx context.Context, method string, params botapi.Params) (botapi.Result, error) {
	if x == nil || method == "" || x.botAPI == nil {
		return botapi.Result{}, ErrConfig
	}
	return x.botAPI.Call(ctx, method, params)
}

func (x *User) Call(ctx context.Context, req *tlpack.Object) (*client.ObjectResult, error) {
	if x == nil || req == nil || x.caller == nil {
		return nil, ErrConfig
	}
	return x.caller.CallObject(ctx, req)
}

func (x *User) Invoke(ctx context.Context, method string, params client.Params) (*client.ObjectResult, error) {
	if x == nil || method == "" || x.caller == nil {
		return nil, ErrConfig
	}
	return x.caller.InvokeAny(ctx, method, params)
}

func (x *Bot) Send(ctx context.Context, peer *tlpack.Object, text runtime.FormattedText) (*client.ObjectResult, error) {
	if x == nil || peer == nil || text.Text == "" || x.caller == nil {
		return nil, ErrConfig
	}
	req, err := views.MessagesSendMessage(x.registry(), peer, text.Text, views.SendMessageOptions{})
	if err != nil {
		return nil, err
	}
	return x.caller.CallObject(ctx, req)
}

func (x *Bot) Edit(ctx context.Context, peer *tlpack.Object, messageID int32, text runtime.FormattedText) (*client.ObjectResult, error) {
	if x == nil || peer == nil || messageID <= 0 || text.Text == "" || x.caller == nil {
		return nil, ErrConfig
	}
	req, err := views.MessagesEditMessage(x.registry(), peer, messageID, text.Text, nil)
	if err != nil {
		return nil, err
	}
	return x.caller.CallObject(ctx, req)
}

func (x *Bot) Delete(ctx context.Context, revoke bool, messageIDs ...int32) (*client.ObjectResult, error) {
	if x == nil || len(messageIDs) == 0 || x.caller == nil {
		return nil, ErrConfig
	}
	req, err := views.MessagesDeleteMessages(x.registry(), revoke, messageIDs...)
	if err != nil {
		return nil, err
	}
	return x.caller.CallObject(ctx, req)
}

func (x *User) Send(ctx context.Context, peer *tlpack.Object, text runtime.FormattedText) (*client.ObjectResult, error) {
	if x == nil || peer == nil || text.Text == "" || x.caller == nil {
		return nil, ErrConfig
	}
	req, err := views.MessagesSendMessage(x.registry(), peer, text.Text, views.SendMessageOptions{})
	if err != nil {
		return nil, err
	}
	return x.caller.CallObject(ctx, req)
}

func (x *User) SendSaved(ctx context.Context, text runtime.FormattedText) (*client.ObjectResult, error) {
	if x == nil || text.Text == "" || x.caller == nil {
		return nil, ErrConfig
	}
	peer, err := views.InputPeerSelf(x.registry())
	if err != nil {
		return nil, err
	}
	return x.Send(ctx, peer, text)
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
