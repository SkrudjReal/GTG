package runtime

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/i-execute/GTG/tl"
)

var ErrUpdate = errors.New("gtg runtime: invalid update")

type Transport uint8

const (
	TransportBotAPI Transport = iota + 1
	TransportMTProto
)

type Bytes []byte

type User struct {
	ID        int64
	Username  Bytes
	FirstName Bytes
	LastName  Bytes
	IsBot     bool
	Raw       []byte
}

type Chat struct {
	ID       int64
	Type     Bytes
	Title    Bytes
	Username Bytes
	Raw      []byte
}

type File struct {
	ID       Bytes
	UniqueID Bytes
	Name     Bytes
	MIMEType Bytes
	Size     int64
	Raw      []byte
}

type Message struct {
	Attrs           map[string]any
	ID              int64
	Date            int64
	Chat            Chat
	From            *User
	Text            Bytes
	Caption         Bytes
	File            *File
	Kind            MessageKind
	Entities        []Entity
	CaptionEntities []Entity
	Reply           *ReplyInfo
	Forward         *ForwardInfo
	GroupedID       int64
	HasSpoiler      bool
	Silent          bool
	Outgoing        bool
	Media           *Media
	Raw             []byte
}

type CallbackQuery struct {
	ID              Bytes
	From            User
	Message         *Message
	InlineMessageID Bytes
	Data            Bytes
	Raw             []byte
}

type InlineQuery struct {
	ID       Bytes
	From     User
	Query    Bytes
	Offset   Bytes
	Location []byte
	Raw      []byte
}

type ChosenInlineResult struct {
	ResultID Bytes
	From     User
	Query    Bytes
	Raw      []byte
}

type ChatMemberUpdate struct {
	Chat   Chat
	From   User
	UserID int64
	Joined bool
	Left   bool
	Raw    []byte
}

type MessageReactions struct {
	Chat      Chat
	MessageID int32
	Emojis    []string
	Raw       []byte
}

type Update struct {
	ID                 int64
	Transport          Transport
	Message            *Message
	EditedMessage      *Message
	ChannelPost        *Message
	EditedChannelPost  *Message
	CallbackQuery      *CallbackQuery
	InlineQuery        *InlineQuery
	ChosenInlineResult *ChosenInlineResult
	ChatMember         *ChatMemberUpdate
	MyChatMember       *ChatMemberUpdate
	DeletedMessages    []int32
	Reactions          *MessageReactions
	Raw                []byte
}

func (x Bytes) String() string {
	if len(x) == 0 {
		return ""
	}
	if bytes.IndexByte(x, '\\') < 0 && bytes.IndexByte(x, '"') < 0 {
		return string(x)
	}
	quoted := make([]byte, 0, len(x)+2)
	quoted = append(quoted, '"')
	quoted = append(quoted, x...)
	quoted = append(quoted, '"')
	var value string
	if json.Unmarshal(quoted, &value) != nil {
		return ""
	}
	return value
}

func (x Bytes) Equal(value string) bool {
	return x.String() == value
}

func (x Bytes) Copy() Bytes {
	return append(Bytes(nil), x...)
}

func (x Update) Copy() Update {
	return Update{
		ID:                 x.ID,
		Transport:          x.Transport,
		Message:            copyMessage(x.Message),
		EditedMessage:      copyMessage(x.EditedMessage),
		ChannelPost:        copyMessage(x.ChannelPost),
		EditedChannelPost:  copyMessage(x.EditedChannelPost),
		CallbackQuery:      copyCallbackQuery(x.CallbackQuery),
		InlineQuery:        copyInlineQuery(x.InlineQuery),
		ChosenInlineResult: copyChosenInlineResult(x.ChosenInlineResult),
		ChatMember:         copyChatMemberUpdate(x.ChatMember),
		MyChatMember:       copyChatMemberUpdate(x.MyChatMember),
		DeletedMessages:    append([]int32(nil), x.DeletedMessages...),
		Reactions:          copyMessageReactions(x.Reactions),
		Raw:                append([]byte(nil), x.Raw...),
	}
}

