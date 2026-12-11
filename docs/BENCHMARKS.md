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
| **Cold start + `getMe`** *(median of 5 spawns)* | **18.9 ms** | 33.0 ms | 4,361.4 ms *(4.36 s)* | **1.75× faster** | **231× faster** |
| **Sequential `sendMessage`** *(500 req)* | **6,820 req/s** | 5,971 req/s | 2,106 req/s | **1.14× faster** | **3.24× faster** |
| **Concurrent `sendMessage` (32 workers, 2,000 req)** | **35,253 req/s** *(p99 3.69 ms)* | 29,043 req/s *(p99 6.68 ms)* | 2,334 req/s *(p99 29.41 ms)* | **1.21× faster** | **15.1× faster** |
| **End-to-end `getUpdates → Router → sendMessage`** *(1,000 msg)* | **6,080 msg/s** *(164.5 ms)* | 5,234 msg/s *(191.0 ms)* | 1,279 msg/s *(781.8 ms)* | **1.16× faster** | **4.75× faster** |
| **Peak RSS** | 16.8 MiB | **13.5 MiB** | 174.9 MiB | +3.4 MiB | **10.4× less RAM** |

---

## Track B — MTProto 2.0 + TL

Measures real MTProto 2.0 encryption + decryption (SHA-256 `msg_key` + KDF + AES-256-IGE round-trip) and binary TL serialization/deserialization (`messages.sendMessage`, `upload.saveBigFilePart`).

GTG is shown in **both** modes transparently:
- **`mtproto` (fresh allocs)**: calls `tlpack.Encode` + `tlpack.DecodeWith` allocating a fresh buffer/object each iteration (comparable to Rust `to_bytes()`).
- **`mtproto-reuse` (`EncodeTo` + `DecodeWithArena`)**: uses GTG's public buffer/arena reuse API (`0 allocs/op` on TL encode+decode, matching how `client/` reuses buffers).

| Metric | **GTG (`mtproto` / `mtproto-reuse`)** | **grammers 0.12** (Rust) | **kurigram 2.2.28 + tgcrypto** (Python+C) | GTG vs grammers | GTG vs kurigram |
| --- | ---: | ---: | ---: | ---: | ---: |
| **MTProto 2.0 Crypto 64 B** *(enc+dec)* | **1,168,347 ops/s** *(0.86 µs)* | 749,016 ops/s *(1.34 µs)* | 110,940 ops/s *(9.01 µs)* | **1.56× faster** | **10.5× faster** |
| **MTProto 2.0 Crypto 4 KiB** *(enc+dec)* | **82,995 ops/s — 324.2 MB/s** *(12.0 µs)* | 30,624 ops/s — 119.6 MB/s *(32.7 µs)* | 14,468 ops/s — 56.5 MB/s *(69.1 µs)* | **2.71× faster** | **5.74× faster** |
| **MTProto 2.0 Crypto 512 KiB** *(file chunk)* | **680.6 ops/s — 340.3 MB/s** *(1.47 ms)* | 242.6 ops/s — 121.3 MB/s *(4.12 ms)* | 126.6 ops/s — 63.3 MB/s *(7.90 ms)* | **2.81× faster** | **5.38× faster** |
| **TL `messages.sendMessage`** *(enc+dec)* | `mtproto`: 1,302,300 ops/s *(0.77 µs)* · **`reuse`: 4,746,310 ops/s** *(0.21 µs, 0 allocs)* | 2,461,817 ops/s *(0.41 µs)* | 115,860 ops/s *(8.63 µs)* | **1.93× faster** (`reuse`) | **41.0× faster** (`reuse`) |
| **TL `upload.saveBigFilePart` 512 KiB** *(enc+dec)* | `mtproto`: 4.78 GB/s · **`reuse`: 45.15 GB/s** *(90,309 ops/s, 0 allocs)* | 17.48 GB/s *(34,953 ops/s)* | 5.68 GB/s *(11,368 ops/s)* | **2.58× faster** (`reuse`) | **7.94× faster** (`reuse`) |
| **Full MTProto 2.0 wire pipeline** *(TL enc → enc+dec → TL dec)* | `mtproto`: **590,098 ops/s** *(1.69 µs)* · **`reuse`: 905,444 ops/s** *(1.10 µs)* | 520,001 ops/s *(1.92 µs)* | 40,352 ops/s *(24.78 µs)* | **1.74× faster** (`reuse`) · **1.13×** (`fresh`) | **22.4× faster** (`reuse`) |
| **Peak RSS** | `mtproto`: 25.1 MiB · **`reuse`: 14.95 MiB** *(Layer 236 compile: 6.3 ms)* | **10.37 MiB** | 83.23 MiB | +4.6 MiB | **5.57× less RAM** |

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

1. **Bot API**: Precomputed request URL templates, pooled bounded body reads, zero-reflection fast-path `{"ok":true,"result":...}` envelope parsing, single-pass JSON update/message scanning, and zero-copy router dispatch push **GTG decisively past Rust `teloxide 0.17` on every speed metric** (cold start 1.75×, sequential +14%, 32-worker throughput +21% with 1.8× lower p99, end-to-end dispatch +16%) and ahead of Python `aiogram 3.34` by **15.1×** under concurrency and **10.4×** on peak RSS.
2. **MTProto 2.0 Cryptography**: Multi-block `amd64` SHA-NI (`sha256BlocksNI`), encrypt-only AES-256 key expansion (`expand256EncAESNI`, skipping `AESIMC` on seal), direct KDF writes, and 8 KiB L1D-tiled folded AES-NI + SHA-NI decryption drive **1.17M ops/s (0.86 µs)** on 64 B packets and **340 MB/s** on 512 KiB chunks — **1.56× to 2.81× faster than Rust `grammers-crypto` across all sizes**.
3. **Zero-Codegen `tlpack` vs Static Rust Codegen**: Flat open-addressed constructor lookup, contiguous plan/op/field slabs, compact 56-byte `Value` with zero-alloc `VString`, dirty-bit zero-flags fast paths in encode/decode/reset, and lazy `schema.BuiltinRegistry()` initialization make **dynamic zero-codegen `tlpack` nearly 2× faster than Rust's statically generated `grammers-tl-types` (`4.75M` vs `2.46M ops/s`, `45.2` vs `17.5 GB/s`, `0 allocs/op`)** and **1.74× faster on the full MTProto 2.0 wire pipeline (`905k` vs `520k ops/s`)** — even GTG's fresh-allocating path (`590k ops/s`) beats `grammers` (`520k ops/s`) while compiling the embedded Layer 236 `.tl` schema at runtime in **6.3 ms** with **14.95 MiB** peak RSS.
