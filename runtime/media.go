package runtime

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/i-execute/GTG/tl"
)

type MessageKind uint8

const (
	KindUnknown MessageKind = iota
	KindText
	KindPhoto
	KindVideo
	KindAnimation
	KindSticker
	KindVoice
	KindVideoNote
	KindAudio
	KindDocument
	KindLocation
	KindVenue
	KindContact
	KindPoll
	KindDice
	KindGame
	KindStory
	KindWebPage
	KindService
)

func (x MessageKind) String() string {
	switch x {
	case KindText:
		return "text"
	case KindPhoto:
		return "photo"
	case KindVideo:
		return "video"
	case KindAnimation:
		return "animation"
	case KindSticker:
		return "sticker"
	case KindVoice:
		return "voice"
	case KindVideoNote:
		return "video_note"
	case KindAudio:
		return "audio"
	case KindDocument:
		return "document"
	case KindLocation:
		return "location"
	case KindVenue:
		return "venue"
	case KindContact:
		return "contact"
	case KindPoll:
		return "poll"
	case KindDice:
		return "dice"
	case KindGame:
		return "game"
	case KindStory:
		return "story"
	case KindWebPage:
		return "web_page"
	case KindService:
		return "service"
	default:
		return "unknown"
	}
}

func ParseMessageKind(value string) MessageKind {
	switch strings.ToLower(value) {
	case "text":
		return KindText
	case "photo":
		return KindPhoto
	case "video":
		return KindVideo
	case "animation":
		return KindAnimation
	case "sticker":
		return KindSticker
	case "voice":
		return KindVoice
	case "video_note", "videonote":
		return KindVideoNote
	case "audio":
		return KindAudio
	case "document":
		return KindDocument
	case "location":
		return KindLocation
	case "venue":
		return KindVenue
	case "contact":
		return KindContact
	case "poll":
		return KindPoll
	case "dice":
		return KindDice
	case "game":
		return KindGame
	case "story":
		return KindStory
	case "web_page", "webpage":
		return KindWebPage
	case "service":
		return KindService
	default:
		return KindUnknown
	}
}

type ReplyInfo struct {
	MessageID int64
	Quote     Bytes
	Raw       []byte
}

type ForwardInfo struct {
	FromUser  *User
	FromChat  *Chat
	FromName  Bytes
	Date      int64
	Signature Bytes
	Raw       []byte
}

type PhotoSize struct {
	Raw    []byte
	Type   Bytes
	Width  int64
	Height int64
	Size   int64
	Data   []byte
	FileID Bytes
	Unique Bytes
}

type PhotoMedia struct {
	ID            int64
	AccessHash    int64
	FileReference []byte
	Width         int64
	Height        int64
	HasSpoiler    bool
	Live          bool
	Sizes         []PhotoSize
	FileID        Bytes
	FileUniqueID  Bytes
}

type DocumentMedia struct {
	ID            int64
	AccessHash    int64
	FileReference []byte
	MIME          Bytes
	Name          Bytes
	Size          int64
	Duration      int64
	Width         int64
	Height        int64
	Title         Bytes
	Performer     Bytes
	Waveform      []byte
	Voice         bool
	Round         bool
	Animated      bool
	Sticker       bool
	StickerFormat Bytes
	Emoji         bool
	HasSpoiler    bool
	FileID        Bytes
	FileUniqueID  Bytes
}

type LocationMedia struct {
	Latitude  float64
	Longitude float64
	Live      bool
	Heading   int64
	Period    int64
	Radius    int64
	Accuracy  float64
}

type VenueMedia struct {
	Location  LocationMedia
	Title     Bytes
	Address   Bytes
	Provider  Bytes
	VenueID   Bytes
	VenueType Bytes
}

type ContactMedia struct {
	Phone     Bytes
	FirstName Bytes
	LastName  Bytes
	VCard     Bytes
	UserID    int64
}

type PollAnswer struct {
	Text    Bytes
	Voters  int64
	Chosen  bool
	Correct bool
	Raw     []byte
}

type PollMedia struct {
	Question    Bytes
	Answers     []PollAnswer
	Multiple    bool
	Quiz        bool
	Anonymous   bool
	Closed      bool
	OpenPeriod  int64
	CloseDate   int64
	TotalVoters int64
	Source      tl.Dynamic
	Raw         []byte
}

type DiceMedia struct {
	Emoticon Bytes
	Value    int64
}

type WebPageMedia struct {
	ID          int64
	URL         Bytes
	Title       Bytes
	Description Bytes
	Source      tl.Dynamic
	Raw         []byte
}

type GameMedia struct {
	Title       Bytes
	Description Bytes
	Source      tl.Dynamic
	Raw         []byte
}

type StoryMedia struct {
	PeerID int64
	ID     int64
	Source tl.Dynamic
	Raw    []byte
}

type Media struct {
	Kind     MessageKind
	Raw      []byte
	Photo    *PhotoMedia
	Document *DocumentMedia
	Location *LocationMedia
	Venue    *VenueMedia
	Contact  *ContactMedia
	Poll     *PollMedia
	Dice     *DiceMedia
	WebPage  *WebPageMedia
	Game     *GameMedia
	Story    *StoryMedia
	Source   tl.Dynamic
}

func (x *Message) IsMedia() bool {
	if x == nil {
		return false
	}
	switch x.Kind {
	case KindPhoto, KindVideo, KindAnimation, KindSticker, KindVoice, KindVideoNote, KindAudio, KindDocument, KindLocation, KindVenue, KindContact, KindPoll, KindDice, KindGame, KindStory, KindWebPage:
		return true
	default:
		return false
	}
}

