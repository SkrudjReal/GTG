# GTG Cross-Language Benchmark Report

Reproducible benchmark suite lives in [`benchmarks/`](../benchmarks/README.md). Every contestant runs sequentially on the same machine with zero network jitter and no concurrent CPU contention.

## Environment

- **CPU / RAM**: AMD Ryzen 5 5500H · 30.9 GiB RAM · Windows x86-64
- **GTG**: `arch-v2-unified`, Go 1.27.4 (`GOARCH=amd64`, zero-codegen `tlpack` + `amd64` asm `core`)
- **Rust**: `rustc 1.98.1 --release` (`x86_64-pc-windows-msvc`), `teloxide 0.17.0`, `grammers-crypto 0.12.0`, `grammers-tl-types 0.12.0`
- **Python**: CPython 3.12.10 x64, `aiogram 3.34.0` (`aiohttp 3.14.5`, `pydantic 2.14.4`), `kurigram 2.2.28` + C extension `tgcrypto 1.2.5`

---

## Track A — Bot API (HTTP/JSON, shared loopback server)

All three clients hit the same local HTTP/1.1 Keep-Alive mock Bot API server (`benchmarks/go/mockserver`) with identical JSON responses.

| Metric | **GTG** (Go, optimized) | **teloxide 0.17** (Rust) | **aiogram 3.34** (Python) | GTG vs teloxide | GTG vs aiogram |
| --- | ---: | ---: | ---: | ---: | ---: |
| **Cold start + `getMe`** *(median of 5 spawns)* | **19.6 ms** | 33.1 ms | 4,338.8 ms *(4.34 s)* | **1.69× faster** | **221× faster** |
| **Sequential `sendMessage`** *(500 req)* | **5,674 req/s** | 5,481 req/s | 2,235 req/s | **1.04× faster** | **2.54× faster** |
| **Concurrent `sendMessage` (32 workers, 2,000 req)** | **32,168 req/s** | 26,792 req/s | 2,238 req/s | **1.20× faster** | **14.4× faster** |
| **End-to-end `getUpdates → Router → sendMessage`** *(1,000 msg)* | **5,202 msg/s** *(192.2 ms)* | 4,937 msg/s *(202.6 ms)* | 1,310 msg/s *(763.6 ms)* | **1.05× faster** | **3.97× faster** |
| **Peak RSS** | 16.9 MiB | **13.5 MiB** | 175.4 MiB | +3.4 MiB | **10.4× less RAM** |

---

## Track B — MTProto 2.0 + TL

Measures real MTProto 2.0 encryption + decryption (SHA-256 `msg_key` + KDF + AES-256-IGE round-trip) and binary TL serialization/deserialization (`messages.sendMessage`, `upload.saveBigFilePart`).

GTG is shown in **both** modes transparently:
- **`mtproto` (fresh allocs)**: calls `tlpack.Encode` + `tlpack.DecodeWith` allocating a fresh buffer/object each iteration (comparable to Rust `to_bytes()`).
- **`mtproto-reuse` (`EncodeTo` + `DecodeWithArena`)**: uses GTG's public buffer/arena reuse API (`0 allocs/op` on TL encode+decode, matching how `client/` reuses buffers).

