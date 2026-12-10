# GTG Cross-Language Benchmark Report

Reproducible benchmark suite lives in [`benchmarks/`](../benchmarks/README.md). Every contestant runs sequentially on the same machine with zero network jitter and no concurrent CPU contention.

## Environment

- **CPU / RAM**: AMD Ryzen 5 5500H · 30.9 GiB RAM · Windows x86-64
- **GTG**: `arch-v2` @ `98097fe`, Go 1.27.3 (`GOARCH=amd64`, zero-codegen `tlpack` + `amd64` asm `core`)
- **Rust**: `rustc 1.98.1 --release` (`x86_64-pc-windows-msvc`), `teloxide 0.17.0`, `grammers-crypto 0.12.0`, `grammers-tl-types 0.12.0`
- **Python**: CPython 3.12.10 x64, `aiogram 3.34.0` (`aiohttp 3.14.5`, `pydantic 2.14.4`), `kurigram 2.2.28` + C extension `tgcrypto 1.2.5`

---

## Track A — Bot API (HTTP/JSON, shared loopback server)

All three clients hit the same local HTTP/1.1 Keep-Alive mock Bot API server (`benchmarks/go/mockserver`) with identical JSON responses.

| Metric | **GTG** (Go) | **teloxide 0.17** (Rust) | **aiogram 3.34** (Python) | GTG vs teloxide | GTG vs aiogram |
| --- | ---: | ---: | ---: | ---: | ---: |
| **Cold start + `getMe`** *(median of 5 spawns)* | **18.2 ms** | 31.7 ms | 4,338.8 ms *(4.34 s)* | **1.7× faster** | **238× faster** |
| **Sequential `sendMessage`** *(500 req)* | **5,961 req/s** *(p99 0.60 ms)* | 5,304 req/s *(p99 0.35 ms)* | 2,235 req/s *(p99 1.04 ms)* | **1.12× faster** | **2.67× faster** |
| **Concurrent `sendMessage` (32 workers, 2,000 req)** | **28,436 req/s** *(p50 0.78 / p99 6.26 ms)* | 27,036 req/s *(p50 0.63 / p99 7.89 ms)* | 2,238 req/s *(p50 13.45 / p99 25.76 ms)* | **1.05× faster** | **12.7× faster** |
| **End-to-end `getUpdates → Router → sendMessage`** *(1,000 msg)* | 4,681 msg/s *(213.6 ms)* | **4,885 msg/s** *(204.7 ms)* | 1,310 msg/s *(763.6 ms)* | ~parity (-4%) | **3.57× faster** |
| **Peak RSS** | 17.2 MiB | **13.4 MiB** | 175.4 MiB | +3.8 MiB | **10.2× less RAM** |

---

## Track B — MTProto 2.0 + TL

Measures real MTProto 2.0 encryption + decryption (SHA-256 `msg_key` + KDF + AES-256-IGE round-trip) and binary TL serialization/deserialization (`messages.sendMessage`, `upload.saveBigFilePart`).

| Metric | **GTG** (Go `core` + `tlpack`) | **grammers 0.12** (Rust) | **kurigram 2.2.28 + tgcrypto** (Python+C) | GTG vs grammers | GTG vs kurigram |
| --- | ---: | ---: | ---: | ---: | ---: |
| **MTProto 2.0 Crypto 64 B** *(enc+dec)* | 680,423 ops/s *(1.47 µs)* | **758,153 ops/s** *(1.32 µs)* | 112,225 ops/s *(8.91 µs)* | 0.90× | **6.06× faster** |
| **MTProto 2.0 Crypto 4 KiB** *(enc+dec)* | **79,812 ops/s — 311.8 MB/s** *(12.5 µs)* | 30,759 ops/s — 120.2 MB/s *(32.5 µs)* | 14,212 ops/s — 55.5 MB/s *(70.4 µs)* | **2.59× faster** | **5.62× faster** |
| **MTProto 2.0 Crypto 512 KiB** *(file chunk)* | **693.4 ops/s — 346.7 MB/s** *(1.44 ms)* | 244.7 ops/s — 122.3 MB/s *(4.09 ms)* | 124.6 ops/s — 62.3 MB/s *(8.03 ms)* | **2.83× faster** | **5.57× faster** |
| **TL `messages.sendMessage`** *(enc+dec)* | 464,820 ops/s *(2.15 µs)* | **2,495,321 ops/s** *(0.40 µs)* | 126,775 ops/s *(7.89 µs)* | 0.19× *(dynamic vs static)* | **3.67× faster** |
| **TL `upload.saveBigFilePart` 512 KiB** *(enc+dec)* | 8,273 ops/s *(4.14 GB/s)* | **36,359 ops/s** *(18.18 GB/s)* | 10,432 ops/s *(5.22 GB/s)* | 0.23× | 0.79× |
| **Full MTProto 2.0 wire pipeline** *(TL enc → enc+dec → TL dec)* | 282,175 ops/s *(3.54 µs)* | **555,264 ops/s** *(1.80 µs)* | 38,669 ops/s *(25.86 µs)* | 0.51× | **7.30× faster** |
| **Peak RSS** | 34.1 MiB *(incl. Layer 236 compile in 16.1 ms)* | **10.4 MiB** | 83.4 MiB | +23.7 MiB | **2.45× less RAM** |

---

## Engineering Takeaways

1. **Bot API**: GTG matches Rust `teloxide` within ~5% (slightly ahead on cold start and 32-worker throughput; slightly behind on single-stream dispatch and RSS) and beats Python `aiogram` by **12.7×** under 32-way concurrency, **238×** on cold start, and **10.2×** on peak RAM.
2. **MTProto 2.0 Cryptography**: On realistic message and file-chunk payloads (4 KiB / 512 KiB), **GTG beats Rust `grammers-crypto` by 2.6×–2.83×** (346.7 MB/s vs 122.3 MB/s) and **`kurigram + tgcrypto` by 5.6×** thanks to GTG's `amd64` AES-NI/VAES + fused decrypt/SHA-256 assembly kernels (`openFused`), whereas `grammers-crypto` enforces `#![deny(unsafe_code)]`.
3. **TL Serialization Trade-off**: Rust `grammers-tl-types` is ~5× faster on small TL struct round-trips (0.40 µs vs 2.15 µs) because it compiles static generated Rust structs; GTG intentionally trades ~1.7 µs per small packet for **zero committed TL codegen** (`tlpack` compiles embedded/remote `.tl` layers in ~16 ms at runtime), while still outperforming `kurigram` by **3.67×** on TL and **7.3×** on the full MTProto 2.0 pipeline.
