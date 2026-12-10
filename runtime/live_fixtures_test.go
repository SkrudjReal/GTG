package runtime

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/i-execute/GTG/schema"
)

func TestLiveCaptureFixtures(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "live", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("fixtures: %v (%d)", err, len(files))
	}
	mediaNames := map[string]string{
		"poll":       "messageMediaPoll",
		"dice":       "messageMediaDice",
		"location":   "messageMediaGeo",
		"contact":    "messageMediaContact",
		"document":   "messageMediaDocument",
		"sticker":    "messageMediaDocument",
		"animation":  "messageMediaDocument",
		"photo":      "messageMediaPhoto",
		"video":      "messageMediaDocument",
		"voice":      "messageMediaDocument",
		"audio":      "messageMediaDocument",
		"video_note": "messageMediaDocument",
		"text":       "",
		"service":    "",
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var entry map[string]any
		if err := json.Unmarshal(data, &entry); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		kind, _ := entry["kind"].(string)
		transport, _ := entry["transport"].(string)
		if kind == "" || transport == "" {
			t.Fatalf("%s: missing kind/transport", file)
		}
		if transport == "bot" {
			raw, _ := entry["update_json"].(string)
			if raw == "" {
				t.Fatalf("%s: missing update_json", file)
			}
			wrapped := `{"update_id":1,"message":` + raw + `}`
			update, err := DecodeBotUpdate([]byte(wrapped))
			if err != nil {
				t.Fatalf("%s: decode update: %v", file, err)
			}
			message := update.PrimaryMessage()
			if message == nil {
				t.Fatalf("%s: nil message", file)
			}
			if message.Kind.String() != kind {
				t.Fatalf("%s: kind %s != %s", file, message.Kind.String(), kind)
			}
			continue
		}
		hexValue, _ := entry["media_tl_hex"].(string)
		expected := mediaNames[kind]
		if expected == "" {
			if hexValue == "" {
				continue
			}
			t.Fatalf("%s: unexpected media for kind %s", file, kind)
		}
		if hexValue == "" {
			t.Fatalf("%s: missing media_tl_hex", file)
		}
		raw, err := hex.DecodeString(hexValue)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		media, _, err := schema.BuiltinSchema().Decode(raw)
		if err != nil {
			t.Fatalf("%s: decode media: %v", file, err)
		}
		if media.Name != expected {
			t.Fatalf("%s: media %s != %s", file, media.Name, expected)
		}
		message := &Message{Kind: parseKindString(kind), Media: &Media{Kind: parseKindString(kind), Source: media}}
		if message.Kind == KindUnknown {
			t.Fatalf("%s: unknown kind %s", file, kind)
		}
	}
}

func parseKindString(value string) MessageKind {
	switch value {
	case "text":
		return KindText
	case "sticker":
		return KindSticker
	case "animation":
		return KindAnimation
	case "photo":
		return KindPhoto
	case "video":
		return KindVideo
	case "voice":
		return KindVoice
	case "video_note":
		return KindVideoNote
	case "audio":
		return KindAudio
	case "document":
		return KindDocument
	case "location":
		return KindLocation
	case "contact":
		return KindContact
	case "poll":
		return KindPoll
	case "dice":
		return KindDice
	case "service":
		return KindService
	default:
		return KindUnknown
	}
}