func copyMessageReactions(value *MessageReactions) *MessageReactions {
	if value == nil {
		return nil
	}
	copied := *value
	copied.Emojis = append([]string(nil), value.Emojis...)
	copied.Raw = append([]byte(nil), value.Raw...)
	return &copied
}

func (x *Update) Release() {
	if x == nil {
		return
	}
	*x = Update{}
}

func (x Update) PrimaryMessage() *Message {
	if x.Message != nil {
		return x.Message
	}
	if x.EditedMessage != nil {
		return x.EditedMessage
	}
	if x.ChannelPost != nil {
		return x.ChannelPost
	}
	if x.EditedChannelPost != nil {
		return x.EditedChannelPost
	}
	if x.CallbackQuery != nil {
		return x.CallbackQuery.Message
	}
	return nil
}

func DecodeBotUpdate(data []byte) (Update, error) {
	if len(data) == 0 || !json.Valid(data) {
		return Update{}, ErrUpdate
	}
	return decodeValidBotUpdate(data)
}

func decodeValidBotUpdate(data []byte) (Update, error) {
	var (
		idVal             []byte
		msgData           []byte
		editedMsgData     []byte
		channelPostData   []byte
		editedChannelData []byte
		callbackData      []byte
		inlineData        []byte
		chosenInlineData  []byte
		chatMemberData    []byte
		myChatMemberData  []byte
		reactionData      []byte
	)
	visitObjectFields(data, func(key, value []byte) {
		switch string(key) {
		case "update_id":
			if idVal == nil {
				idVal = value
			}
		case "message":
			if msgData == nil {
				msgData = value
			}
		case "edited_message":
			if editedMsgData == nil {
				editedMsgData = value
			}
		case "channel_post":
			if channelPostData == nil {
				channelPostData = value
			}
		case "edited_channel_post":
			if editedChannelData == nil {
				editedChannelData = value
			}
		case "callback_query":
			if callbackData == nil {
				callbackData = value
			}
		case "inline_query":
			if inlineData == nil {
				inlineData = value
			}
		case "chosen_inline_result":
			if chosenInlineData == nil {
				chosenInlineData = value
			}
		case "chat_member":
			if chatMemberData == nil {
				chatMemberData = value
			}
		case "my_chat_member":
			if myChatMemberData == nil {
				myChatMemberData = value
			}
		case "message_reaction":
			if reactionData == nil {
				reactionData = value
			}
		}
	})
	id, ok := integer(idVal)
	if !ok || id < 0 {
		return Update{}, ErrUpdate
	}
	result := Update{ID: id, Transport: TransportBotAPI, Raw: data}
	if msgData != nil {
		result.Message = decodeMessage(msgData)
	}
	if editedMsgData != nil {
		result.EditedMessage = decodeMessage(editedMsgData)
	}
	if channelPostData != nil {
		result.ChannelPost = decodeMessage(channelPostData)
	}
	if editedChannelData != nil {
		result.EditedChannelPost = decodeMessage(editedChannelData)
	}
	if callbackData != nil {
		result.CallbackQuery = decodeCallbackQuery(callbackData)
	}
	if inlineData != nil {
		result.InlineQuery = decodeInlineQuery(inlineData)
	}
	if chosenInlineData != nil {
		result.ChosenInlineResult = decodeChosenInlineResult(chosenInlineData)
	}
	if chatMemberData != nil {
		result.ChatMember = decodeChatMemberUpdate(chatMemberData)
	}
	if myChatMemberData != nil {
		result.MyChatMember = decodeChatMemberUpdate(myChatMemberData)
	}
	if reactionData != nil {
		result.Reactions = decodeBotMessageReaction(reactionData)
	}
	return result, nil
}

