package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/i-execute/GTG/session"
	"github.com/i-execute/GTG/tl"
)

const testVaultHash = "gtg-live-test-api-hash"

func seedVault(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "vault.bin")
	credential, err := vaultCredential(testVaultHash)
	if err != nil {
		t.Fatalf("credential: %v", err)
	}
	defer credential.Destroy()
	store := session.NewStore()
	account := session.Account{
		Kind:       session.BotAccount,
		DCID:       2,
		DCs:        []session.DC{{ID: 2, Address: "149.154.167.91", Port: 443}},
		AuthKey:    make([]byte, 256),
		ServerSalt: [8]byte{1, 2, 3, 4, 5, 6, 7, 8},
		UserID:     5550000004,
		APIID:      55500005,
		BotToken:   []byte("token"),
		Layer:      233,
		Peers: []session.Peer{
			{ID: 5550000001, AccessHash: 9000000000000000001, Kind: "channel"},
			{ID: 5550000003, AccessHash: 9000000000000000002, Kind: "user"},
			{ID: 5550000002, AccessHash: 9000000000000000003, Kind: "channel"},
		},
		Updates: session.Updates{PTS: 4242, QTS: 7, Seq: 11, Date: 1700000000},
	}
	if err := store.Put("bot", account); err != nil {
		t.Fatalf("put: %v", err)
	}
	if err := session.SaveFile(path, store, credential); err != nil {
		t.Fatalf("save: %v", err)
	}
	store.Destroy()
	return path
}

func loadVault(t *testing.T, path string) session.Account {
	t.Helper()
	credential, err := vaultCredential(testVaultHash)
	if err != nil {
		t.Fatalf("credential: %v", err)
	}
	defer credential.Destroy()
	store, err := session.LoadFile(path, credential)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	defer store.Destroy()
	account, err := store.Get("bot")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	return account
}

func TestSaveVaultAccountPreservesFields(t *testing.T) {
	path := seedVault(t)
	if err := saveVaultAccount(path, testVaultHash, func(value *session.Account) error {
		value.ServerSalt = [8]byte{9, 9, 9, 9, 9, 9, 9, 9}
		return nil
	}); err != nil {
		t.Fatalf("save step: %v", err)
	}
	account := loadVault(t, path)
	if account.ServerSalt != [8]byte{9, 9, 9, 9, 9, 9, 9, 9} {
		t.Fatalf("salt not applied: %v", account.ServerSalt)
	}
	if len(account.Peers) != 3 {
		t.Fatalf("peers lost: %d", len(account.Peers))
	}
	if account.Updates.PTS != 4242 || account.Updates.QTS != 7 || account.Updates.Seq != 11 {
		t.Fatalf("updates lost: %+v", account.Updates)
	}
	if account.UserID != 5550000004 || account.APIID != 55500005 || account.Layer != 233 {
		t.Fatalf("session fields lost: user=%d api=%d layer=%d", account.UserID, account.APIID, account.Layer)
	}
	if len(account.AuthKey) == 0 {
		t.Fatal("auth key lost")
	}
}

func TestSaveVaultAccountSequentialStepsKeepState(t *testing.T) {
	path := seedVault(t)
	steps := []struct {
		name   string
		mutate func(*session.Account) error
	}{
		{"l2-session", func(value *session.Account) error {
			value.ServerSalt = [8]byte{9, 9, 9, 9, 9, 9, 9, 9}
			value.TimeOffset = 99
			return nil
		}},
		{"l3-peers", func(value *session.Account) error {
			value.Peers = append(value.Peers, session.Peer{ID: 111, AccessHash: 222, Kind: "user"})
			return nil
		}},
		{"l7-updates", func(value *session.Account) error {
			value.Updates = session.Updates{PTS: 555, QTS: 1, Seq: 2, Date: 3}
			return nil
		}},
	}
	for _, step := range steps {
		if err := saveVaultAccount(path, testVaultHash, step.mutate); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		account := loadVault(t, path)
		if len(account.Peers) < 3 {
			t.Fatalf("%s: peers lost (%d)", step.name, len(account.Peers))
		}
		if len(account.AuthKey) == 0 {
			t.Fatalf("%s: auth key lost", step.name)
		}
	}
	account := loadVault(t, path)
	if account.ServerSalt != [8]byte{9, 9, 9, 9, 9, 9, 9, 9} || account.TimeOffset != 99 {
		t.Fatalf("l2 fields lost: salt=%v offset=%d", account.ServerSalt, account.TimeOffset)
	}
	if len(account.Peers) != 4 {
		t.Fatalf("peer append lost: %d", len(account.Peers))
	}
	if account.Updates.PTS != 555 {
		t.Fatalf("updates lost: %+v", account.Updates)
	}
}