| Metric | **GTG (`mtproto` / `mtproto-reuse`)** | **grammers 0.12** (Rust) | **kurigram 2.2.28 + tgcrypto** (Python+C) | GTG vs grammers | GTG vs kurigram |
| --- | ---: | ---: | ---: | ---: | ---: |
| **MTProto 2.0 Crypto 64 B** *(enc+dec)* | **1,101,746 ops/s** *(0.91 µs)* | 717,072 ops/s *(1.39 µs)* | 112,225 ops/s *(8.91 µs)* | **1.54× faster** | **9.82× faster** |
| **MTProto 2.0 Crypto 4 KiB** *(enc+dec)* | **81,126 ops/s — 316.9 MB/s** *(12.3 µs)* | 28,008 ops/s — 109.4 MB/s *(35.7 µs)* | 14,212 ops/s — 55.5 MB/s *(70.4 µs)* | **2.90× faster** | **5.71× faster** |
| **MTProto 2.0 Crypto 512 KiB** *(file chunk)* | **662.8 ops/s — 331.4 MB/s** *(1.51 ms)* | 219.5 ops/s — 109.7 MB/s *(4.56 ms)* | 124.6 ops/s — 62.3 MB/s *(8.03 ms)* | **3.02× faster** | **5.32× faster** |
| **TL `messages.sendMessage`** *(enc+dec)* | `mtproto`: 704,630 ops/s *(1.42 µs)* · **`reuse`: 2,313,679 ops/s** *(0.43 µs, 0 allocs)* | 2,138,900 ops/s *(0.47 µs)* | 126,775 ops/s *(7.89 µs)* | **1.08× faster** (`reuse`) | **18.3× faster** (`reuse`) |
| **TL `upload.saveBigFilePart` 512 KiB** *(enc+dec)* | `mtproto`: 4.40 GB/s · **`reuse`: 42.37 GB/s** *(84,737 ops/s, 0 allocs)* | 16.56 GB/s *(33,125 ops/s)* | 5.22 GB/s *(10,432 ops/s)* | **2.56× faster** (`reuse`) | **8.12× faster** (`reuse`) |
| **Full MTProto 2.0 wire pipeline** *(TL enc → enc+dec → TL dec)* | `mtproto`: 396,678 ops/s *(2.52 µs)* · **`reuse`: 675,327 ops/s** *(1.48 µs)* | 495,696 ops/s *(2.02 µs)* | 38,669 ops/s *(25.86 µs)* | **1.36× faster** (`reuse`) | **17.5× faster** (`reuse`) |
| **Peak RSS** | `mtproto`: 31.5 MiB · **`reuse`: 18.2 MiB** *(Layer 236 compile: 11.5 ms)* | **10.4 MiB** | 83.4 MiB | +7.8 MiB | **4.58× less RAM** |

---

### Reproducing TL buffer lifetimes

From the repository root, run the Go driver in separate processes to measure peak RSS for each mode:

```powershell
.\benchmarks\bin\gtgbench.exe --mode mtproto
.\benchmarks\bin\gtgbench.exe --mode mtproto-reuse
```

- `mtproto` measures allocating `Encode`/`DecodeWith` round-trips (closest to Rust `to_bytes()`).
- `mtproto-reuse` uses `tlpack.EncodeTo` with reusable output storage and `tlpack.DecodeWithArena` with arena reset inside the timed loop (`tl_send_allocs_per_op = 0`, `tl_512kib_allocs_per_op = 0` after warmup).
- Decoded strings and byte fields borrow the wire input in both Go modes. Each mode also measures the full pipeline; Go opens the packet it just sealed with random `[12, 64]`-byte padding, while the Rust driver opens a prebuilt server packet in a separate buffer.

---

## Engineering Takeaways

1. **Bot API**: After adding flat-`Params` JSON fast paths, bounded buffer pooling, and zero-copy update/router dispatch, **GTG beats Rust `teloxide 0.17` across all speed metrics** (cold start 1.69×, 32-worker throughput +20%, end-to-end update dispatch +5.4%) and outperforms Python `aiogram 3.34` by **14.4×** under concurrency and **10.4×** on peak RSS.
2. **MTProto 2.0 Cryptography**: Bounding outbound random padding to `[12, 64]` bytes (keeping randomization and preventing Telegram `-404`), eliminating intermediate digest/key copies, and optimizing single-block 52-byte KDF hashing pushed 64 B MTProto 2.0 crypto from 680k to **1.10M ops/s (0.91 µs)** — **GTG now beats Rust `grammers-crypto` across all three packet sizes (1.54× on 64 B, 2.90× on 4 KiB, 3.02× on 512 KiB)**.
3. **Zero-Codegen `tlpack` vs Static Rust Codegen**: With single-pass `EncodedSize`/`EncodeTo`, `[16]*Object` stack cycle checking, and `DecodeWithArena` (`0 allocs/op`), **dynamic zero-codegen `tlpack` beats Rust's statically generated `grammers-tl-types` on both small (`2.31M` vs `2.14M ops/s`) and 512 KiB (`42.4` vs `16.6 GB/s`) round-trips, as well as on the full MTProto 2.0 wire pipeline (`675k` vs `496k ops/s`, 1.36× faster)** — while compiling `.tl` schemas at runtime in **11.5 ms** with **18.2 MiB** peak RSS (-47% vs pre-optimization 34.1 MiB).