func decodeMessage(data []byte) *Message {
	var (
		hasText, hasService, hasMedia      bool
		idVal, dateVal                     []byte
		chatVal, fromVal, textVal          []byte
		captionVal, entitiesVal, capEntVal []byte
		replyVal, quoteVal, forwardVal     []byte
		groupVal, spoilerVal, docVal       []byte
	)
	attrs := make(map[string]any)
	visitObjectFields(data, func(key, value []byte) {
		k := string(key)
		if attrs != nil {
			if name, ok := attributeName(key); ok {
				v, ok := attributeValue(value, k, attrs)
				if ok {
					attrs[name] = v
				} else {
					attrs = nil
				}
			} else {
				attrs = nil
			}
		}
		switch k {
		case "message_id":
			if idVal == nil {
				idVal = value
			}
		case "chat":
			if chatVal == nil {
				chatVal = value
			}
		case "date":
			if dateVal == nil {
				dateVal = value
			}
		case "from":
			if fromVal == nil {
				fromVal = value
			}
		case "text":
			if !hasText {
				hasText = true
				textVal = value
			}
		case "caption":
			if captionVal == nil {
				captionVal = value
			}
		case "entities":
			if entitiesVal == nil {
				entitiesVal = value
			}
		case "caption_entities":
			if capEntVal == nil {
				capEntVal = value
			}
		case "reply_to_message":
			if replyVal == nil {
				replyVal = value
			}
		case "quote":
			if quoteVal == nil {
				quoteVal = value
			}
		case "forward_origin":
			if forwardVal == nil {
				forwardVal = value
			}
		case "media_group_id":
			if groupVal == nil {
				groupVal = value
			}
		case "has_media_spoiler":
			if spoilerVal == nil {
				spoilerVal = value
			}
		case "document":
			if docVal == nil {
				docVal = value
			}
			hasMedia = true
		default:
			if !hasService {
				if _, ok := botServiceMarkers[k]; ok {
					hasService = true
				}
			}
			if !hasMedia {
				if _, ok := botMediaMarkers[k]; ok {
					hasMedia = true
				}
			}
		}
	})
	id, ok := integer(idVal)
	if !ok || id <= 0 || chatVal == nil {
		return nil
	}
	chat := decodeChat(chatVal)
	if chat.ID == 0 {
		return nil
	}
	date, _ := integer(dateVal)
	result := &Message{ID: id, Date: date, Chat: chat, Raw: data, Attrs: attrs}
	if fromVal != nil {
		value := decodeUser(fromVal)
		if value.ID != 0 {
			result.From = &value
		}
	}
	if len(textVal) >= 2 && textVal[0] == '"' && textVal[len(textVal)-1] == '"' {
		result.Text = Bytes(textVal[1 : len(textVal)-1])
	}
	if len(captionVal) >= 2 && captionVal[0] == '"' && captionVal[len(captionVal)-1] == '"' {
		result.Caption = Bytes(captionVal[1 : len(captionVal)-1])
	}
	if entitiesVal != nil {
		result.Entities = decodeBotEntitiesValue(entitiesVal)
	}
	if capEntVal != nil {
		result.CaptionEntities = decodeBotEntitiesValue(capEntVal)
	}
	if replyVal != nil {
		result.Reply = decodeBotReplyValue(replyVal, quoteVal)
	}
	if forwardVal != nil {
		result.Forward = decodeBotForwardValue(forwardVal)
	}
	if len(groupVal) > 1 && groupVal[0] == '"' {
		result.GroupedID, _ = strconv.ParseInt(string(groupVal[1:len(groupVal)-1]), 10, 64)
	}
	if spoilerVal != nil {
		result.HasSpoiler = bytes.Equal(spoilerVal, []byte("true"))
	}
	if hasService {
		result.Kind = KindService
	} else if hasMedia && decodeBotMedia(result, data) {
		if result.Kind == KindPhoto && result.Media != nil && result.Media.Photo != nil && result.HasSpoiler {
			result.Media.Photo.HasSpoiler = true
		}
		if result.Media != nil && result.Media.Document != nil && result.HasSpoiler {
			result.Media.Document.HasSpoiler = true
		}
	} else if hasText {
		result.Kind = KindText
	} else {
		result.Kind = KindUnknown
	}
	if result.Media != nil && result.Media.Document != nil && result.Media.Document.FileID != nil {
		result.File = decodeFile(result.Media.Raw)
	} else if docVal != nil {
		result.File = decodeFile(docVal)
	}
	return result
}