func (x *Message) documentMedia(kind MessageKind) *DocumentMedia {
	if x == nil || x.Kind != kind || x.Media == nil {
		return nil
	}
	return x.Media.Document
}

func (x *Message) Photo() *PhotoMedia {
	if x == nil || x.Kind != KindPhoto || x.Media == nil {
		return nil
	}
	return x.Media.Photo
}

func (x *Message) Sticker() *DocumentMedia   { return x.documentMedia(KindSticker) }
func (x *Message) Animation() *DocumentMedia { return x.documentMedia(KindAnimation) }
func (x *Message) Video() *DocumentMedia     { return x.documentMedia(KindVideo) }
func (x *Message) Voice() *DocumentMedia     { return x.documentMedia(KindVoice) }
func (x *Message) VideoNote() *DocumentMedia { return x.documentMedia(KindVideoNote) }
func (x *Message) Audio() *DocumentMedia     { return x.documentMedia(KindAudio) }
func (x *Message) Document() *DocumentMedia  { return x.documentMedia(KindDocument) }

func (x *Message) Location() *LocationMedia {
	if x == nil || x.Media == nil {
		return nil
	}
	if x.Kind == KindLocation {
		return x.Media.Location
	}
	if x.Kind == KindVenue && x.Media.Venue != nil {
		return &x.Media.Venue.Location
	}
	return nil
}

func (x *Message) Venue() *VenueMedia {
	if x == nil || x.Kind != KindVenue || x.Media == nil {
		return nil
	}
	return x.Media.Venue
}

func (x *Message) Contact() *ContactMedia {
	if x == nil || x.Kind != KindContact || x.Media == nil {
		return nil
	}
	return x.Media.Contact
}

func (x *Message) Poll() *PollMedia {
	if x == nil || x.Kind != KindPoll || x.Media == nil {
		return nil
	}
	return x.Media.Poll
}

func (x *Message) Dice() *DiceMedia {
	if x == nil || x.Kind != KindDice || x.Media == nil {
		return nil
	}
	return x.Media.Dice
}

func (x *Message) Game() *GameMedia {
	if x == nil || x.Kind != KindGame || x.Media == nil {
		return nil
	}
	return x.Media.Game
}

func (x *Message) Story() *StoryMedia {
	if x == nil || x.Kind != KindStory || x.Media == nil {
		return nil
	}
	return x.Media.Story
}

func (x *Message) WebPage() *WebPageMedia {
	if x == nil || x.Kind != KindWebPage || x.Media == nil {
		return nil
	}
	return x.Media.WebPage
}

func decodeBotEntities(data []byte, name string) []Entity {
	value, ok := objectField(data, name)
	if !ok {
		return nil
	}
	return decodeBotEntitiesValue(value)
}

func decodeBotEntitiesValue(value []byte) []Entity {
	if len(value) < 2 || value[0] != '[' {
		return nil
	}
	items := scanArray(value)
	if len(items) == 0 {
		return nil
	}
	result := make([]Entity, 0, len(items))
	for _, item := range items {
		entity := Entity{Raw: append([]byte(nil), item...)}
		visitObjectFields(item, func(key, val []byte) {
			switch string(key) {
			case "type":
				if entity.Type == "" {
					entity.Type = string(unquoteRaw(val))
				}
			case "offset":
				if v, ok := integer(val); ok {
					entity.Offset = int(v)
				}
			case "length":
				if v, ok := integer(val); ok {
					entity.Length = int(v)
				}
			case "url":
				if entity.URL == "" {
					entity.URL = string(unquoteRaw(val))
				}
			case "language":
				if entity.Language == "" {
					entity.Language = string(unquoteRaw(val))
				}
			case "custom_emoji_id":
				if entity.CustomEmojiID == "" {
					entity.CustomEmojiID = string(unquoteRaw(val))
				}
			case "user":
				if entity.User == nil {
					user := decodeUser(val)
					if user.ID != 0 {
						entity.User = &user
					}
				}
			}
		})
		result = append(result, entity)
	}
	return result
}

func scanArray(data []byte) [][]byte {
	index := skipSpace(data, 0)
	if index >= len(data) || data[index] != '[' {
		return nil
	}
	index++
	var result [][]byte
	for {
		index = skipSpace(data, index)
		if index >= len(data) || data[index] == ']' {
			return result
		}
		end, ok := scanValue(data, index)
		if !ok {
			return result
		}
		result = append(result, data[index:end])
		index = skipSpace(data, end)
		if index < len(data) && data[index] == ',' {
			index++
		}
	}
}

func parseFloat(data []byte) (float64, bool) {
	value, ok := integer(data)
	if ok {
		return float64(value), true
	}
	parsed, err := strconv.ParseFloat(string(data), 64)
	if err != nil {
		return 0, false
	}
	return parsed, true
}

func decodeBotReply(data []byte) *ReplyInfo {
	value, ok := objectField(data, "reply_to_message")
	if !ok {
		return nil
	}
	quote, _ := objectField(data, "quote")
	return decodeBotReplyValue(value, quote)
}

func decodeBotReplyValue(value, quote []byte) *ReplyInfo {
	result := &ReplyInfo{Raw: append([]byte(nil), value...)}
	if identifier, ok := objectField(value, "message_id"); ok {
		result.MessageID, _ = integer(identifier)
	}
	if len(quote) > 0 {
		result.Quote = stringField(quote, "text")
	}
	return result
}

