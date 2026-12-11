# GTG cross-language benchmarks

## Windows x86-64, December 11, 2026

AMD Ryzen 5 5500H, 30.9 GiB RAM. GTG ran with Go 1.27.4. The Rust drivers used rustc 1.98.1 in release mode, teloxide 0.17 and grammers 0.12. The tables give medians of five fresh-process runs per workload. The drivers ran sequentially in rotating order on one machine. Bot API used a shared HTTP/1.1 loopback server. These are local library workloads. Network and Telegram server latency are outside the measurement.

### Bot API

| Metric | GTG at `d557711` | Patched GTG | teloxide |
| --- | ---: | ---: | ---: |
| Process launch through getMe and exit, ms | 21.32 | 18.05 | 31.63 |
| Sequential send, raw result, req/s | 6,151 | 6,476 | — |
| 32 workers, raw result, req/s | 26,498 | 26,345 | — |
| Dispatch and send, raw result, msg/s | 5,704 | 5,488 | — |
| Sequential send, typed result, req/s | 5,319 | 5,794 | 5,780 |
| 32 workers, typed result, req/s | 26,171 | 26,670 | 29,528 |
| 32 workers, typed result, p99 latency in ms | 8.35 | 5.37 | 8.07 |
| Dispatch and send, typed result, msg/s | 5,761 | 5,513 | 4,989 |

Sequential runs send 500 requests after warmup. Concurrent runs send 2,000 requests. Dispatch handles 1,000 updates. The raw Go workload retains the JSON result. The typed Go workload also decodes each successful send into a generated Message. The baseline uses the same typed workload against the original library. Teloxide returns typed messages. Both dispatchers use their respective frameworks.

### MTProto and TL

| Metric | GTG at `d557711`, fresh / reuse | Patched GTG, fresh / reuse | grammers, fresh |
| --- | ---: | ---: | ---: |
| Crypto 64 B, ops/s | 1,172,340 / 1,147,796 | 1,167,706 / 1,157,863 | 743,503 |
| Crypto 4 KiB, MiB/s | 319.5 / 320.0 | 351.9 / 353.3 | 113.7 |
| Crypto 512 KiB, MiB/s | 333.5 / 336.8 | 368.4 / 366.9 | 113.0 |
| TL messages.sendMessage, ops/s | 1,108,311 / 5,234,944 | 1,327,010 / 5,447,988 | 2,326,458 |
| TL upload.saveBigFilePart, 512 KiB, MiB/s | 4,559 / 41,803 | 4,564 / 42,110 | 16,586 |
| Full pipeline, ops/s | 552,337 / 875,044 | 594,285 / 897,384 | 491,641 |
| First schema load, ms | 6.60 / 7.04 | 7.07 / 7.60 | — |
| Peak working set, MiB | 25.05 / 14.89 | 25.79 / 15.29 | — |

Both Go TL modes borrow string and byte fields from the wire input. Fresh mode allocates the encoded wire and decoded objects. Reuse mode supplies an output slice and resets a decode arena inside the timed loop. After warmup, the median allocations per operation were 0 for sendMessage and 0 for the file part. Rust materializes owned values. Throughput counts payload bytes once per encode/decode pair.

Go seals and opens the same packet in place with randomized padding. The Rust driver seals an outgoing packet and opens a prebuilt incoming packet in a separate buffer. Both include key derivation and authentication. The crypto routine is identical between Go fresh and reuse modes. Their crypto columns show run-to-run variation.

The Rust driver sampled **10.39 MiB** of resident memory at the end of the run. The Go column records the process peak. The Go schema timing includes first-use initialization of its embedded registry. Rust uses generated types.

## WSL allocation checks

The following are medians of three Linux/amd64 Go benchmark runs per revision on the same host. The TCP test writes 64-byte intermediate frames to a draining loopback peer. MTProto Open receives caller-provided output space. The fresh TL case encodes and decodes one messages.sendMessage request.

| Workload | Before, ns/op | After, ns/op | Before, B/op and allocs/op | After, B/op and allocs/op |
| --- | ---: | ---: | ---: | ---: |
| MTProto Open, 512 KiB | 709,990 | 553,001 | 32 / 1 | 0 / 0 |
| Decode one Bot API update | 4,899 | 2,631 | 1,761 / 35 | 1,632 / 30 |
| Write one TCP frame | 11,098 | 7,558 | 1,028 / 2 | 0 / 0 |
| TL send, fresh | 950 | 870 | 1,776 / 3 | 1,664 / 5 |

Shallow TL object copies now share field values and their presence mask. Decoding a new constructor into one handle can release its old backing storage. This adds allocations in the fresh case. Packing doubles and integers into the same scalar slot reduces the size of Value from 56 to 48 bytes on amd64.

### Earlier Python measurements

The report at `d557711` recorded aiogram 3.34 at 2,106 sequential requests/s, 2,334 concurrent requests/s and 1,279 dispatched messages/s. Kurigram 2.2.28 with tgcrypto 1.2.5 recorded 63.3 MiB/s for 512 KiB crypto and 40,352 full-pipeline operations/s. Those Python figures are historical.

The Go, Rust and Python driver commands are in the [benchmark instructions](../benchmarks/README.md).