func decodeBotMessageReaction(data []byte) *MessageReactions {
	result := &MessageReactions{Raw: data}
	if chat, ok := objectField(data, "chat"); ok {
		result.Chat = decodeChat(chat)
	}
	if identifier, ok := objectField(data, "message_id"); ok {
		id, _ := integer(identifier)
		result.MessageID = int32(id)
	}
	if reactions, ok := objectField(data, "new_reactions"); ok {
		for _, item := range scanArray(reactions) {
			switch stringField(item, "type").String() {
			case "reactionTypeEmoji":
				if emoji := stringField(item, "emoji").String(); emoji != "" {
					result.Emojis = append(result.Emojis, emoji)
				}
			case "reactionTypeCustomEmoji":
				result.Emojis = append(result.Emojis, "custom")
			case "reactionTypePaid":
				result.Emojis = append(result.Emojis, "paid")
			}
		}
	}
	return result
}

func decodeCallbackQuery(data []byte) *CallbackQuery {
	identifier := stringField(data, "id")
	from, ok := objectField(data, "from")
	if len(identifier) == 0 || !ok {
		return nil
	}
	result := &CallbackQuery{ID: identifier, From: decodeUser(from), Raw: data}
	result.Data = stringField(data, "data")
	result.InlineMessageID = stringField(data, "inline_message_id")
	if message, ok := objectField(data, "message"); ok {
		result.Message = decodeMessage(message)
	}
	return result
}

func decodeInlineQuery(data []byte) *InlineQuery {
	identifier := stringField(data, "id")
	from, ok := objectField(data, "from")
	if len(identifier) == 0 || !ok {
		return nil
	}
	result := &InlineQuery{ID: identifier, From: decodeUser(from), Query: stringField(data, "query"), Offset: stringField(data, "offset"), Raw: data}
	if location, ok := objectField(data, "location"); ok {
		result.Location = location
	}
	return result
}

func decodeChosenInlineResult(data []byte) *ChosenInlineResult {
	resultID := stringField(data, "result_id")
	from, ok := objectField(data, "from")
	if len(resultID) == 0 || !ok {
		return nil
	}
	return &ChosenInlineResult{ResultID: resultID, From: decodeUser(from), Query: stringField(data, "query"), Raw: data}
}

func decodeChatMemberUpdate(data []byte) *ChatMemberUpdate {
	chatValue, chatOK := objectField(data, "chat")
	fromValue, fromOK := objectField(data, "from")
	if !chatOK || !fromOK {
		return nil
	}
	chat := decodeChat(chatValue)
	from := decodeUser(fromValue)
	if chat.ID == 0 || from.ID == 0 {
		return nil
	}
	return &ChatMemberUpdate{Chat: chat, From: from, Raw: data}
}

// Scan the raw peer once. The typed API keeps the first occurrence of
// each field, even when it is null or has the wrong type.
type peerFields struct {
	id, kind, bot, username, first, last, title []byte
}

func scanPeer(data []byte) peerFields {
	var fields peerFields
	visitObjectFields(data, func(key, value []byte) {
		var dst *[]byte
		switch string(key) {
		case "id":
			dst = &fields.id
		case "type":
			dst = &fields.kind
		case "is_bot":
			dst = &fields.bot
		case "username":
			dst = &fields.username
		case "first_name":
			dst = &fields.first
		case "last_name":
			dst = &fields.last
		case "title":
			dst = &fields.title
		default:
			return
		}
		if *dst == nil {
			*dst = value
		}
	})
	return fields
}

func decodeUser(data []byte) User {
	fields := scanPeer(data)
	id, ok := integer(fields.id)
	if !ok || id == 0 {
		return User{}
	}
	return User{ID: id, Raw: data, Username: rawString(fields.username), FirstName: rawString(fields.first), LastName: rawString(fields.last), IsBot: bytes.Equal(fields.bot, []byte("true"))}
}