func decodeBotForward(data []byte) *ForwardInfo {
	value, ok := objectField(data, "forward_origin")
	if !ok {
		return nil
	}
	return decodeBotForwardValue(value)
}

func decodeBotForwardValue(value []byte) *ForwardInfo {
	result := &ForwardInfo{Raw: append([]byte(nil), value...)}
	visitObjectFields(value, func(key, val []byte) {
		switch string(key) {
		case "date":
			if result.Date == 0 {
				result.Date, _ = integer(val)
			}
		case "author_signature":
			if result.Signature == nil {
				result.Signature = unquoteRaw(val)
			}
		case "sender_user":
			if result.FromUser == nil {
				user := decodeUser(val)
				if user.ID != 0 {
					result.FromUser = &user
				}
			}
		case "sender_user_name":
			if len(result.FromName) == 0 {
				result.FromName = unquoteRaw(val)
			}
		case "sender_chat":
			if result.FromChat == nil {
				chat := decodeChat(val)
				if chat.ID != 0 {
					result.FromChat = &chat
				}
			}
		case "chat":
			decoded := decodeChat(val)
			if decoded.ID != 0 {
				result.FromChat = &decoded
			}
		}
	})
	return result
}

func decodeBotPhotoSizes(data []byte) *PhotoMedia {
	value, ok := objectField(data, "photo")
	if !ok || len(value) < 2 || value[0] != '[' {
		return nil
	}
	items := scanArray(value)
	result := &PhotoMedia{}
	largest := int64(-1)
	for _, item := range items {
		size := PhotoSize{Raw: item}
		size.Type = stringField(item, "type")
		if width, ok := objectField(item, "width"); ok {
			size.Width, _ = integer(width)
		}
		if height, ok := objectField(item, "height"); ok {
			size.Height, _ = integer(height)
		}
		if sizeValue, ok := objectField(item, "file_size"); ok {
			size.Size, _ = integer(sizeValue)
		}
		size.FileID = stringField(item, "file_id")
		size.Unique = stringField(item, "file_unique_id")
		if size.Size >= largest {
			largest = size.Size
			result.FileID = size.FileID
			result.FileUniqueID = size.Unique
			result.Width = size.Width
			result.Height = size.Height
		}
		result.Sizes = append(result.Sizes, size)
	}
	if len(result.Sizes) == 0 {
		return nil
	}
	return result
}

func decodeBotDocumentMedia(data []byte, kind MessageKind) *DocumentMedia {
	result := &DocumentMedia{
		FileID:       stringField(data, "file_id"),
		FileUniqueID: stringField(data, "file_unique_id"),
		MIME:         stringField(data, "mime_type"),
		Name:         stringField(data, "file_name"),
	}
	if width, ok := objectField(data, "width"); ok {
		result.Width, _ = integer(width)
	}
	if height, ok := objectField(data, "height"); ok {
		result.Height, _ = integer(height)
	}
	if duration, ok := objectField(data, "duration"); ok {
		result.Duration, _ = integer(duration)
	}
	if size, ok := objectField(data, "file_size"); ok {
		result.Size, _ = integer(size)
	}
	result.Title = stringField(data, "title")
	result.Performer = stringField(data, "performer")
	switch kind {
	case KindSticker:
		result.Sticker = true
		if emoji := stringField(data, "custom_emoji_id"); len(emoji) > 0 {
			result.Emoji = true
			result.StickerFormat = Bytes([]byte("emoji"))
		} else if animated, ok := objectField(data, "is_animated"); ok && bytes.Equal(animated, []byte("true")) {
			result.StickerFormat = Bytes([]byte("animated"))
			result.Animated = true
		} else if video, ok := objectField(data, "is_video"); ok && bytes.Equal(video, []byte("true")) {
			result.StickerFormat = Bytes([]byte("video"))
		} else {
			result.StickerFormat = Bytes([]byte("static"))
		}
		if bytes.Equal(result.StickerFormat, []byte("animated")) {
			result.Animated = true
		}
	case KindAnimation:
		result.Animated = true
	case KindVoice:
		result.Voice = true
	case KindVideoNote:
		result.Round = true
	}
	return result
}

func decodeBotLocation(data []byte) LocationMedia {
	result := LocationMedia{}
	if latitude, ok := objectField(data, "latitude"); ok {
		result.Latitude, _ = parseFloat(latitude)
	}
	if longitude, ok := objectField(data, "longitude"); ok {
		result.Longitude, _ = parseFloat(longitude)
	}
	if period, ok := objectField(data, "live_period"); ok {
		result.Period, _ = integer(period)
		if result.Period > 0 {
			result.Live = true
		}
	}
	if heading, ok := objectField(data, "heading"); ok {
		result.Heading, _ = integer(heading)
	}
	if radius, ok := objectField(data, "proximity_alert_radius"); ok {
		result.Radius, _ = integer(radius)
	}
	if accuracy, ok := objectField(data, "horizontal_accuracy"); ok {
		result.Accuracy, _ = parseFloat(accuracy)
	}
	return result
}

