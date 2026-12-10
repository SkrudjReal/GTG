# GTG Cross-Language Benchmarks

Reproducible loopback benchmark suite comparing **GTG (Go)** against **Rust (`teloxide`, `grammers`)** and **Python (`aiogram`, `kurigram` + `tgcrypto`)** across both Telegram protocols:

- **Track A — Bot API (HTTP/JSON)**: shared local HTTP/1.1 Keep-Alive loopback server (`benchmarks/go/mockserver`) measuring cold start (`getMe`), sequential `sendMessage`, 32-worker concurrent `sendMessage`, end-to-end `getUpdates → Router/Dispatcher → sendMessage` (1,000 updates), and peak RSS.
- **Track B — MTProto 2.0 + TL**: MTProto 2.0 AES-256-IGE + SHA-256 `msg_key` encrypt+decrypt round-trip (64 B, 4 KiB, 512 KiB), binary TL encode+decode (`messages.sendMessage`, `upload.saveBigFilePart`), full wire pipeline, and peak RSS.

## Prerequisites

- Go 1.27+ (builds as an isolated module via `benchmarks/go/go.mod`, zero dependencies added to root `go.mod`)
- Rust + Cargo (`--release`)
- Python 3.12 + `uv` (or `venv`/`pip`)

## Run

Windows (PowerShell):

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File benchmarks/run_all.ps1
```

Linux / macOS:

```sh
bash benchmarks/run_all.sh
```

See [docs/BENCHMARKS.md](../docs/BENCHMARKS.md) for the full recorded results, hardware environment, and engineering takeaways.