func decodeChat(data []byte) Chat {
	fields := scanPeer(data)
	id, ok := integer(fields.id)
	if !ok || id == 0 {
		return Chat{}
	}
	return Chat{ID: id, Type: rawString(fields.kind), Title: rawString(fields.title), Username: rawString(fields.username), Raw: data}
}

func decodeFile(data []byte) *File {
	identifier := stringField(data, "file_id")
	if len(identifier) == 0 {
		return nil
	}
	result := &File{ID: identifier, UniqueID: stringField(data, "file_unique_id"), Name: stringField(data, "file_name"), MIMEType: stringField(data, "mime_type"), Raw: data}
	if size, ok := objectField(data, "file_size"); ok {
		result.Size, _ = integer(size)
	}
	return result
}

// The input has already passed json.Valid. Keep the public attribute map owned
// and use encoding/json for escaped strings and compound values.
func attributeName(raw []byte) (string, bool) {
	// Keep common keys independent of the wire buffer without allocating
	// a fresh copy for every message and nested user or chat.
	switch string(raw) {
	case "message_id":
		return "message_id", true
	case "date":
		return "date", true
	case "chat":
		return "chat", true
	case "from":
		return "from", true
	case "text":
		return "text", true
	case "id":
		return "id", true
	case "type":
		return "type", true
	case "is_bot":
		return "is_bot", true
	case "username":
		return "username", true
	case "first_name":
		return "first_name", true
	case "last_name":
		return "last_name", true
	case "title":
		return "title", true
	case "language_code":
		return "language_code", true
	case "entities":
		return "entities", true
	}
	key := string(raw)
	if !strings.ContainsRune(key, '\\') && utf8.ValidString(key) {
		return key, true
	}
	var name string
	err := json.Unmarshal([]byte(`"`+key+`"`), &name)
	return name, err == nil
}

func attributeValue(raw []byte, key string, attrs map[string]any) (any, bool) {
	switch raw[0] {
	case '"':
		inner := raw[1 : len(raw)-1]
		if bytes.IndexByte(inner, '\\') < 0 && utf8.Valid(inner) {
			if key == "type" {
				switch string(inner) {
				case "private":
					return "private", true
				case "group":
					return "group", true
				case "supergroup":
					return "supergroup", true
				case "channel":
					return "channel", true
				}
			}
			return string(inner), true
		}
	case 't':
		return true, true
	case 'f':
		return false, true
	case 'n':
		return nil, true
	case '{':
		if attrs != nil && (key == "chat" || key == "from") {
			// In private chats, both maps often contain the same names.
			// Only immutable strings may be shared between them.
			other := "from"
			if key == "from" {
				other = "chat"
			}
			peer, _ := attrs[other].(map[string]any)
			fields := make(map[string]any)
			visitObjectFields(raw, func(key, value []byte) {
				if fields == nil {
					return
				}
				name, ok := attributeName(key)
				if !ok {
					fields = nil
					return
				}
				if peer != nil && value[0] == '"' {
					if v := peer[name]; v != nil {
						if text, ok := v.(string); ok && string(value[1:len(value)-1]) == text && !strings.ContainsRune(text, '\\') {
							fields[name] = v
							return
						}
					}
				}
				v, ok := attributeValue(value, name, nil)
				if !ok {
					fields = nil
					return
				}
				fields[name] = v
			})
			return fields, fields != nil
		}
	case '[':
	default:
		n, err := strconv.ParseFloat(string(raw), 64)
		return n, err == nil
	}
	var v any
	err := json.Unmarshal(raw, &v)
	return v, err == nil
}

func visitObjectFields(data []byte, fn func(key, value []byte)) {
	index := skipSpace(data, 0)
	if index >= len(data) || data[index] != '{' {
		return
	}
	index++
	for {
		index = skipSpace(data, index)
		if index >= len(data) || data[index] == '}' {
			return
		}
		keyStart := index
		keyEnd, ok := scanString(data, index)
		if !ok {
			return
		}
		index = skipSpace(data, keyEnd)
		if index >= len(data) || data[index] != ':' {
			return
		}
		index = skipSpace(data, index+1)
		valueStart := index
		valueEnd, ok := scanValue(data, index)
		if !ok {
			return
		}
		if keyEnd-keyStart >= 2 {
			fn(data[keyStart+1:keyEnd-1], data[valueStart:valueEnd])
		}
		index = skipSpace(data, valueEnd)
		if index >= len(data) || data[index] == '}' {
			return
		}
		if data[index] != ',' {
			return
		}
		index++
	}
}