func decodeBotMedia(message *Message, data []byte) bool {
	if value, ok := message.botField("sticker"); ok {
		message.Kind = KindSticker
		message.Media = &Media{Kind: KindSticker, Document: decodeBotDocumentMedia(value, KindSticker), Raw: value}
		return true
	}
	if value, ok := message.botField("animation"); ok {
		message.Kind = KindAnimation
		message.Media = &Media{Kind: KindAnimation, Document: decodeBotDocumentMedia(value, KindAnimation), Raw: value}
		return true
	}
	if value, ok := message.botField("photo"); ok {
		if photo := decodeBotPhotoSizes(data); photo != nil {
			message.Kind = KindPhoto
			message.Media = &Media{Kind: KindPhoto, Photo: photo, Raw: value}
			return true
		}
	}
	if value, ok := message.botField("video"); ok {
		message.Kind = KindVideo
		message.Media = &Media{Kind: KindVideo, Document: decodeBotDocumentMedia(value, KindVideo), Raw: value}
		return true
	}
	if value, ok := message.botField("voice"); ok {
		message.Kind = KindVoice
		message.Media = &Media{Kind: KindVoice, Document: decodeBotDocumentMedia(value, KindVoice), Raw: value}
		return true
	}
	if value, ok := message.botField("video_note"); ok {
		message.Kind = KindVideoNote
		media := decodeBotDocumentMedia(value, KindVideoNote)
		media.Round = true
		if media.Width == 0 {
			media.Width, _ = integer(mustField(value, "length"))
		}
		message.Media = &Media{Kind: KindVideoNote, Document: media, Raw: value}
		return true
	}
	if value, ok := message.botField("audio"); ok {
		message.Kind = KindAudio
		message.Media = &Media{Kind: KindAudio, Document: decodeBotDocumentMedia(value, KindAudio), Raw: value}
		return true
	}
	if value, ok := message.botField("document"); ok {
		message.Kind = KindDocument
		message.Media = &Media{Kind: KindDocument, Document: decodeBotDocumentMedia(value, KindDocument), Raw: value}
		return true
	}
	if value, ok := message.botField("venue"); ok {
		venue := &VenueMedia{
			Title:     stringField(value, "title"),
			Address:   stringField(value, "address"),
			Provider:  stringField(value, "provider"),
			VenueID:   stringField(value, "venue_id"),
			VenueType: stringField(value, "venue_type"),
		}
		if location, ok := objectField(value, "location"); ok {
			venue.Location = decodeBotLocation(location)
		}
		message.Kind = KindVenue
		message.Media = &Media{Kind: KindVenue, Venue: venue, Raw: value}
		return true
	}
	if value, ok := message.botField("location"); ok {
		location := decodeBotLocation(value)
		message.Kind = KindLocation
		message.Media = &Media{Kind: KindLocation, Location: &location, Raw: value}
		return true
	}
	if value, ok := message.botField("contact"); ok {
		contact := &ContactMedia{
			Phone:     stringField(value, "phone_number"),
			FirstName: stringField(value, "first_name"),
			LastName:  stringField(value, "last_name"),
			VCard:     stringField(value, "vcard"),
		}
		if identifier, ok := objectField(value, "user_id"); ok {
			contact.UserID, _ = integer(identifier)
		}
		message.Kind = KindContact
		message.Media = &Media{Kind: KindContact, Contact: contact, Raw: value}
		return true
	}
	if value, ok := message.botField("poll"); ok {
		poll := &PollMedia{Raw: append([]byte(nil), value...)}
		poll.Question = stringField(value, "question")
		if multiple, ok := objectField(value, "allows_multiple_answers"); ok {
			poll.Multiple = bytes.Equal(multiple, []byte("true"))
		}
		if anonymous, ok := objectField(value, "is_anonymous"); ok {
			poll.Anonymous = bytes.Equal(anonymous, []byte("true"))
		}
		if closed, ok := objectField(value, "is_closed"); ok {
			poll.Closed = bytes.Equal(closed, []byte("true"))
		}
		if period, ok := objectField(value, "open_period"); ok {
			poll.OpenPeriod, _ = integer(period)
		}
		if date, ok := objectField(value, "close_date"); ok {
			poll.CloseDate, _ = integer(date)
		}
		if options, ok := objectField(value, "options"); ok {
			for _, item := range scanArray(options) {
				answer := PollAnswer{Raw: append([]byte(nil), item...), Text: stringField(item, "text")}
				if voters, ok := objectField(item, "voter_count"); ok {
					answer.Voters, _ = integer(voters)
				}
				poll.Answers = append(poll.Answers, answer)
			}
		}
		if total, ok := objectField(value, "total_voter_count"); ok {
			poll.TotalVoters, _ = integer(total)
		}
		message.Kind = KindPoll
		message.Media = &Media{Kind: KindPoll, Poll: poll, Raw: value}
		return true
	}
	if value, ok := message.botField("dice"); ok {
		dice := &DiceMedia{Emoticon: stringField(value, "emoji")}
		if val, ok := objectField(value, "value"); ok {
			dice.Value, _ = integer(val)
		}
		message.Kind = KindDice
		message.Media = &Media{Kind: KindDice, Dice: dice, Raw: value}
		return true
	}
	if value, ok := message.botField("game"); ok {
		game := &GameMedia{Title: stringField(value, "title"), Description: stringField(value, "description"), Raw: append([]byte(nil), value...)}
		message.Kind = KindGame
		message.Media = &Media{Kind: KindGame, Game: game, Raw: value}
		return true
	}
	if value, ok := message.botField("story"); ok {
		story := &StoryMedia{Raw: append([]byte(nil), value...)}
		if identifier, ok := objectField(value, "story_id"); ok {
			story.ID, _ = integer(identifier)
		}
		message.Kind = KindStory
		message.Media = &Media{Kind: KindStory, Story: story, Raw: value}
		return true
	}
	return false
}

func mustField(data []byte, name string) []byte {
	value, ok := objectField(data, name)
	if !ok {
		return nil
	}
	return value
}

