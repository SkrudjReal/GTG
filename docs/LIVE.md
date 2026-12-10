# Live bot tests

Scope: owner private chat (GTG_CHAT_ID=7610246474) and own test chats only;
message budget <= 20 per run; own messages deleted where the harness does it;
no resetAuthorizations / logOut / deleteAccount / 2FA changes; no new bots or
chats. Bot API and MTProto are both exercised by the battery (L1/L13 = Bot API,
L2/L5/L7/L8 = MTProto).

## 2026-12-09 — battery BLOCKED (external)

Commands run (fresh build of cmd/gtg-live):

    gtg-live --live --steps L1,L2,L5,L7,L8
    gtg-live --live --steps L13 --media-dir /home/user/gtg/media

Result: every step failed against Telegram itself, before any protocol work:

| step | check | result | detail |
|------|-------|--------|--------|
| L1 | getMe | FAIL | Bot API 401 Unauthorized |
| L2 | bot-getMe | FAIL | Bot API 401 Unauthorized (bootstrap skipped) |
| L5 | restore-getUsers | FAIL | revoked session; users.getUsers on a revoked key surfaces as decode error "Vector<User> invalid TL value" (legacy expect-path quirk, see note) |
| L7 | getState | FAIL | RPC 401 SESSION_REVOKED |
| L8 | saveFilePart | FAIL | RPC 401 SESSION_REVOKED |

Direct probe outside the harness: `GET /bot<token>/getMe` at api.telegram.org
answers `{"ok":false,"error_code":401,"description":"Unauthorized"}`. The bot
token supplied for this stage is therefore invalid/revoked server-side, and
the stored bot session key was revoked with it (consistent with a token reset).
The MTProto transport itself works: Telegram servers answered, the refusal is
authentication, not connectivity.

Note on L5: on a revoked key the server returns rpc_error; the legacy result
path with expected type Vector<User> fails shape decoding first and reports
"cannot decode Vector<User>". The dynamic object path (InvokeObject) reports
rpc_error properly. This is a legacy-path quirk, not a migration regression;
client e2e and the whole unit suite are green.

## Blocked items and exact rerun commands

With a fresh bot token (BotFather -> /revoke or a new bot) in GTG_BOT_TOKEN:

    gtg-live --live --steps L1,L2,L5,L7,L8     # Bot API + MTProto battery
    gtg-live --live --steps L13 --media-dir /home/user/gtg/media
    GTG_CHAT_ID=<test supergroup id>  gtg-live --live --send-file <file> --chat-type group --confirm-chat
    GTG_CHAT_ID=<test channel id>     gtg-live --live --send-file <file> --chat-type channel --confirm-chat

L2 rebuilds the bot vault (auth.importBotAuthorization) after the token change.
Own test chats seen in the bot vault: two channel-kind peers (one supergroup,
one broadcast channel in Telegram terms); both are safe targets. After L13,
delete the sent matrix messages via bot deleteMessage (the harness does not).

## Results

L1, L2, L5, L7, L8, L13, group send, channel send: **BLOCKED 2026-12-09 —
bot token revoked at Telegram (401 Unauthorized / SESSION_REVOKED)**. Unit
suite for the migrated dynamic core (tlpack, views, client e2e/soak/media-wire
fakes, updates, entities, auth, api, runtime): all PASS.