func copyMessage(value *Message) *Message {
	if value == nil {
		return nil
	}
	result := *value
	result.Chat = copyChat(value.Chat)
	result.Raw = append([]byte(nil), value.Raw...)
	if value.From != nil {
		from := copyUser(*value.From)
		result.From = &from
	}
	result.Text = value.Text.Copy()
	result.Caption = value.Caption.Copy()
	result.File = copyFile(value.File)
	result.Entities = append([]Entity(nil), value.Entities...)
	for index := range result.Entities {
		result.Entities[index].Raw = append([]byte(nil), value.Entities[index].Raw...)
		if value.Entities[index].User != nil {
			user := copyUser(*value.Entities[index].User)
			result.Entities[index].User = &user
		}
	}
	result.CaptionEntities = append([]Entity(nil), value.CaptionEntities...)
	for index := range result.CaptionEntities {
		result.CaptionEntities[index].Raw = append([]byte(nil), value.CaptionEntities[index].Raw...)
		if value.CaptionEntities[index].User != nil {
			user := copyUser(*value.CaptionEntities[index].User)
			result.CaptionEntities[index].User = &user
		}
	}
	if value.Reply != nil {
		reply := *value.Reply
		reply.Quote = value.Reply.Quote.Copy()
		reply.Raw = append([]byte(nil), value.Reply.Raw...)
		result.Reply = &reply
	}
	if value.Forward != nil {
		forward := *value.Forward
		forward.FromName = value.Forward.FromName.Copy()
		forward.Signature = value.Forward.Signature.Copy()
		forward.Raw = append([]byte(nil), value.Forward.Raw...)
		if value.Forward.FromUser != nil {
			user := copyUser(*value.Forward.FromUser)
			forward.FromUser = &user
		}
		if value.Forward.FromChat != nil {
			chat := copyChat(*value.Forward.FromChat)
			forward.FromChat = &chat
		}
		result.Forward = &forward
	}
	result.Media = copyMedia(value.Media)
	return &result
}