// Attrs already indexes the message for public dynamic access. Skip scanning
// the raw JSON for absent fields, preserving its original slices for hits.
func (m *Message) botField(name string) ([]byte, bool) {
	if m.Attrs != nil {
		if _, ok := m.Attrs[name]; !ok {
			return nil, false
		}
	}
	return objectField(m.Raw, name)
}

var botMediaMarkers = map[string]struct{}{
	"sticker": {}, "animation": {}, "photo": {}, "video": {}, "voice": {}, "video_note": {},
	"audio": {}, "document": {}, "venue": {}, "location": {}, "contact": {}, "poll": {},
	"dice": {}, "game": {}, "story": {},
}

var botServiceMarkers = map[string]struct{}{
	"new_chat_members": {}, "left_chat_member": {}, "new_chat_title": {}, "new_chat_photo": {}, "delete_chat_photo": {},
	"group_chat_created": {}, "supergroup_chat_created": {}, "channel_chat_created": {}, "migrate_from_chat_id": {},
	"migrate_to_chat_id": {}, "pinned_message": {}, "invoice": {}, "successful_payment": {}, "connected_website": {},
	"write_access_allowed": {}, "forum_topic_created": {}, "forum_topic_edited": {}, "forum_topic_closed": {},
	"forum_topic_reopened": {}, "video_chat_started": {}, "video_chat_ended": {}, "video_chat_participants_invited": {},
	"video_chat_scheduled": {}, "message_auto_delete_timer_changed": {}, "proximity_alert_triggered": {},
	"chat_background_set": {}, "gift": {}, "giveaway_created": {}, "giveaway_completed": {}, "giveaway_winners": {},
	"boost_added": {}, "shared": {}, "chat_shared": {}, "users_shared": {}, "checklist": {}, "checklist_tasks_added": {},
	"checklist_tasks_done": {}, "general_forum_topic_hidden": {}, "general_forum_topic_unhidden": {},
	"paid_message_price_changed": {}, "paid_messages_waived": {}, "direct_message_price_changed": {},
	"rich_message": {}, "widget": {}, "ton_wallet_transfer": {}, "unique_gift": {}, "gift_upgrade_sent": {},
}

func decodeBotService(message *Message) bool {
	if message.Attrs != nil {
		for key := range message.Attrs {
			if _, ok := botServiceMarkers[key]; ok {
				return true
			}
		}
		return false
	}
	for marker := range botServiceMarkers {
		if _, ok := message.botField(marker); ok {
			return true
		}
	}
	return false
}

func applyBotMedia(message *Message, data []byte) {
	if date, ok := objectField(data, "date"); ok {
		message.Date, _ = integer(date)
	}
	if from, ok := objectField(data, "from"); ok {
		value := decodeUser(from)
		if value.ID != 0 {
			message.From = &value
		}
	}
	message.Text = stringField(data, "text")
	message.Caption = stringField(data, "caption")
	message.Entities = decodeBotEntities(data, "entities")
	message.CaptionEntities = decodeBotEntities(data, "caption_entities")
	message.Reply = decodeBotReply(data)
	message.Forward = decodeBotForward(data)
	if grouped, ok := objectField(data, "media_group_id"); ok {
		if len(grouped) > 1 && grouped[0] == '"' {
			message.GroupedID, _ = strconv.ParseInt(string(grouped[1:len(grouped)-1]), 10, 64)
		}
	}
	if spoiler, ok := objectField(data, "has_media_spoiler"); ok {
		message.HasSpoiler = bytes.Equal(spoiler, []byte("true"))
	}
	if decodeBotService(message) {
		message.Kind = KindService
		return
	}
	if decodeBotMedia(message, data) {
		if message.Kind == KindPhoto && message.Media != nil && message.Media.Photo != nil && message.HasSpoiler {
			message.Media.Photo.HasSpoiler = true
		}
		if message.Media != nil && message.Media.Document != nil && message.HasSpoiler {
			message.Media.Document.HasSpoiler = true
		}
		return
	}
	if _, ok := objectField(data, "text"); ok {
		message.Kind = KindText
		return
	}
	message.Kind = KindUnknown
}

func dynamicList(value any) []tl.Dynamic {
	switch typed := value.(type) {
	case []tl.Dynamic:
		return typed
	case []any:
		result := make([]tl.Dynamic, 0, len(typed))
		for _, item := range typed {
			if dynamic, ok := item.(tl.Dynamic); ok {
				result = append(result, dynamic)
			}
		}
		return result
	default:
		return nil
	}
}

func dynamicString(value any) string {
	text, _ := value.(string)
	return text
}

func dynamicBytes(value any) []byte {
	data, _ := value.([]byte)
	return append([]byte(nil), data...)
}

func dynamicBool(value any) bool {
	yes, _ := value.(bool)
	return yes
}

func dynamicFloat(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case float32:
		return float64(typed)
	case int64:
		return float64(typed)
	case int32:
		return float64(typed)
	default:
		return 0
	}
}

func dynamicOptionalInt64(fields map[string]any, name string) (int64, bool) {
	value, ok := fields[name]
	if !ok {
		return 0, false
	}
	return dynamicInt64(value)
}

