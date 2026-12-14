package runtime

import (
	"errors"
	"github.com/i-execute/GTG/internal/mask"
	"strconv"

	"github.com/i-execute/GTG/tl"
)

var ErrInputMedia = errors.New("gtg runtime: input media rejected")

func entityToTL(value Entity) (tl.Dynamic, bool) {
	offset := int32(value.Offset)
	length := int32(value.Length)
	switch value.Type {
	case "mention":
		return tl.Dynamic{Name: "messageEntityMention", Fields: map[string]any{"offset": offset, "length": length}}, true
	case "hashtag":
		return tl.Dynamic{Name: "messageEntityHashtag", Fields: map[string]any{"offset": offset, "length": length}}, true
	case "cashtag":
		return tl.Dynamic{Name: "messageEntityCashtag", Fields: map[string]any{"offset": offset, "length": length}}, true
	case "bot_command":
		return tl.Dynamic{Name: "messageEntityBotCommand", Fields: map[string]any{"offset": offset, "length": length}}, true
	case "url":
		return tl.Dynamic{Name: "messageEntityUrl", Fields: map[string]any{"offset": offset, "length": length}}, true
	case "email":
		return tl.Dynamic{Name: "messageEntityEmail", Fields: map[string]any{"offset": offset, "length": length}}, true
	case "phone_number":
		return tl.Dynamic{Name: "messageEntityPhone", Fields: map[string]any{"offset": offset, "length": length}}, true
	case "bold":
		return tl.Dynamic{Name: "messageEntityBold", Fields: map[string]any{"offset": offset, "length": length}}, true
	case "italic":
		return tl.Dynamic{Name: "messageEntityItalic", Fields: map[string]any{"offset": offset, "length": length}}, true
	case "underline":
		return tl.Dynamic{Name: "messageEntityUnderline", Fields: map[string]any{"offset": offset, "length": length}}, true
	case "strike":
		return tl.Dynamic{Name: "messageEntityStrike", Fields: map[string]any{"offset": offset, "length": length}}, true
	case "spoiler":
		return tl.Dynamic{Name: "messageEntitySpoiler", Fields: map[string]any{"offset": offset, "length": length}}, true
	case "code":
		return tl.Dynamic{Name: "messageEntityCode", Fields: map[string]any{"offset": offset, "length": length}}, true
	case "pre":
		return tl.Dynamic{Name: "messageEntityPre", Fields: map[string]any{"offset": offset, "length": length, "language": string(value.Language)}}, true
	case "blockquote":
		return tl.Dynamic{Name: "messageEntityBlockquote", Fields: map[string]any{"offset": offset, "length": length}}, true
	case "text_link":
		return tl.Dynamic{Name: "messageEntityTextUrl", Fields: map[string]any{"offset": offset, "length": length, "url": string(value.URL)}}, true
	case "text_mention":
		if value.User == nil {
			return tl.Dynamic{}, false
		}
		return tl.Dynamic{Name: "messageEntityMentionName", Fields: map[string]any{"offset": offset, "length": length, "user_id": value.User.ID}}, true
	case "custom_emoji":
		identifier, err := strconv.ParseInt(value.CustomEmojiID, 10, 64)
		if err != nil {
			return tl.Dynamic{}, false
		}
		return tl.Dynamic{Name: "messageEntityCustomEmoji", Fields: map[string]any{"offset": offset, "length": length, "document_id": identifier}}, true
	default:
		return tl.Dynamic{}, false
	}
}

func entitiesToTL(values []Entity) *[]any {
	if len(values) == 0 {
		return nil
	}
	result := make([]any, 0, len(values))
	for _, value := range values {
		if converted, ok := entityToTL(value); ok {
			result = append(result, converted)
		}
	}
	if len(result) == 0 {
		return nil
	}
	return &result
}

func replyToTL(value *ReplyInfo) *tl.Dynamic {
	if value == nil || value.MessageID == 0 {
		return nil
	}
	fields := map[string]any{"flags": int32(0), "reply_to_msg_id": int32(value.MessageID)}
	if len(value.Quote) > 0 {
		fields["flags"] = int32(1 << 2)
		fields["quote_text"] = string(value.Quote)
	}
	converted := tl.Dynamic{Name: "inputReplyToMessage", Fields: fields}
	return &converted
}

func inputPhotoDynamic(value *PhotoMedia) tl.Dynamic {
	return tl.Dynamic{Name: "inputPhoto", Fields: map[string]any{
		"id":             value.ID,
		"access_hash":    value.AccessHash,
		"file_reference": value.FileReference,
	}}
}

func inputDocumentDynamic(value *DocumentMedia) tl.Dynamic {
	return tl.Dynamic{Name: "inputDocument", Fields: map[string]any{
		"id":             value.ID,
		"access_hash":    value.AccessHash,
		"file_reference": value.FileReference,
	}}
}

