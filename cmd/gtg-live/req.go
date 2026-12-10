package main

import "github.com/i-execute/GTG/tl"

func reqUpdateState() tl.Dynamic {
	return tl.Dynamic{Name: "updates.getState", Fields: map[string]any{}}
}

func reqHelpGetConfig() tl.Dynamic {
	return tl.Dynamic{Name: "help.getConfig", Fields: map[string]any{}}
}

func reqGetDifference(pts, date, qts int32) tl.Dynamic {
	return tl.Dynamic{Name: "updates.getDifference", Fields: map[string]any{"pts": pts, "date": date, "qts": qts}}
}

func reqGetUsers(self tl.Dynamic) tl.Dynamic {
	return tl.Dynamic{Name: "users.getUsers", Fields: map[string]any{"id": []any{self}}}
}

func reqInputUserSelf() tl.Dynamic {
	return tl.Dynamic{Name: "inputUserSelf", Fields: map[string]any{}}
}

func reqSendMessage(peer tl.Dynamic, message string, randomID int64) tl.Dynamic {
	return tl.Dynamic{Name: "messages.sendMessage", Fields: map[string]any{"peer": peer, "message": message, "random_id": randomID}}
}

func reqSendMedia(peer tl.Dynamic, media tl.Dynamic, message string, randomID int64) tl.Dynamic {
	return tl.Dynamic{Name: "messages.sendMedia", Fields: map[string]any{"peer": peer, "media": media, "message": message, "random_id": randomID}}
}

func reqEditMessage(peer tl.Dynamic, id int32, message string) tl.Dynamic {
	return tl.Dynamic{Name: "messages.editMessage", Fields: map[string]any{"peer": peer, "id": id, "message": message}}
}

func reqDeleteMessages(revoke bool, id int32) tl.Dynamic {
	return tl.Dynamic{Name: "messages.deleteMessages", Fields: map[string]any{"revoke": revoke, "id": []any{id}}}
}

func reqChannelDeleteMessages(channel tl.Dynamic, id int32) tl.Dynamic {
	return tl.Dynamic{Name: "channels.deleteMessages", Fields: map[string]any{"channel": channel, "id": []any{id}}}
}

func reqSaveFilePart(fileID int64, part int32, payload []byte) tl.Dynamic {
	return tl.Dynamic{Name: "upload.saveFilePart", Fields: map[string]any{"file_id": fileID, "file_part": part, "bytes": payload}}
}

func reqSaveBigFilePart(fileID int64, part int32, total int32, payload []byte) tl.Dynamic {
	return tl.Dynamic{Name: "upload.saveBigFilePart", Fields: map[string]any{"file_id": fileID, "file_part": part, "file_total_parts": total, "bytes": payload}}
}

func reqGetFile(location tl.Dynamic, offset int64, limit int32) tl.Dynamic {
	return tl.Dynamic{Name: "upload.getFile", Fields: map[string]any{"location": location, "offset": offset, "limit": limit}}
}

func reqInputFileBig(fileID int64, parts int32, name string) tl.Dynamic {
	return tl.Dynamic{Name: "inputFileBig", Fields: map[string]any{"id": fileID, "parts": parts, "name": name}}
}

func reqInputDocumentFileLocation(id int64, accessHash int64, fileReference []byte) tl.Dynamic {
	return tl.Dynamic{Name: "inputDocumentFileLocation", Fields: map[string]any{"id": id, "access_hash": accessHash, "file_reference": fileReference}}
}

func reqChannelGetMessages(channel tl.Dynamic, id tl.Dynamic) tl.Dynamic {
	return tl.Dynamic{Name: "channels.getMessages", Fields: map[string]any{"channel": channel, "id": []any{id}}}
}

func reqGetMessages(id tl.Dynamic) tl.Dynamic {
	return tl.Dynamic{Name: "messages.getMessages", Fields: map[string]any{"id": []any{id}}}
}