func TestSaveVaultAccountParallelWritesKeepData(t *testing.T) {
	path := seedVault(t)
	const writers = 8
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			errs <- saveVaultAccount(path, testVaultHash, func(value *session.Account) error {
				value.Peers = append(value.Peers, session.Peer{
					ID:         int64(1000 + index),
					AccessHash: int64(2000 + index),
					Kind:       "user",
				})
				return nil
			})
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("parallel save: %v", err)
		}
	}
	account := loadVault(t, path)
	seen := map[int64]bool{}
	for _, peer := range account.Peers {
		seen[peer.ID] = true
	}
	for _, id := range []int64{5550000001, 5550000003, 5550000002} {
		if !seen[id] {
			t.Fatalf("seed peer %d lost", id)
		}
	}
	for i := 0; i < writers; i++ {
		if !seen[int64(1000+i)] {
			t.Fatalf("concurrent peer %d lost", 1000+i)
		}
	}
	if account.Updates.PTS != 4242 {
		t.Fatalf("updates lost under parallel writes: %+v", account.Updates)
	}
}

func TestResolveSendTarget(t *testing.T) {
	account := session.Account{
		Peers: []session.Peer{
			{ID: 5550000003, AccessHash: 1, Kind: "user"},
			{ID: 5550000002, AccessHash: 2, Kind: "channel"},
			{ID: 555, AccessHash: 3, Kind: "chat"},
		},
	}
	cases := []struct {
		name     string
		chatID   string
		chatType string
		confirm  bool
		wantErr  string
		wantID   int64
	}{
		{name: "private default", chatID: "5550000003", chatType: "private", wantID: 5550000003},
		{name: "private empty type", chatID: "5550000003", chatType: "", wantID: 5550000003},
		{name: "private bot api id", chatID: "-1005550000003", chatType: "private", wantID: 5550000003},
		{name: "group needs confirm", chatID: "5550000002", chatType: "group", wantErr: "--confirm-chat"},
		{name: "group with confirm", chatID: "5550000002", chatType: "group", confirm: true, wantID: 5550000002},
		{name: "basic group with confirm", chatID: "555", chatType: "group", confirm: true, wantID: 555},
		{name: "channel needs confirm", chatID: "5550000002", chatType: "channel", wantErr: "--confirm-chat"},
		{name: "channel with confirm", chatID: "5550000002", chatType: "channel", confirm: true, wantID: 5550000002},
		{name: "private refuses group", chatID: "5550000002", chatType: "private", wantErr: "--chat-type"},
		{name: "group refuses user", chatID: "5550000003", chatType: "group", confirm: true, wantErr: "user"},
		{name: "channel refuses chat", chatID: "555", chatType: "channel", confirm: true, wantErr: "not a channel"},
		{name: "unknown peer", chatID: "999999", chatType: "private", wantErr: "not found in vault"},
		{name: "empty chat id", chatID: "", chatType: "private", wantErr: "empty or not a number"},
		{name: "bad chat type", chatID: "5550000003", chatType: "supergroup", wantErr: "unknown --chat-type"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			peer, err := resolveSendTarget(account, tc.chatID, tc.chatType, tc.confirm)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("want error %q, got peer %+v", tc.wantErr, peer)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error %q does not contain %q", err.Error(), tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if peer.ID != tc.wantID {
				t.Fatalf("peer id = %d, want %d", peer.ID, tc.wantID)
			}
		})
	}
}

