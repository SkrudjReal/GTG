package api

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"math"
	"strings"

	"github.com/i-execute/GTG/entities"
	"github.com/i-execute/GTG/tlpack"
)

var ErrAPI = errors.New("gtg: invalid API request")

type ObjectInvoker interface {
	CallObject(ctx context.Context, name string, fields map[string]tlpack.Value) (*tlpack.Object, error)
}

type Client struct {
	invoke   ObjectInvoker
	entities *entities.Cache
}

func New(invoke ObjectInvoker) (*Client, error) {
	return NewWithEntities(invoke, nil)
}

func NewWithEntities(invoke ObjectInvoker, cache *entities.Cache) (*Client, error) {
	if invoke == nil {
		return nil, ErrAPI
	}
	return &Client{invoke: invoke, entities: cache}, nil
}

func EscapeMarkdownV2(value string) string {
	return strings.NewReplacer("_", "\\_", "*", "\\*", "[", "\\[", "]", "\\]", "(", "\\(", ")", "\\)", "~", "\\~", "`", "\\`", ">", "\\>", "#", "\\#", "+", "\\+", "-", "\\-", "=", "\\=", "|", "\\|", "{", "\\{", "}", "\\}", ".", "\\.", "!", "\\!").Replace(value)
}

func registryObject(name string) (*tlpack.Object, error) {
	reg := tlpack.Current()
	if reg == nil {
		return nil, ErrAPI
	}
	plan, ok := reg.PlanByName(name)
	if !ok {
		return nil, ErrAPI
	}
	return tlpack.NewObject(plan), nil
}

func (x *Client) SendSaved(ctx context.Context, text string) (*tlpack.Object, error) {
	peer, err := registryObject("inputPeerSelf")
	if err != nil {
		return nil, err
	}
	return x.send(ctx, peer, text)
}

func (x *Client) SendTo(ctx context.Context, id int64, text string) (*tlpack.Object, error) {
	if x == nil || x.entities == nil {
		return nil, ErrAPI
	}
	entity, ok := x.entities.GetID(id)
	if !ok {
		return nil, ErrAPI
	}
	peer, err := entities.InputPeerObject(entity)
	if err != nil {
		return nil, ErrAPI
	}
	return x.send(ctx, peer, text)
}

func (x *Client) SendToUsername(ctx context.Context, username, text string) (*tlpack.Object, error) {
	if x == nil || x.entities == nil {
		return nil, ErrAPI
	}
	entity, ok := x.entities.GetUsername(username)
	var peer *tlpack.Object
	if ok {
		converted, err := entities.InputPeerObject(entity)
		if err != nil {
			return nil, ErrAPI
		}
		peer = converted
	} else {
		resolved, err := x.ResolveUsername(ctx, username)
		if err != nil {
			return nil, err
		}
		peer = resolved
	}
	return x.send(ctx, peer, text)
}

func (x *Client) ResolveUsername(ctx context.Context, username string) (*tlpack.Object, error) {
	if x == nil || x.invoke == nil || x.entities == nil || strings.TrimSpace(username) == "" {
		return nil, ErrAPI
	}
	value, err := x.invoke.CallObject(ctx, "contacts.resolveUsername", map[string]tlpack.Value{
		"username": tlpack.VString(username),
	})
	if err != nil {
		return nil, err
	}
	if err := x.entities.IngestObject(value); err != nil {
		return nil, err
	}
	entity, ok := x.entities.GetUsername(username)
	if !ok {
		return nil, ErrAPI
	}
	peer, err := entities.InputPeerObject(entity)
	if err != nil {
		return nil, ErrAPI
	}
	return peer, nil
}

func (x *Client) SavedHistory(ctx context.Context, offsetID, limit int) (*tlpack.Object, error) {
	if x == nil || x.invoke == nil || offsetID < 0 || offsetID > math.MaxInt32 || limit < 1 || limit > 100 {
		return nil, ErrAPI
	}
	peer, err := registryObject("inputPeerSelf")
	if err != nil {
		return nil, err
	}
	return x.invoke.CallObject(ctx, "messages.getHistory", map[string]tlpack.Value{
		"peer":        tlpack.VObject(peer),
		"offset_id":   tlpack.VInt32(int32(offsetID)),
		"offset_date": tlpack.VInt32(0),
		"add_offset":  tlpack.VInt32(0),
		"limit":       tlpack.VInt32(int32(limit)),
		"max_id":      tlpack.VInt32(0),
		"min_id":      tlpack.VInt32(0),
		"hash":        tlpack.VInt64(0),
	})
}

func (x *Client) Dialogs(ctx context.Context, limit int) (*tlpack.Object, error) {
	if x == nil || x.invoke == nil || limit < 1 || limit > 100 {
		return nil, ErrAPI
	}
	peer, err := registryObject("inputPeerEmpty")
	if err != nil {
		return nil, err
	}
	return x.invoke.CallObject(ctx, "messages.getDialogs", map[string]tlpack.Value{
		"offset_date": tlpack.VInt32(0),
		"offset_id":   tlpack.VInt32(0),
		"offset_peer": tlpack.VObject(peer),
		"limit":       tlpack.VInt32(int32(limit)),
		"hash":        tlpack.VInt64(0),
	})
}

func (x *Client) send(ctx context.Context, peer *tlpack.Object, text string) (*tlpack.Object, error) {
	if x == nil || x.invoke == nil || peer == nil || text == "" {
		return nil, ErrAPI
	}
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, err
	}
	randomID := int64(binary.LittleEndian.Uint64(raw[:]))
	clear(raw[:])
	return x.invoke.CallObject(ctx, "messages.sendMessage", map[string]tlpack.Value{
		"peer":      tlpack.VObject(peer),
		"message":   tlpack.VString(text),
		"random_id": tlpack.VInt64(randomID),
	})
}