func inputGeoDynamic(value LocationMedia) tl.Dynamic {
	return tl.Dynamic{Name: "inputGeoPoint", Fields: map[string]any{
		"flags": int32(0),
		"lat":   value.Latitude,
		"long":  value.Longitude,
	}}
}

func pollToTL(value *PollMedia) tl.Dynamic {
	if value == nil {
		return tl.Dynamic{}
	}
	if value.Source.Name == "messageMediaPoll" {
		if poll, ok := value.Source.Fields["poll"].(tl.Dynamic); ok {
			fields := make(map[string]any, len(poll.Fields))
			for key, item := range poll.Fields {
				fields[key] = item
			}
			if answers, ok := fields["answers"]; ok {
				fields["answers"] = stripAnswerMedia(answers)
			}
			return tl.Dynamic{Name: "poll", Fields: fields}
		}
	}
	fields := map[string]any{"id": int64(0), "flags": int32(0), "hash": int64(0)}
	answers := make([]any, 0, len(value.Answers))
	for _, answer := range value.Answers {
		answers = append(answers, tl.Dynamic{Name: "pollAnswer", Fields: map[string]any{
			"flags":  int32(0),
			"text":   tl.Dynamic{Name: "textWithEntities", Fields: map[string]any{"text": string(answer.Text), "entities": []any{}}},
			"option": []byte(strconv.Itoa(len(answers))),
		}})
	}
	fields["question"] = tl.Dynamic{Name: "textWithEntities", Fields: map[string]any{"text": string(value.Question), "entities": []any{}}}
	fields["answers"] = answers
	if value.Multiple {
		fields["flags"] = int32(1 << 2)
	}
	if value.Quiz {
		fields["flags"] = fields["flags"].(int32) | 1<<3
	}
	if value.Closed {
		fields["flags"] = fields["flags"].(int32) | 1<<0
	}
	return tl.Dynamic{Name: "poll", Fields: fields}
}

func stripAnswerMedia(value any) any {
	convert := func(answer tl.Dynamic) tl.Dynamic {
		if _, hasMedia := answer.Fields["media"]; !hasMedia {
			return answer
		}
		fields := make(map[string]any, len(answer.Fields))
		for key, item := range answer.Fields {
			fields[key] = item
		}
		delete(fields, "media")
		if flags, ok := fields["flags"].(int32); ok {
			fields["flags"] = flags &^ (1 << 0)
		}
		return tl.Dynamic{Name: answer.Name, Fields: fields}
	}
	switch typed := value.(type) {
	case []any:
		result := make([]any, len(typed))
		for index, item := range typed {
			if answer, ok := item.(tl.Dynamic); ok {
				result[index] = convert(answer)
			} else {
				result[index] = item
			}
		}
		return result
	case []tl.Dynamic:
		result := make([]any, len(typed))
		for index, item := range typed {
			result[index] = convert(item)
		}
		return result
	default:
		return value
	}
}

func InputMediaFromMessage(value *Message) (tl.Dynamic, error) {
	if value == nil || value.Media == nil {
		return tl.Dynamic{}, ErrInputMedia
	}
	switch value.Kind {
	case KindPhoto:
		photo := value.Media.Photo
		if photo == nil || photo.ID == 0 {
			return tl.Dynamic{}, ErrInputMedia
		}
		flags := int32(0)
		fields := map[string]any{"id": inputPhotoDynamic(photo)}
		if photo.HasSpoiler || value.HasSpoiler {
			flags |= 1 << 1
			fields["spoiler"] = true
		}
		fields["flags"] = flags
		return tl.Dynamic{Name: "inputMediaPhoto", Fields: fields}, nil
	case KindVideo, KindAnimation, KindSticker, KindVoice, KindVideoNote, KindAudio, KindDocument:
		document := value.Media.Document
		if document == nil || document.ID == 0 {
			return tl.Dynamic{}, ErrInputMedia
		}
		flags := int32(0)
		fields := map[string]any{"id": inputDocumentDynamic(document)}
		if document.HasSpoiler || value.HasSpoiler {
			flags |= 1 << 2
			fields["spoiler"] = true
		}
		fields["flags"] = flags
		return tl.Dynamic{Name: "inputMediaDocument", Fields: fields}, nil
	case KindLocation:
		location := value.Media.Location
		if location == nil {
			return tl.Dynamic{}, ErrInputMedia
		}
		if location.Live {
			fields := map[string]any{"flags": int32(1 << 1), "geo_point": inputGeoDynamic(*location), "period": int32(location.Period)}
			if location.Heading > 0 {
				fields["flags"] = int32(1<<1) | 1<<2
				fields["heading"] = int32(location.Heading)
			}
			return tl.Dynamic{Name: "inputMediaGeoLive", Fields: fields}, nil
		}
		return tl.Dynamic{Name: "inputMediaGeoPoint", Fields: map[string]any{"geo_point": inputGeoDynamic(*location)}}, nil
	case KindVenue:
		venue := value.Media.Venue
		if venue == nil {
			return tl.Dynamic{}, ErrInputMedia
		}
		return tl.Dynamic{Name: "inputMediaVenue", Fields: map[string]any{
			"geo_point":  inputGeoDynamic(venue.Location),
			"title":      string(venue.Title),
			"address":    string(venue.Address),
			"provider":   string(venue.Provider),
			"venue_id":   string(venue.VenueID),
			"venue_type": string(venue.VenueType),
		}}, nil
	case KindContact:
		contact := value.Media.Contact
		if contact == nil {
			return tl.Dynamic{}, ErrInputMedia
		}
		return tl.Dynamic{Name: "inputMediaContact", Fields: map[string]any{
			"phone_number": string(contact.Phone),
			"first_name":   string(contact.FirstName),
			"last_name":    string(contact.LastName),
			"vcard":        string(contact.VCard),
		}}, nil
	case KindDice:
		dice := value.Media.Dice
		if dice == nil || len(dice.Emoticon) == 0 {
			return tl.Dynamic{}, ErrInputMedia
		}
		return tl.Dynamic{Name: "inputMediaDice", Fields: map[string]any{"emoticon": string(dice.Emoticon)}}, nil
	case KindPoll:
		poll := value.Media.Poll
		if poll == nil {
			return tl.Dynamic{}, ErrInputMedia
		}
		return tl.Dynamic{Name: "inputMediaPoll", Fields: map[string]any{"flags": int32(0), "poll": pollToTL(poll)}}, nil
	case KindWebPage:
		page := value.Media.WebPage
		if page == nil || len(page.URL) == 0 {
			return tl.Dynamic{}, ErrInputMedia
		}
		return tl.Dynamic{Name: "inputMediaWebPage", Fields: map[string]any{"flags": int32(0), "url": string(page.URL)}}, nil
	default:
		return tl.Dynamic{}, ErrInputMedia
	}
}

