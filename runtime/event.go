package runtime

import (
	"bytes"
	"encoding/json"
	"errors"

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
		hasID             bool
		id                int64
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
			if !hasID {
				if v, ok := integer(value); ok && v >= 0 {
					id = v
					hasID = true
				}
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
	if !hasID {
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
		hasID, hasText, hasService, hasMedia bool
		id, date                             int64
		chatVal, fromVal, textVal            []byte
		captionVal, entitiesVal, capEntVal   []byte
		replyVal, quoteVal, forwardVal       []byte
		groupVal, spoilerVal, docVal         []byte
	)
	visitObjectFields(data, func(key, value []byte) {
		k := string(key)
		switch k {
		case "message_id":
			if !hasID {
				if v, ok := integer(value); ok && v > 0 {
					id = v
					hasID = true
				}
			}
		case "chat":
			if chatVal == nil {
				chatVal = value
			}
		case "date":
			if date == 0 {
				date, _ = integer(value)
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
	if !hasID || chatVal == nil {
		return nil
	}
	chat := decodeChat(chatVal)
	if chat.ID == 0 {
		return nil
	}
	result := &Message{ID: id, Date: date, Chat: chat, Raw: data}
	var attrs map[string]any
	if err := json.Unmarshal(data, &attrs); err == nil {
		result.Attrs = attrs
	}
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
		result.GroupedID, _ = integer(groupVal[1 : len(groupVal)-1])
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

func decodeUser(data []byte) User {
	result := User{Raw: data}
	visitObjectFields(data, func(key, value []byte) {
		switch string(key) {
		case "id":
			if result.ID == 0 {
				result.ID, _ = integer(value)
			}
		case "username":
			if result.Username == nil {
				result.Username = unquoteRaw(value)
			}
		case "first_name":
			if result.FirstName == nil {
				result.FirstName = unquoteRaw(value)
			}
		case "last_name":
			if result.LastName == nil {
				result.LastName = unquoteRaw(value)
			}
		case "is_bot":
			result.IsBot = bytes.Equal(value, []byte("true"))
		}
	})
	if result.ID == 0 {
		return User{}
	}
	return result
}

func decodeChat(data []byte) Chat {
	result := Chat{Raw: data}
	visitObjectFields(data, func(key, value []byte) {
		switch string(key) {
		case "id":
			if result.ID == 0 {
				result.ID, _ = integer(value)
			}
		case "type":
			if result.Type == nil {
				result.Type = unquoteRaw(value)
			}
		case "title":
			if result.Title == nil {
				result.Title = unquoteRaw(value)
			}
		case "username":
			if result.Username == nil {
				result.Username = unquoteRaw(value)
			}
		}
	})
	if result.ID == 0 {
		return Chat{}
	}
	return result
}

func decodeFile(data []byte) *File {
	result := &File{Raw: data}
	visitObjectFields(data, func(key, value []byte) {
		switch string(key) {
		case "file_id":
			if result.ID == nil {
				result.ID = unquoteRaw(value)
			}
		case "file_unique_id":
			if result.UniqueID == nil {
				result.UniqueID = unquoteRaw(value)
			}
		case "file_name":
			if result.Name == nil {
				result.Name = unquoteRaw(value)
			}
		case "mime_type":
			if result.MIMEType == nil {
				result.MIMEType = unquoteRaw(value)
			}
		case "file_size":
			if result.Size == 0 {
				result.Size, _ = integer(value)
			}
		}
	})
	if len(result.ID) == 0 {
		return nil
	}
	return result
}

func unquoteRaw(value []byte) Bytes {
	if len(value) < 2 || value[0] != '"' || value[len(value)-1] != '"' {
		return nil
	}
	return Bytes(value[1 : len(value)-1])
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
	value, ok := objectField(data, name)
	if !ok || len(value) < 2 || value[0] != '"' || value[len(value)-1] != '"' {
		return nil
	}
	return Bytes(value[1 : len(value)-1])
}

func integer(data []byte) (int64, bool) {
	if len(data) == 0 {
		return 0, false
	}
	negative := false
	index := 0
	if data[0] == '-' {
		negative = true
		index++
	}
	if index == len(data) {
		return 0, false
	}
	var value int64
	for ; index < len(data); index++ {
		if data[index] < '0' || data[index] > '9' || value > (1<<63-1)/10 {
			return 0, false
		}
		value = value*10 + int64(data[index]-'0')
	}
	if negative {
		return -value, true
	}
	return value, true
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