func copyMedia(value *Media) *Media {
	if value == nil {
		return nil
	}
	result := *value
	result.Raw = append([]byte(nil), value.Raw...)
	result.Source = tl.Dynamic{Name: value.Source.Name, Fields: copyDynamicFields(value.Source.Fields)}
	if value.Photo != nil {
		photo := *value.Photo
		photo.FileReference = append([]byte(nil), value.Photo.FileReference...)
		photo.FileID = value.Photo.FileID.Copy()
		photo.FileUniqueID = value.Photo.FileUniqueID.Copy()
		photo.Sizes = append([]PhotoSize(nil), value.Photo.Sizes...)
		for index := range photo.Sizes {
			photo.Sizes[index].Type = value.Photo.Sizes[index].Type.Copy()
			photo.Sizes[index].Data = append([]byte(nil), value.Photo.Sizes[index].Data...)
			photo.Sizes[index].FileID = value.Photo.Sizes[index].FileID.Copy()
			photo.Sizes[index].Unique = value.Photo.Sizes[index].Unique.Copy()
		}
		result.Photo = &photo
	}
	if value.Document != nil {
		document := *value.Document
		document.FileReference = append([]byte(nil), value.Document.FileReference...)
		document.MIME = value.Document.MIME.Copy()
		document.Name = value.Document.Name.Copy()
		document.Title = value.Document.Title.Copy()
		document.Performer = value.Document.Performer.Copy()
		document.Waveform = append([]byte(nil), value.Document.Waveform...)
		document.StickerFormat = value.Document.StickerFormat.Copy()
		document.FileID = value.Document.FileID.Copy()
		document.FileUniqueID = value.Document.FileUniqueID.Copy()
		result.Document = &document
	}
	if value.Location != nil {
		location := *value.Location
		result.Location = &location
	}
	if value.Venue != nil {
		venue := *value.Venue
		venue.Title = value.Venue.Title.Copy()
		venue.Address = value.Venue.Address.Copy()
		venue.Provider = value.Venue.Provider.Copy()
		venue.VenueID = value.Venue.VenueID.Copy()
		venue.VenueType = value.Venue.VenueType.Copy()
		result.Venue = &venue
	}
	if value.Contact != nil {
		contact := *value.Contact
		contact.Phone = value.Contact.Phone.Copy()
		contact.FirstName = value.Contact.FirstName.Copy()
		contact.LastName = value.Contact.LastName.Copy()
		contact.VCard = value.Contact.VCard.Copy()
		result.Contact = &contact
	}
	if value.Poll != nil {
		poll := *value.Poll
		poll.Question = value.Poll.Question.Copy()
		poll.Answers = append([]PollAnswer(nil), value.Poll.Answers...)
		for index := range poll.Answers {
			poll.Answers[index].Text = value.Poll.Answers[index].Text.Copy()
			poll.Answers[index].Raw = append([]byte(nil), value.Poll.Answers[index].Raw...)
		}
		poll.Raw = append([]byte(nil), value.Poll.Raw...)
		result.Poll = &poll
	}
	if value.Dice != nil {
		dice := *value.Dice
		dice.Emoticon = value.Dice.Emoticon.Copy()
		result.Dice = &dice
	}
	if value.WebPage != nil {
		page := *value.WebPage
		page.URL = value.WebPage.URL.Copy()
		page.Title = value.WebPage.Title.Copy()
		page.Description = value.WebPage.Description.Copy()
		page.Raw = append([]byte(nil), value.WebPage.Raw...)
		result.WebPage = &page
	}
	if value.Game != nil {
		game := *value.Game
		game.Title = value.Game.Title.Copy()
		game.Description = value.Game.Description.Copy()
		game.Raw = append([]byte(nil), value.Game.Raw...)
		result.Game = &game
	}
	if value.Story != nil {
		story := *value.Story
		story.Raw = append([]byte(nil), value.Story.Raw...)
		result.Story = &story
	}
	return &result
}

func copyDynamicFields(fields map[string]any) map[string]any {
	if fields == nil {
		return nil
	}
	result := make(map[string]any, len(fields))
	for key, value := range fields {
		result[key] = value
	}
	return result
}

func copyCallbackQuery(value *CallbackQuery) *CallbackQuery {
	if value == nil {
		return nil
	}
	result := *value
	result.ID = value.ID.Copy()
	result.From = copyUser(value.From)
	result.Message = copyMessage(value.Message)
	result.InlineMessageID = value.InlineMessageID.Copy()
	result.Data = value.Data.Copy()
	result.Raw = append([]byte(nil), value.Raw...)
	return &result
}

func copyInlineQuery(value *InlineQuery) *InlineQuery {
	if value == nil {
		return nil
	}
	result := *value
	result.ID = value.ID.Copy()
	result.From = copyUser(value.From)
	result.Query = value.Query.Copy()
	result.Offset = value.Offset.Copy()
	result.Location = append([]byte(nil), value.Location...)
	result.Raw = append([]byte(nil), value.Raw...)
	return &result
}

func copyChosenInlineResult(value *ChosenInlineResult) *ChosenInlineResult {
	if value == nil {
		return nil
	}
	result := *value
	result.ResultID = value.ResultID.Copy()
	result.From = copyUser(value.From)
	result.Query = value.Query.Copy()
	result.Raw = append([]byte(nil), value.Raw...)
	return &result
}

func copyChatMemberUpdate(value *ChatMemberUpdate) *ChatMemberUpdate {
	if value == nil {
		return nil
	}
	result := *value
	result.Chat = copyChat(value.Chat)
	result.From = copyUser(value.From)
	result.Raw = append([]byte(nil), value.Raw...)
	return &result
}