func TestMatchAuthorizationFingerprint(t *testing.T) {
	fp := authorizationFingerprint{APIID: 37930389, DateCreated: 1796723373, DeviceModel: "GTG", Platform: "Web", AppName: "Creds", SystemVersion: "Go", IP: "203.0.113.7", Country: "NL"}
	dynFor := func(hash int64, current bool, mutate func(authorizationFingerprint) authorizationFingerprint) tl.Dynamic {
		value := mutate(fp)
		return tl.Dynamic{Name: "authorization", Fields: map[string]any{
			"hash":           hash,
			"current":        current,
			"api_id":         value.APIID,
			"date_created":   value.DateCreated,
			"device_model":   value.DeviceModel,
			"platform":       value.Platform,
			"app_name":       value.AppName,
			"system_version": value.SystemVersion,
			"ip":             value.IP,
			"country":        value.Country,
		}}
	}
	same := func(v authorizationFingerprint) authorizationFingerprint { return v }
	identity := func(v authorizationFingerprint) authorizationFingerprint { return v }
	list := func(items ...tl.Dynamic) []any {
		out := make([]any, 0, len(items))
		for _, item := range items {
			out = append(out, item)
		}
		return out
	}
	cases := []struct {
		name string
		list []any
		want int
	}{
		{name: "exact one match", list: list(dynFor(11, false, identity), dynFor(22, true, identity)), want: 1},
		{name: "multiple matches", list: list(dynFor(11, false, identity), dynFor(12, false, identity), dynFor(22, true, identity)), want: 2},
		{name: "missing", list: list(dynFor(22, true, identity), dynFor(33, false, func(v authorizationFingerprint) authorizationFingerprint { v.Country = "DE"; return v })), want: 0},
		{name: "partial mismatch each field", list: func() []any {
			variants := []func(authorizationFingerprint) authorizationFingerprint{
				func(v authorizationFingerprint) authorizationFingerprint { v.APIID = v.APIID + 1; return v },
				func(v authorizationFingerprint) authorizationFingerprint { v.DateCreated = v.DateCreated + 1; return v },
				func(v authorizationFingerprint) authorizationFingerprint { v.DeviceModel = "Other"; return v },
				func(v authorizationFingerprint) authorizationFingerprint { v.Platform = "iOS"; return v },
				func(v authorizationFingerprint) authorizationFingerprint { v.AppName = "Other"; return v },
				func(v authorizationFingerprint) authorizationFingerprint { v.SystemVersion = "Android"; return v },
				func(v authorizationFingerprint) authorizationFingerprint { v.IP = "198.51.100.1"; return v },
				func(v authorizationFingerprint) authorizationFingerprint { v.Country = "DE"; return v },
			}
			items := []tl.Dynamic{}
			for _, mutate := range variants {
				items = append(items, dynFor(int64(100+len(items)), false, mutate))
			}
			return list(items...)
		}(), want: 0},
		{name: "current identical excluded", list: list(dynFor(22, true, identity)), want: 0},
		{name: "match requires full tuple", list: list(dynFor(44, false, same), dynFor(55, false, func(v authorizationFingerprint) authorizationFingerprint { v.IP = ""; return v })), want: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := len(matchAuthorizationFingerprint(tc.list, fp)); got != tc.want {
				t.Fatalf("matches = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestLoadAuthorizationFingerprint(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "login-vault.bin")
	if _, err := loadAuthorizationFingerprint(path); err == nil {
		t.Fatal("missing fingerprint must fail")
	}
	fp := authorizationFingerprint{APIID: 1, DateCreated: 2, DeviceModel: "GTG", Platform: "Web", AppName: "Creds", SystemVersion: "Go", IP: "192.0.2.10", Country: "NL"}
	data, err := json.Marshal(fp)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fingerprintPath(path), data, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadAuthorizationFingerprint(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded != fp {
		t.Fatalf("loaded %+v, want %+v", loaded, fp)
	}
	if err := os.WriteFile(fingerprintPath(path), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadAuthorizationFingerprint(path); err == nil {
		t.Fatal("corrupt fingerprint must fail")
	}
}

func TestIsAuthKeyDuplicated(t *testing.T) {
	if !isAuthKeyDuplicated("gtg: RPC 401 AUTH_KEY_DUPLICATED") {
		t.Fatal("RPC 401 AUTH_KEY_DUPLICATED must halt live work")
	}
	if isAuthKeyDuplicated("gtg: RPC 401 AUTH_KEY_UNREGISTERED") {
		t.Fatal("AUTH_KEY_UNREGISTERED is a dead credential, not a duplicated key")
	}
	if isAuthKeyDuplicated("") {
		t.Fatal("empty detail must not match")
	}
}

func TestFillSelfFromGetMe(t *testing.T) {
	account := session.Account{Kind: session.UserAccount, DCID: 2, APIID: 37930389, UserID: 0, AuthKey: make([]byte, 256)}
	filled := fillSelfFromGetMe(account, 5550000011, false)
	if filled.UserID != 5550000011 {
		t.Fatalf("user_id = %d, want 5550000011", filled.UserID)
	}
	if filled.Kind != session.UserAccount {
		t.Fatalf("kind = %v, want user", filled.Kind)
	}
	bot := fillSelfFromGetMe(account, 12345, true)
	if bot.Kind != session.BotAccount {
		t.Fatalf("kind = %v, want bot", bot.Kind)
	}
	bot.BotToken = []byte("12345:AA-example")
	exported, err := filled.PyrogramString()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := session.ParsePyrogram(exported)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.UserID != 5550000011 {
		t.Fatalf("pyrogram round trip user_id = %d, want 5550000011", parsed.UserID)
	}
	if parsed.APIID != 37930389 || parsed.DCID != 2 {
		t.Fatalf("pyrogram round trip dc/api_id mismatch: dc=%d api_id=%d", parsed.DCID, parsed.APIID)
	}
	botParsed, err := session.ParsePyrogram(mustPyrogramString(t, bot))
	if err != nil {
		t.Fatal(err)
	}
	if botParsed.Kind != session.BotAccount {
		t.Fatalf("pyrogram round trip kind = %v, want bot", botParsed.Kind)
	}
}

func mustPyrogramString(t *testing.T, account session.Account) string {
	t.Helper()
	value, err := account.PyrogramString()
	if err != nil {
		t.Fatal(err)
	}
	return value
}