func SendMediaRequest(peer tl.Dynamic, value *Message, media tl.Dynamic, randomID int64) tl.Dynamic {
	fields := map[string]any{
		"flags":     int32(0),
		"peer":      peer,
		"media":     media,
		"message":   "",
		"random_id": randomID,
	}
	var flags int32
	if value != nil {
		var ents *[]any
		if value.Kind == KindText {
			fields["message"] = string(value.Text)
			ents = entitiesToTL(value.Entities)
		} else {
			fields["message"] = string(value.Caption)
			ents = entitiesToTL(value.CaptionEntities)
		}
		if ents != nil {
			fields["entities"] = *ents
			flags |= 1 << 3
		}
		if reply := replyToTL(value.Reply); reply != nil {
			fields["reply_to"] = *reply
			flags |= 1 << 0
		}
		if value.Silent {
			fields["silent"] = true
			flags |= 1 << 5
		}
	}
	fields["flags"] = flags
	return tl.Dynamic{Name: mask.MessagesSendMedia.String(), Fields: fields}
}

func SendMultiMediaRequest(peer tl.Dynamic, messages []Message, randomIDs []int64) tl.Dynamic {
	items := make([]any, 0, len(messages))
	for index := range messages {
		media, err := InputMediaFromMessage(&messages[index])
		if err != nil {
			continue
		}
		item := map[string]any{
			"flags":     int32(0),
			"media":     media,
			"random_id": randomIDs[index],
			"message":   string(messages[index].Caption),
		}
		if entities := entitiesToTL(messages[index].CaptionEntities); entities != nil {
			item["flags"] = int32(1 << 0)
			item["entities"] = *entities
		}
		items = append(items, tl.Dynamic{Name: "inputSingleMedia", Fields: item})
	}
	fields := map[string]any{
		"flags":       int32(0),
		"peer":        peer,
		"multi_media": items,
	}
	if len(messages) > 0 && messages[0].Reply != nil {
		if reply := replyToTL(messages[0].Reply); reply != nil {
			fields["reply_to"] = *reply
			fields["flags"] = int32(1 << 0)
		}
	}
	return tl.Dynamic{Name: mask.MessagesSendMultiMedia.String(), Fields: fields}
}

func ForwardMessagesRequest(fromPeer, toPeer tl.Dynamic, id int64, randomID int64) tl.Dynamic {
	return tl.Dynamic{
		Name: mask.MessagesForwardMessages.String(),
		Fields: map[string]any{
			"flags":       int32(1 << 11),
			"drop_author": true,
			"from_peer":   fromPeer,
			"to_peer":     toPeer,
			"id":          []any{int32(id)},
			"random_id":   []any{randomID},
		},
	}
}

func GetMessagesRequest(id int64) tl.Dynamic {
	return tl.Dynamic{
		Name:   mask.MessagesGetMessages.String(),
		Fields: map[string]any{"id": []any{int32(id)}},
	}
}