func copyUser(value User) User {
	value.Username = value.Username.Copy()
	value.FirstName = value.FirstName.Copy()
	value.LastName = value.LastName.Copy()
	value.Raw = append([]byte(nil), value.Raw...)
	return value
}

func copyChat(value Chat) Chat {
	value.Type = value.Type.Copy()
	value.Title = value.Title.Copy()
	value.Username = value.Username.Copy()
	value.Raw = append([]byte(nil), value.Raw...)
	return value
}

func copyFile(value *File) *File {
	if value == nil {
		return nil
	}
	result := *value
	result.ID = value.ID.Copy()
	result.UniqueID = value.UniqueID.Copy()
	result.Name = value.Name.Copy()
	result.MIMEType = value.MIMEType.Copy()
	result.Raw = append([]byte(nil), value.Raw...)
	return &result
}

func objectField(data []byte, wanted string) ([]byte, bool) {
	index := skipSpace(data, 0)
	if index >= len(data) || data[index] != '{' {
		return nil, false
	}
	index++
	for {
		index = skipSpace(data, index)
		if index >= len(data) || data[index] == '}' {
			return nil, false
		}
		keyStart := index
		keyEnd, ok := scanString(data, index)
		if !ok {
			return nil, false
		}
		index = skipSpace(data, keyEnd)
		if index >= len(data) || data[index] != ':' {
			return nil, false
		}
		index = skipSpace(data, index+1)
		valueStart := index
		valueEnd, ok := scanValue(data, index)
		if !ok {
			return nil, false
		}
		if stringTokenEqual(data[keyStart:keyEnd], wanted) {
			return data[valueStart:valueEnd], true
		}
		index = skipSpace(data, valueEnd)
		if index >= len(data) || data[index] == '}' {
			return nil, false
		}
		if data[index] != ',' {
			return nil, false
		}
		index++
	}
}

func stringField(data []byte, name string) Bytes {
	value, _ := objectField(data, name)
	return rawString(value)
}

func rawString(value []byte) Bytes {
	if len(value) < 2 || value[0] != '"' || value[len(value)-1] != '"' {
		return nil
	}
	return Bytes(value[1 : len(value)-1])
}

func integer(data []byte) (int64, bool) {
	n, err := strconv.ParseInt(string(data), 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func stringTokenEqual(token []byte, wanted string) bool {
	return len(token) == len(wanted)+2 && token[0] == '"' && token[len(token)-1] == '"' && string(token[1:len(token)-1]) == wanted
}

func skipSpace(data []byte, index int) int {
	for index < len(data) && (data[index] == ' ' || data[index] == '\n' || data[index] == '\r' || data[index] == '\t') {
		index++
	}
	return index
}

func scanString(data []byte, index int) (int, bool) {
	if index >= len(data) || data[index] != '"' {
		return 0, false
	}
	for index = index + 1; index < len(data); index++ {
		switch data[index] {
		case '\\':
			index++
			if index >= len(data) {
				return 0, false
			}
		case '"':
			return index + 1, true
		}
	}
	return 0, false
}

func scanValue(data []byte, index int) (int, bool) {
	if index >= len(data) {
		return 0, false
	}
	switch data[index] {
	case '"':
		return scanString(data, index)
	case '{':
		return scanComposite(data, index, '{', '}')
	case '[':
		return scanComposite(data, index, '[', ']')
	default:
		end := index
		for end < len(data) && data[end] != ',' && data[end] != '}' && data[end] != ']' && data[end] != ' ' && data[end] != '\n' && data[end] != '\r' && data[end] != '\t' {
			end++
		}
		if end == index {
			return 0, false
		}
		return end, true
	}
}

func scanComposite(data []byte, index int, open, close byte) (int, bool) {
	depth := 0
	for index < len(data) {
		switch data[index] {
		case '"':
			end, ok := scanString(data, index)
			if !ok {
				return 0, false
			}
			index = end
			continue
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return index + 1, true
			}
		}
		index++
	}
	return 0, false
}