func decodeMTProtoEntities(value any) []Entity {
	items := dynamicList(value)
	if len(items) == 0 {
		return nil
	}
	result := make([]Entity, 0, len(items))
	for _, item := range items {
		entity := Entity{Type: mtEntityName(item.Name)}
		if offset, ok := dynamicOptionalInt64(item.Fields, "offset"); ok {
			entity.Offset = int(offset)
		}
		if length, ok := dynamicOptionalInt64(item.Fields, "length"); ok {
			entity.Length = int(length)
		}
		entity.URL = dynamicString(item.Fields["url"])
		entity.Language = dynamicString(item.Fields["language"])
		if custom, ok := dynamicOptionalInt64(item.Fields, "document_id"); ok {
			entity.CustomEmojiID = strconv.FormatInt(custom, 10)
		}
		if peer, ok := item.Fields["user_id"]; ok {
			if identifier, ok := dynamicInt64(peer); ok {
				user := User{ID: identifier}
				entity.User = &user
			}
		}
		result = append(result, entity)
	}
	return result
}

func mtEntityName(name string) string {
	switch name {
	case "messageEntityMention":
		return "mention"
	case "messageEntityHashtag":
		return "hashtag"
	case "messageEntityCashtag":
		return "cashtag"
	case "messageEntityBotCommand":
		return "bot_command"
	case "messageEntityUrl":
		return "url"
	case "messageEntityEmail":
		return "email"
	case "messageEntityPhoneNumber":
		return "phone_number"
	case "messageEntityBold":
		return "bold"
	case "messageEntityItalic":
		return "italic"
	case "messageEntityUnderline":
		return "underline"
	case "messageEntityStrike":
		return "strike"
	case "messageEntityPhone":
		return "phone_number"
	case "messageEntitySpoiler":
		return "spoiler"
	case "messageEntityCode":
		return "code"
	case "messageEntityPre":
		return "pre"
	case "messageEntityTextUrl":
		return "text_link"
	case "messageEntityTextMention":
		return "text_mention"
	case "messageEntityCustomEmoji":
		return "custom_emoji"
	case "messageEntityBlockquote":
		return "blockquote"
	default:
		trimmed := strings.TrimPrefix(name, "messageEntity")
		if trimmed == "" {
			return "unknown"
		}
		return strings.ToLower(trimmed[:1]) + trimmed[1:]
	}
}

func decodeMTProtoReply(value any) *ReplyInfo {
	header, ok := value.(tl.Dynamic)
	if !ok {
		return nil
	}
	result := &ReplyInfo{}
	if identifier, ok := dynamicOptionalInt64(header.Fields, "reply_to_msg_id"); ok {
		result.MessageID = identifier
	}
	if quote := dynamicString(header.Fields["quote_text"]); quote != "" {
		result.Quote = Bytes([]byte(quote))
	}
	if result.MessageID == 0 && result.Quote == nil {
		return nil
	}
	return result
}

func decodeMTProtoForward(value any) *ForwardInfo {
	header, ok := value.(tl.Dynamic)
	if !ok {
		return nil
	}
	result := &ForwardInfo{}
	if date, ok := dynamicOptionalInt64(header.Fields, "date"); ok {
		result.Date = date
	}
	if author := dynamicString(header.Fields["post_author"]); author != "" {
		result.Signature = Bytes([]byte(author))
	}
	if name := dynamicString(header.Fields["from_name"]); name != "" {
		result.FromName = Bytes([]byte(name))
	}
	if peer, ok := header.Fields["from_id"]; ok {
		chat := dynamicChat(peer)
		if chat.ID != 0 {
			if chat.Type.Equal("private") {
				user := User{ID: chat.ID}
				result.FromUser = &user
			} else {
				result.FromChat = &chat
			}
		}
	}
	if result.Date == 0 && result.FromUser == nil && result.FromChat == nil && result.FromName == nil {
		return nil
	}
	return result
}

func decodeMTProtoPhoto(media tl.Dynamic) *PhotoMedia {
	result := &PhotoMedia{HasSpoiler: dynamicBool(media.Fields["spoiler"]), Live: dynamicBool(media.Fields["live_photo"])}
	photo, ok := media.Fields["photo"].(tl.Dynamic)
	if !ok {
		return result
	}
	result.ID, _ = dynamicInt64(photo.Fields["id"])
	result.AccessHash, _ = dynamicInt64(photo.Fields["access_hash"])
	result.FileReference = dynamicBytes(photo.Fields["file_reference"])
	for _, item := range dynamicList(photo.Fields["sizes"]) {
		size := PhotoSize{Type: Bytes([]byte(dynamicString(item.Fields["type"])))}
		if width, ok := dynamicOptionalInt64(item.Fields, "w"); ok {
			size.Width = width
		}
		if height, ok := dynamicOptionalInt64(item.Fields, "h"); ok {
			size.Height = height
		}
		if value, ok := dynamicOptionalInt64(item.Fields, "size"); ok {
			size.Size = value
		}
		if data, present := item.Fields["bytes"]; present {
			size.Data = dynamicBytes(data)
		}
		if size.Width > 0 && size.Height > 0 && size.Size > 0 {
			result.Width = size.Width
			result.Height = size.Height
		}
		result.Sizes = append(result.Sizes, size)
	}
	return result
}

