# GTG

Pure-Go library for Telegram: Bot API and MTProto clients, dynamic TL core,
crypto-agile transport. MIT licensed, no cgo, no code generation.

## Dynamic schema first

The TL schema is pulled and compiled at runtime: no code generation, no
client rebuild when Telegram adds new methods or layers. The client starts
from a small builtin core, loads the full schema dynamically, and switches
layers on the fly. This is the first-class design principle of the project:
`schema.BuildSchema`, `cmd/gtg schema fetch|diff|verify|use`, and the
scheduled `schema-update` workflow all serve it.

## Install

```sh
go get github.com/i-execute/GTG@v0.2.0
```

## Quick start

1. Create a bot with @BotFather and copy the token.
2. Send a message:

```go
package main

import (
	"context"
	"os"

	"github.com/i-execute/GTG/botapi"
)

func main() {
	bot, err := botapi.New(os.Getenv("BOT_TOKEN"))
	if err != nil {
		panic(err)
	}
	_, err = bot.Call(context.Background(), "sendMessage", botapi.Params{
		"chat_id": os.Getenv("CHAT_ID"),
		"text":    "hello from GTG",
	})
	if err != nil {
		panic(err)
	}
}
```

Runnable examples (echo bot, media, inline, FSM, files, webhook, vault,
MTProxy, user session) live in `examples/`; `scripts/check-examples.sh`
runs them all.

## Capabilities

| Feature | Status |
| --- | --- |
| Bot API (HTTP/JSON, polling, webhook) | works, live-verified |
| MTProto (bot and user sessions) | works, live-verified (bot path) |
| Dynamic TL schema (layers 236/237) | works, live-verified |
| MTProto 2.0 transport, WebSocket | works, race-tested |
| MTProxy transports (ee/dd/plain) | implemented, locally tested |
| Turbo lanes: parallel file transfer up to 8 lanes | works, live-verified |
| Crypto agility: ml-kem-768, x25519, hybrid | works |
| Vault v3 GTC1 with post-quantum KEM, full SRP 2FA | works |
| Obfuscated release binaries (garble + BLA) | works, live-verified |

Full metrics, capability statuses, benchmark numbers and honest limits:
[docs/FINAL-ARCH-V2-REPORT.md](docs/FINAL-ARCH-V2-REPORT.md). Threat model
and obfuscation limits: [docs/SECURITY.md](docs/SECURITY.md).

## Tests and releases

Test files live in the `tests-archive` branch; CI restores the audited
corpus and gates on `scripts/test-essential.sh` (plain and `-race`).
Release artifacts are cross-compiled, obfuscated (`garble -literals`) and
hardened (BLA); every build is checksummed and string-scanned in CI.

## License

MIT — see [LICENSE](LICENSE).
