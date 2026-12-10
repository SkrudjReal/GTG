package runtime

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/i-execute/GTG/entities"
	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
	"github.com/i-execute/GTG/updates"
)

var ErrMTProto = errors.New("gtg runtime: mtproto rejected")

type MTProtoTransport interface {
	Run(context.Context, Handler) error
	Send(context.Context, int64, FormattedText) error
}

type BotAuthorizer interface {
	AuthorizeBot(context.Context, []byte) (tl.Dynamic, error)
}

type MTProtoCaller interface {
	updates.Caller
	updates.ObjectCaller
}

type MTProtoAdapter struct {
	mu       sync.Mutex
	caller   MTProtoCaller
	state    *updates.State
	cache    *entities.Cache
	interval time.Duration
	running  bool
}

func NewMTProtoAdapter(caller MTProtoCaller, state *updates.State, cache *entities.Cache, interval time.Duration) (*MTProtoAdapter, error) {
	if caller == nil || state == nil || cache == nil || interval < 100*time.Millisecond || interval > time.Minute {
		return nil, ErrMTProto
	}
	return &MTProtoAdapter{caller: caller, state: state, cache: cache, interval: interval}, nil
}

func (x *MTProtoAdapter) AuthorizeBot(ctx context.Context, token []byte) error {
	if x == nil || ctx == nil || len(token) == 0 {
		return ErrMTProto
	}
	authorizer, ok := x.caller.(BotAuthorizer)
	if !ok {
		return ErrTransport
	}
	_, err := authorizer.AuthorizeBot(ctx, token)
	return err
}