func decodeMTProtoDocument(media tl.Dynamic) (MessageKind, *DocumentMedia) {
	document, ok := media.Fields["document"].(tl.Dynamic)
	if !ok {
		return KindUnknown, nil
	}
	result := &DocumentMedia{
		ID:            mustInt64(document.Fields["id"]),
		AccessHash:    mustInt64(document.Fields["access_hash"]),
		FileReference: dynamicBytes(document.Fields["file_reference"]),
		MIME:          Bytes([]byte(dynamicString(document.Fields["mime_type"]))),
		Size:          mustInt64(document.Fields["size"]),
	}
	voiceFlag := dynamicBool(media.Fields["voice"])
	roundFlag := dynamicBool(media.Fields["round"])
	videoFlag := dynamicBool(media.Fields["video"])
	result.HasSpoiler = dynamicBool(media.Fields["spoiler"])
	var hasSticker, hasAnimated, hasCustomEmoji bool
	var audioDuration, videoDuration, width, height int64
	var audioVoice, audioRound bool
	for _, attribute := range dynamicList(document.Fields["attributes"]) {
		switch attribute.Name {
		case "documentAttributeFilename":
			result.Name = Bytes([]byte(dynamicString(attribute.Fields["file_name"])))
		case "documentAttributeAudio":
			audioDuration = mustInt64(attribute.Fields["duration"])
			audioVoice = dynamicBool(attribute.Fields["voice"])
			result.Title = Bytes([]byte(dynamicString(attribute.Fields["title"])))
			result.Performer = Bytes([]byte(dynamicString(attribute.Fields["performer"])))
			if waveform, ok := attribute.Fields["waveform"]; ok {
				result.Waveform = dynamicBytes(waveform)
			}
		case "documentAttributeVideo":
			videoDuration = mustInt64(attribute.Fields["duration"])
			width = mustInt64(attribute.Fields["w"])
			height = mustInt64(attribute.Fields["h"])
			audioRound = dynamicBool(attribute.Fields["round_message"])
		case "documentAttributeAnimated":
			hasAnimated = true
		case "documentAttributeSticker":
			hasSticker = true
		case "documentAttributeCustomEmoji":
			hasCustomEmoji = true
		}
	}
	mime := strings.ToLower(string(result.MIME))
	switch {
	case hasCustomEmoji:
		result.Sticker = true
		result.Emoji = true
		result.StickerFormat = Bytes([]byte("emoji"))
		result.Animated = true
		return KindSticker, result
	case hasSticker:
		result.Sticker = true
		switch {
		case hasAnimated || strings.Contains(mime, "tgs"):
			result.StickerFormat = Bytes([]byte("animated"))
			result.Animated = true
		case strings.Contains(mime, "webm") || width > 0 && videoDuration > 0 && !audioRound && strings.Contains(mime, "video"):
			result.StickerFormat = Bytes([]byte("video"))
		default:
			result.StickerFormat = Bytes([]byte("static"))
		}
		result.Duration = videoDuration
		result.Width = width
		result.Height = height
		return KindSticker, result
	case voiceFlag || audioVoice:
		result.Voice = true
		result.Duration = audioDuration
		return KindVoice, result
	case roundFlag || audioRound:
		result.Round = true
		result.Duration = videoDuration
		result.Width = width
		result.Height = height
		return KindVideoNote, result
	case hasAnimated:
		result.Animated = true
		result.Duration = videoDuration
		result.Width = width
		result.Height = height
		return KindAnimation, result
	case width == 0 && height == 0 && audioDuration > 0 && !voiceFlag:
		result.Duration = audioDuration
		return KindAudio, result
	case audioDuration > 0 || videoDuration > 0 || width > 0:
		if audioDuration > 0 && videoDuration == 0 && !videoFlag {
			result.Duration = audioDuration
			return KindAudio, result
		}
		result.Duration = videoDuration
		result.Width = width
		result.Height = height
		if videoFlag && !hasAnimated {
			return KindVideo, result
		}
		if audioDuration > 0 && videoDuration == 0 {
			return KindAudio, result
		}
		return KindVideo, result
	default:
		return KindDocument, result
	}
}

func mustInt64(value any) int64 {
	result, _ := dynamicInt64(value)
	return result
}

func decodeMTProtoMedia(message *Message, media tl.Dynamic) {
	message.Media = &Media{Source: media}
	switch media.Name {
	case "messageMediaPhoto":
		message.Media.Kind = KindPhoto
		message.Media.Photo = decodeMTProtoPhoto(media)
		message.Kind = KindPhoto
	case "messageMediaDocument":
		kind, document := decodeMTProtoDocument(media)
		message.Media.Kind = kind
		message.Media.Document = document
		message.Kind = kind
		if kind == KindUnknown && document == nil {
			message.Kind = KindUnknown
		}
	case "messageMediaGeo", "messageMediaGeoLive":
		location := &LocationMedia{
			Latitude:  dynamicFloat(media.Fields["lat"]),
			Longitude: dynamicFloat(media.Fields["long"]),
			Live:      media.Name == "messageMediaGeoLive",
		}
		if geo, ok := media.Fields["geo"].(tl.Dynamic); ok {
			location.Latitude = dynamicFloat(geo.Fields["lat"])
			location.Longitude = dynamicFloat(geo.Fields["long"])
		}
		if heading, ok := dynamicOptionalInt64(media.Fields, "heading"); ok {
			location.Heading = heading
		}
		if period, ok := dynamicOptionalInt64(media.Fields, "period"); ok {
			location.Period = period
		}
		if radius, ok := dynamicOptionalInt64(media.Fields, "proximity_notification_radius"); ok {
			location.Radius = radius
		}
		message.Media.Location = location
		message.Kind = KindLocation
	case "messageMediaVenue":
		venue := &VenueMedia{
			Title:     Bytes([]byte(dynamicString(media.Fields["title"]))),
			Address:   Bytes([]byte(dynamicString(media.Fields["address"]))),
			Provider:  Bytes([]byte(dynamicString(media.Fields["provider"]))),
			VenueID:   Bytes([]byte(dynamicString(media.Fields["venue_id"]))),
			VenueType: Bytes([]byte(dynamicString(media.Fields["venue_type"]))),
		}
		if geo, ok := media.Fields["geo"].(tl.Dynamic); ok {
			venue.Location = LocationMedia{Latitude: dynamicFloat(geo.Fields["lat"]), Longitude: dynamicFloat(geo.Fields["long"])}
		}
		message.Media.Venue = venue
		message.Kind = KindVenue
	case "messageMediaContact":
		contact := &ContactMedia{
			Phone:     Bytes([]byte(dynamicString(media.Fields["phone_number"]))),
			FirstName: Bytes([]byte(dynamicString(media.Fields["first_name"]))),
			LastName:  Bytes([]byte(dynamicString(media.Fields["last_name"]))),
			VCard:     Bytes([]byte(dynamicString(media.Fields["vcard"]))),
			UserID:    mustInt64(media.Fields["user_id"]),
		}
		message.Media.Contact = contact
		message.Kind = KindContact
	case "messageMediaPoll":
		poll := &PollMedia{Source: media}
		if pollValue, ok := media.Fields["poll"].(tl.Dynamic); ok {
			question, _ := pollValue.Fields["question"].(tl.Dynamic)
			if question.Name == "textWithEntities" || question.Name == "TextWithEntities" {
				poll.Question = Bytes([]byte(dynamicString(question.Fields["text"])))
			} else {
				poll.Question = Bytes([]byte(dynamicString(pollValue.Fields["question"])))
			}
			poll.Multiple = dynamicBool(pollValue.Fields["multiple_choice"])
			poll.Quiz = dynamicBool(pollValue.Fields["quiz"])
			poll.Closed = dynamicBool(pollValue.Fields["closed"])
			poll.Anonymous = !dynamicBool(pollValue.Fields["public_voters"])
			poll.OpenPeriod = mustInt64(pollValue.Fields["close_period"])
			poll.CloseDate = mustInt64(pollValue.Fields["close_date"])
			poll.TotalVoters = mustInt64(pollValue.Fields["total_voters"])
			for _, answer := range dynamicList(pollValue.Fields["answers"]) {
				text, _ := answer.Fields["text"].(tl.Dynamic)
				item := PollAnswer{Raw: nil}
				if text.Name == "textWithEntities" || text.Name == "TextWithEntities" {
					item.Text = Bytes([]byte(dynamicString(text.Fields["text"])))
				} else {
					item.Text = Bytes([]byte(dynamicString(answer.Fields["text"])))
				}
				if voters, ok := dynamicOptionalInt64(answer.Fields, "voters"); ok {
					item.Voters = voters
				}
				poll.Answers = append(poll.Answers, item)
			}
		}
		message.Media.Poll = poll
		message.Kind = KindPoll
	case "messageMediaDice":
		dice := &DiceMedia{
			Emoticon: Bytes([]byte(dynamicString(media.Fields["emoticon"]))),
			Value:    mustInt64(media.Fields["value"]),
		}
		message.Media.Dice = dice
		message.Kind = KindDice
	case "messageMediaWebPage":
		page := &WebPageMedia{Source: media}
		if value, ok := media.Fields["webpage"].(tl.Dynamic); ok {
			page.ID = mustInt64(value.Fields["id"])
			page.URL = Bytes([]byte(dynamicString(value.Fields["url"])))
			page.Title = Bytes([]byte(dynamicString(value.Fields["title"])))
			page.Description = Bytes([]byte(dynamicString(value.Fields["description"])))
		}
		message.Media.WebPage = page
		message.Kind = KindWebPage
	case "messageMediaGame":
		game := &GameMedia{Source: media}
		if value, ok := media.Fields["game"].(tl.Dynamic); ok {
			game.Title = Bytes([]byte(dynamicString(value.Fields["title"])))
			game.Description = Bytes([]byte(dynamicString(value.Fields["description"])))
		}
		message.Media.Game = game
		message.Kind = KindGame
	case "messageMediaStory":
		story := &StoryMedia{Source: media}
		story.PeerID = mustInt64(media.Fields["id"])
		if peer, ok := media.Fields["peer"]; ok {
			if chat := dynamicChat(peer); chat.ID != 0 {
				story.PeerID = chat.ID
			}
		}
		message.Media.Story = story
		message.Kind = KindStory
	default:
		message.Kind = KindUnknown
	}
}

func applyMTProtoFields(message *Message, value tl.Dynamic) {
	if dynamicBool(value.Fields["silent"]) {
		message.Silent = true
	}
	if dynamicBool(value.Fields["out"]) {
		message.Outgoing = true
	}
	if entities := dynamicList(value.Fields["entities"]); len(entities) > 0 {
		message.Entities = decodeMTProtoEntities(value.Fields["entities"])
	}
	if reply := decodeMTProtoReply(value.Fields["reply_to"]); reply != nil {
		message.Reply = reply
	}
	if forward := decodeMTProtoForward(value.Fields["fwd_from"]); forward != nil {
		message.Forward = forward
	}
	if grouped, ok := dynamicOptionalInt64(value.Fields, "grouped_id"); ok {
		message.GroupedID = grouped
	}
	if media, ok := value.Fields["media"].(tl.Dynamic); ok {
		decodeMTProtoMedia(message, media)
		return
	}
	if action, ok := value.Fields["action"].(tl.Dynamic); ok {
		message.Kind = KindService
		message.Media = &Media{Kind: KindService, Source: action}
		return
	}
	if _, hasText := value.Fields["message"]; hasText {
		message.Kind = KindText
		return
	}
	message.Kind = KindUnknown
}