func (x *MTProtoAdapter) Run(ctx context.Context, dispatch Handler) error {
	if x == nil || ctx == nil || dispatch == nil {
		return ErrMTProto
	}
	x.mu.Lock()
	if x.running {
		x.mu.Unlock()
		return ErrMTProto
	}
	x.running = true
	x.mu.Unlock()
	defer func() {
		x.mu.Lock()
		x.running = false
		x.mu.Unlock()
	}()
	engine, err := updates.NewTelegramEngine(x.state, x.caller, x.cache, updates.LegacyHandler(func(ctx context.Context, value tl.Dynamic) error {
		updates, err := DecodeMTProtoUpdate(value)
		if err != nil {
			return err
		}
		for index := range updates {
			update := updates[index]
			err := dispatch(ctx, update)
			update.Release()
			if err != nil {
				return err
			}
		}
		return nil
	}))
	if err != nil {
		return err
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := engine.Recover(ctx); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		timer := time.NewTimer(x.interval)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (x *MTProtoAdapter) Send(ctx context.Context, chatID int64, text FormattedText) error {
	if x == nil || ctx == nil || chatID == 0 || text.Text == "" {
		return ErrMTProto
	}
	entity, ok := x.cache.GetID(chatID)
	if !ok {
		return entities.ErrEntity
	}
	peer, err := entities.InputPeerObject(entity)
	if err != nil {
		return entities.ErrEntity
	}
	var randomID [8]byte
	if _, err := rand.Read(randomID[:]); err != nil {
		return err
	}
	fields := map[string]tlpack.Value{
		"peer":      tlpack.VObject(peer),
		"message":   tlpack.VString(text.Text),
		"random_id": tlpack.VInt64(int64(binary.LittleEndian.Uint64(randomID[:]))),
	}
	if len(text.Entities) != 0 {
		converted, err := mtEntitiesObject(text.Entities)
		if err != nil {
			return err
		}
		fields["entities"] = tlpack.VList(converted)
	}
	_, err = x.caller.CallObject(ctx, "messages.sendMessage", fields)
	return err
}

func DecodeMTProtoMessageValue(value tl.Dynamic) *Message {
	return decodeMTProtoMessage(value)
}

func DecodeMTProtoUpdate(value tl.Dynamic) ([]Update, error) {
	switch value.Name {
	case "updateNewMessage", "updateNewChannelMessage", "updateEditMessage", "updateEditChannelMessage":
		message, ok := value.Fields["message"].(tl.Dynamic)
		if !ok {
			return nil, ErrMTProto
		}
		converted := decodeMTProtoMessage(message)
		if converted == nil {
			return nil, ErrMTProto
		}
		update := Update{Transport: TransportMTProto}
		switch value.Name {
		case "updateNewMessage":
			update.Message = converted
		case "updateNewChannelMessage":
			update.ChannelPost = converted
		case "updateEditMessage":
			update.EditedMessage = converted
		case "updateEditChannelMessage":
			update.EditedChannelPost = converted
		}
		update.ID = converted.ID
		return []Update{update}, nil
	case "updateShortMessage":
		message := decodeMTProtoShortMessage(value, false)
		if message == nil {
			return nil, ErrMTProto
		}
		return []Update{{ID: message.ID, Transport: TransportMTProto, Message: message}}, nil
	case "updateShortChatMessage":
		message := decodeMTProtoShortMessage(value, true)
		if message == nil {
			return nil, ErrMTProto
		}
		return []Update{{ID: message.ID, Transport: TransportMTProto, Message: message}}, nil
	case "updateBotCallbackQuery":
		callback := decodeMTProtoCallback(value)
		if callback == nil {
			return nil, ErrMTProto
		}
		return []Update{{Transport: TransportMTProto, CallbackQuery: callback}}, nil
	case "updateDeleteMessages", "updateDeleteChannelMessages":
		update := Update{Transport: TransportMTProto}
		if values, ok := value.Fields["messages"].([]any); ok {
			deleted := make([]int32, 0, len(values))
			for _, item := range values {
				switch typed := item.(type) {
				case int32:
					deleted = append(deleted, typed)
				case int64:
					deleted = append(deleted, int32(typed))
				}
			}
			update.DeletedMessages = deleted
		}
		return []Update{update}, nil
	case "updateMessageReactions":
		update := Update{Transport: TransportMTProto}
		reactions := &MessageReactions{Raw: nil}
		if peer, ok := value.Fields["peer"]; ok {
			reactions.Chat = dynamicChat(peer)
		}
		reactions.MessageID, _ = value.Fields["msg_id"].(int32)
		if payload, ok := value.Fields["reactions"].(tl.Dynamic); ok {
			if results := dynamicList(payload.Fields["results"]); results != nil {
				for _, entry := range results {
					reaction, _ := entry.Fields["reaction"].(tl.Dynamic)
					switch reaction.Name {
					case "reactionEmoji":
						if emoticon, ok := reaction.Fields["emoticon"].([]byte); ok {
							reactions.Emojis = append(reactions.Emojis, string(emoticon))
						}
					case "reactionCustomEmoji":
						reactions.Emojis = append(reactions.Emojis, "custom")
					}
				}
			}
		}
		update.Reactions = reactions
		return []Update{update}, nil
	case "updateChatParticipant", "updateChannelParticipant":
		update := Update{Transport: TransportMTProto}
		member := &ChatMemberUpdate{}
		if chatID, ok := value.Fields["chat_id"]; ok {
			member.Chat.ID, _ = dynamicInt64(chatID)
		}
		if channelID, ok := value.Fields["channel_id"]; ok {
			member.Chat.ID, _ = dynamicInt64(channelID)
		}
		if actor, ok := value.Fields["actor_id"]; ok {
			member.From.ID, _ = dynamicInt64(actor)
		}
		if user, ok := value.Fields["user_id"]; ok {
			member.UserID, _ = dynamicInt64(user)
		}
		if _, ok := value.Fields["new_participant"]; ok {
			member.Joined = true
		}
		if _, ok := value.Fields["prev_participant"]; ok && !member.Joined {
			member.Left = true
		}
		update.ChatMember = member
		return []Update{update}, nil
	case "updateBotInlineQuery":
		query := decodeMTProtoInlineQuery(value)
		if query == nil {
			return nil, ErrMTProto
		}
		return []Update{{Transport: TransportMTProto, InlineQuery: query}}, nil
	default:
		return nil, nil
	}
}

func decodeMTProtoMessage(value tl.Dynamic) *Message {
	identifier, ok := dynamicInt64(value.Fields["id"])
	if !ok || identifier <= 0 {
		return nil
	}
	chat := dynamicChat(value.Fields["peer_id"])
	if chat.ID == 0 {
		return nil
	}
	text, _ := value.Fields["message"].(string)
	message := &Message{Attrs: value.Fields, ID: identifier, Chat: chat, Text: Bytes([]byte(text)), Raw: nil}
	if date, ok := dynamicInt64(value.Fields["date"]); ok {
		message.Date = date
	}
	if from := dynamicUser(value.Fields["from_id"]); from.ID != 0 {
		message.From = &from
	}
	if value.Name == "messageService" {
		message.Kind = KindService
		if action, ok := value.Fields["action"].(tl.Dynamic); ok {
			message.Media = &Media{Kind: KindService, Source: action}
		}
		message.Raw = encodeMessageRaw(value)
		return message
	}
	applyMTProtoFields(message, value)
	message.Raw = encodeMessageRaw(value)
	return message
}

func decodeMTProtoShortMessage(value tl.Dynamic, group bool) *Message {
	identifier, idOK := dynamicInt64(value.Fields["id"])
	userID, userOK := dynamicInt64(value.Fields["user_id"])
	if !idOK || !userOK || identifier <= 0 || userID == 0 {
		return nil
	}
	chatID := userID
	if group {
		chatID, userOK = dynamicInt64(value.Fields["chat_id"])
		if !userOK || chatID == 0 {
			return nil
		}
	}
	text, _ := value.Fields["message"].(string)
	message := &Message{Attrs: value.Fields, ID: identifier, Chat: Chat{ID: chatID, Type: Bytes([]byte("private"))}, From: &User{ID: userID}, Text: Bytes([]byte(text)), Kind: KindText}
	if group {
		message.Chat.Type = Bytes([]byte("group"))
	}
	if date, ok := dynamicInt64(value.Fields["date"]); ok {
		message.Date = date
	}
	return message
}

func decodeMTProtoCallback(value tl.Dynamic) *CallbackQuery {
	identifier, idOK := dynamicInt64(value.Fields["query_id"])
	userID, userOK := dynamicInt64(value.Fields["user_id"])
	chat := dynamicChat(value.Fields["peer"])
	messageID, messageOK := dynamicInt64(value.Fields["msg_id"])
	if !idOK || !userOK || !messageOK || identifier == 0 || userID == 0 || chat.ID == 0 || messageID <= 0 {
		return nil
	}
	data, _ := value.Fields["data"].([]byte)
	return &CallbackQuery{ID: Bytes([]byte(strconv.FormatInt(identifier, 10))), From: User{ID: userID}, Message: &Message{ID: messageID, Chat: chat}, Data: Bytes(append([]byte(nil), data...))}
}

func decodeMTProtoInlineQuery(value tl.Dynamic) *InlineQuery {
	identifier, idOK := dynamicInt64(value.Fields["query_id"])
	userID, userOK := dynamicInt64(value.Fields["user_id"])
	query, queryOK := value.Fields["query"].(string)
	if !idOK || !userOK || !queryOK || identifier == 0 || userID == 0 {
		return nil
	}
	offset, _ := value.Fields["offset"].(string)
	return &InlineQuery{ID: Bytes([]byte(strconv.FormatInt(identifier, 10))), From: User{ID: userID}, Query: Bytes([]byte(query)), Offset: Bytes([]byte(offset))}
}

func dynamicChat(value any) Chat {
	dynamic, ok := value.(tl.Dynamic)
	if !ok {
		return Chat{}
	}
	switch dynamic.Name {
	case "peerUser":
		identifier, ok := dynamicInt64(dynamic.Fields["user_id"])
		if ok {
			return Chat{ID: identifier, Type: Bytes([]byte("private"))}
		}
	case "peerChat":
		identifier, ok := dynamicInt64(dynamic.Fields["chat_id"])
		if ok {
			return Chat{ID: -identifier, Type: Bytes([]byte("group"))}
		}
	case "peerChannel":
		identifier, ok := dynamicInt64(dynamic.Fields["channel_id"])
		if ok {
			return Chat{ID: -1000000000000 - identifier, Type: Bytes([]byte("channel"))}
		}
	}
	return Chat{}
}

func dynamicUser(value any) User {
	dynamic, ok := value.(tl.Dynamic)
	if !ok || dynamic.Name != "peerUser" {
		return User{}
	}
	identifier, ok := dynamicInt64(dynamic.Fields["user_id"])
	if !ok {
		return User{}
	}
	return User{ID: identifier}
}

func dynamicInt64(value any) (int64, bool) {
	switch value := value.(type) {
	case int:
		return int64(value), true
	case int32:
		return int64(value), true
	case int64:
		return value, true
	}
	return 0, false
}

func encodeMessageRaw(value tl.Dynamic) []byte {
	reg := tlpack.Current()
	if reg == nil {
		return nil
	}
	obj, err := tlpack.FromDynamic(reg, value)
	if err != nil {
		return nil
	}
	raw, err := tlpack.Encode(obj)
	if err != nil {
		return nil
	}
	return raw
}

func mtEntitiesObject(values []Entity) ([]tlpack.Value, error) {
	reg := tlpack.Current()
	if reg == nil {
		return nil, ErrMTProto
	}
	result := make([]tlpack.Value, 0, len(values))
	for _, value := range values {
		if value.Offset < 0 || value.Length <= 0 {
			return nil, ErrFormat
		}
		fields := map[string]any{"offset": int32(value.Offset), "length": int32(value.Length)}
		name := ""
		switch value.Type {
		case "bold":
			name = "messageEntityBold"
		case "italic":
			name = "messageEntityItalic"
		case "underline":
			name = "messageEntityUnderline"
		case "strikethrough":
			name = "messageEntityStrike"
		case "spoiler":
			name = "messageEntitySpoiler"
		case "code":
			name = "messageEntityCode"
		case "pre":
			name = "messageEntityPre"
			fields["language"] = value.Language
		case "text_link":
			if value.URL == "" {
				return nil, ErrFormat
			}
			name = "messageEntityTextUrl"
			fields["url"] = value.URL
		case "blockquote":
			name = "messageEntityBlockquote"
		default:
			return nil, ErrFormat
		}
		plan, ok := reg.PlanByName(name)
		if !ok {
			return nil, ErrFormat
		}
		obj := tlpack.NewObject(plan)
		for key, raw := range fields {
			switch raw := raw.(type) {
			case int32:
				obj.Set(key, tlpack.VInt32(raw))
			case string:
				obj.Set(key, tlpack.VString(raw))
			}
		}
		result = append(result, tlpack.VObject(obj))
	}
	return result, nil
}
