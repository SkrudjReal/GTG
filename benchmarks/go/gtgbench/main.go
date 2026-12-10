package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/i-execute/GTG/botapi"
	"github.com/i-execute/GTG/core"
	gtgruntime "github.com/i-execute/GTG/runtime"
	"github.com/i-execute/GTG/schema"
	"github.com/i-execute/GTG/tlpack"
)

func percentileMs(sorted []time.Duration, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(float64(len(sorted)-1) * p)
	return float64(sorted[idx].Nanoseconds()) / 1e6
}

func resetServer(baseURL string) {
	resp, err := http.Post(baseURL+"/reset", "application/json", nil)
	if err == nil {
		_ = resp.Body.Close()
	}
}

func runBotAPI(baseURL string, cold bool) map[string]any {
	tr := &http.Transport{
		MaxIdleConns:        128,
		MaxIdleConnsPerHost: 128,
		IdleConnTimeout:     60 * time.Second,
	}
	hc := &http.Client{Transport: tr, Timeout: 15 * time.Second}
	bot, err := botapi.New("123456:BENCHTOKEN", botapi.WithBaseURL(baseURL), botapi.WithHTTPClient(hc), botapi.WithRetry(0, 0))
	if err != nil {
		panic(err)
	}
	ctx := context.Background()

	if cold {
		t0 := time.Now()
		if _, err := bot.Call(ctx, "getMe", nil); err != nil {
			panic(err)
		}
		return map[string]any{
			"cold_getme_ms": float64(time.Since(t0).Nanoseconds()) / 1e6,
			"peak_rss_mib":  peakRSSMiB(),
		}
	}

	// 1. Sequential sendMessage (50 warmup + 500 timed)
	const seqN = 500
	for i := 0; i < 50; i++ {
		if _, err := bot.Call(ctx, "sendMessage", botapi.Params{"chat_id": int64(424242), "text": "warmup"}); err != nil {
			panic(err)
		}
	}
	latSeq := make([]time.Duration, seqN)
	tSeqStart := time.Now()
	for i := 0; i < seqN; i++ {
		t0 := time.Now()
		if _, err := bot.Call(ctx, "sendMessage", botapi.Params{"chat_id": int64(424242), "text": "hello benchmark message"}); err != nil {
			panic(err)
		}
		latSeq[i] = time.Since(t0)
	}
	seqElapsed := time.Since(tSeqStart)
	sort.Slice(latSeq, func(i, j int) bool { return latSeq[i] < latSeq[j] })

	// 2. Concurrent sendMessage (32 workers, 2000 total)
	const concWorkers = 32
	const concTotal = 2000
	latConc := make([]time.Duration, concTotal)
	var idx atomic.Int64
	var wg sync.WaitGroup
	tConcStart := time.Now()
	for w := 0; w < concWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(idx.Add(1) - 1)
				if i >= concTotal {
					return
				}
				t0 := time.Now()
				if _, err := bot.Call(ctx, "sendMessage", botapi.Params{"chat_id": int64(424242), "text": "concurrent benchmark"}); err != nil {
					panic(err)
				}
				latConc[i] = time.Since(t0)
			}
		}()
	}
	wg.Wait()
	concElapsed := time.Since(tConcStart)
	sort.Slice(latConc, func(i, j int) bool { return latConc[i] < latConc[j] })

	// 3. End-to-End getUpdates (1000 updates in batches of 100) -> GTG runtime.Router -> sendMessage reply
	resetServer(baseURL)
	router := gtgruntime.NewRouter()
	dispCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var handled atomic.Int64
	_, err = router.Handle(0, 0, func(ctx context.Context, upd gtgruntime.Update) error {
		msg := upd.PrimaryMessage()
		if msg == nil {
			return nil
		}
		if _, err := bot.Call(ctx, "sendMessage", botapi.Params{"chat_id": msg.Chat.ID, "text": msg.Text}); err != nil {
			return err
		}
		if handled.Add(1) >= 1000 {
			cancel()
		}
		return nil
	}, gtgruntime.Type(gtgruntime.KindMessage))
	if err != nil {
		panic(err)
	}
	rc, err := gtgruntime.NewClient(
		gtgruntime.WithTransport(gtgruntime.TransportBotAPI),
		gtgruntime.WithBotAPI(bot),
		gtgruntime.WithRouter(router),
		gtgruntime.WithPolling(0, time.Second),
	)
	if err != nil {
		panic(err)
	}
	tDispStart := time.Now()
	if err := rc.Run(dispCtx); err != nil && !errors.Is(err, context.Canceled) {
		panic(err)
	}
	dispElapsed := time.Since(tDispStart)

	return map[string]any{
		"library":      fmt.Sprintf("GTG (%s %s/%s)", runtime.Version(), runtime.GOOS, runtime.GOARCH),
		"seq_n":        seqN,
		"seq_rps":      float64(seqN) / seqElapsed.Seconds(),
		"seq_p50_ms":   percentileMs(latSeq, 0.50),
		"seq_p95_ms":   percentileMs(latSeq, 0.95),
		"seq_p99_ms":   percentileMs(latSeq, 0.99),
		"conc_workers": concWorkers,
		"conc_n":       concTotal,
		"conc_rps":     float64(concTotal) / concElapsed.Seconds(),
		"conc_p50_ms":  percentileMs(latConc, 0.50),
		"conc_p95_ms":  percentileMs(latConc, 0.95),
		"conc_p99_ms":  percentileMs(latConc, 0.99),
		"dispatch_n":   handled.Load(),
		"dispatch_ms":  float64(dispElapsed.Nanoseconds()) / 1e6,
		"dispatch_mps": float64(handled.Load()) / dispElapsed.Seconds(),
		"peak_rss_mib": peakRSSMiB(),
	}
}

func benchMTProtoCrypto(box *core.MTProto, payloadSize int, iters int) map[string]any {
	raw := make([]byte, payloadSize)
	_, _ = rand.Read(raw)
	buf := make([]byte, 0, 24+32+payloadSize+256)

	for i := 0; i < 10; i++ {
		pkt := buf[:24+32+payloadSize]
		copy(pkt[24+32:], raw)
		sealed, err := box.SealInPlace(pkt, core.ClientToServer)
		if err != nil {
			panic(err)
		}
		if _, err := box.OpenInPlace(sealed, core.ClientToServer); err != nil {
			panic(err)
		}
	}

	t0 := time.Now()
	for i := 0; i < iters; i++ {
		pkt := buf[:24+32+payloadSize]
		binary.LittleEndian.PutUint64(pkt[24+16:24+24], uint64(i+1)<<32)
		binary.LittleEndian.PutUint32(pkt[24+24:24+28], uint32(2*i+1))
		binary.LittleEndian.PutUint32(pkt[24+28:24+32], uint32(payloadSize))
		copy(pkt[24+32:], raw)
		sealed, err := box.SealInPlace(pkt, core.ClientToServer)
		if err != nil {
			panic(err)
		}
		if _, err := box.OpenInPlace(sealed, core.ClientToServer); err != nil {
			panic(err)
		}
	}
	elapsed := time.Since(t0)
	return map[string]any{
		"payload_bytes": payloadSize,
		"iters":         iters,
		"ops_per_sec":   float64(iters) / elapsed.Seconds(),
		"us_per_op":     float64(elapsed.Nanoseconds()) / float64(iters) / 1e3,
		"mb_per_sec":    (float64(iters) * float64(payloadSize)) / elapsed.Seconds() / (1024 * 1024),
	}
}

func runMTProto() map[string]any {
	authKey := make([]byte, 256)
	_, _ = rand.Read(authKey)
	box, err := core.NewMTProto(authKey)
	if err != nil {
		panic(err)
	}
	defer box.Destroy()

	c64 := benchMTProtoCrypto(box, 64, 20000)
	c4k := benchMTProtoCrypto(box, 4096, 10000)
	c512k := benchMTProtoCrypto(box, 512*1024, 200)

	tSchema := time.Now()
	reg := schema.BuiltinRegistry()
	schemaLoadMs := float64(time.Since(tSchema).Nanoseconds()) / 1e6

	peerObj, err := reg.Build("inputPeerUser", map[string]tlpack.Value{
		"user_id":     tlpack.VInt64(123456789),
		"access_hash": tlpack.VInt64(987654321012345),
	})
	if err != nil {
		panic(err)
	}
	sendObj, err := reg.Build("messages.sendMessage", map[string]tlpack.Value{
		"peer":      tlpack.VObject(peerObj),
		"message":   tlpack.VString("Hello Telegram benchmark message!"),
		"random_id": tlpack.VInt64(42424242),
	})
	if err != nil {
		panic(err)
	}
	limits := tlpack.DefaultLimits()
	for i := 0; i < 100; i++ {
		wire, err := tlpack.Encode(sendObj)
		if err != nil {
			panic(err)
		}
		if _, _, err := tlpack.DecodeWith(reg, wire, limits); err != nil {
			panic(err)
		}
	}
	const tlSendN = 50000
	tTLSend := time.Now()
	for i := 0; i < tlSendN; i++ {
		wire, err := tlpack.Encode(sendObj)
		if err != nil {
			panic(err)
		}
		if _, _, err := tlpack.DecodeWith(reg, wire, limits); err != nil {
			panic(err)
		}
	}
	tlSendElapsed := time.Since(tTLSend)

	chunk := make([]byte, 512*1024)
	_, _ = rand.Read(chunk)
	partObj, err := reg.Build("upload.saveBigFilePart", map[string]tlpack.Value{
		"file_id":          tlpack.VInt64(777777777),
		"file_part":        tlpack.VInt32(0),
		"file_total_parts": tlpack.VInt32(10),
		"bytes":            tlpack.VBytes(chunk),
	})
	if err != nil {
		panic(err)
	}
	const tlPartN = 2000
	tTLPart := time.Now()
	for i := 0; i < tlPartN; i++ {
		wire, err := tlpack.Encode(partObj)
		if err != nil {
			panic(err)
		}
		if _, _, err := tlpack.DecodeWith(reg, wire, limits); err != nil {
			panic(err)
		}
	}
	tlPartElapsed := time.Since(tTLPart)

	const pipeN = 20000
	pipeBuf := make([]byte, 0, 1024)
	tPipe := time.Now()
	for i := 0; i < pipeN; i++ {
		wire, err := tlpack.Encode(sendObj)
		if err != nil {
			panic(err)
		}
		pkt := pipeBuf[:24+32+len(wire)]
		binary.LittleEndian.PutUint64(pkt[24+16:24+24], uint64(i+1)<<32)
		binary.LittleEndian.PutUint32(pkt[24+24:24+28], uint32(2*i+1))
		binary.LittleEndian.PutUint32(pkt[24+28:24+32], uint32(len(wire)))
		copy(pkt[24+32:], wire)
		sealed, err := box.SealInPlace(pkt, core.ClientToServer)
		if err != nil {
			panic(err)
		}
		plain, err := box.OpenInPlace(sealed, core.ClientToServer)
		if err != nil {
			panic(err)
		}
		bodyLen := binary.LittleEndian.Uint32(plain[28:32])
		if _, _, err := tlpack.DecodeWith(reg, plain[32:32+bodyLen], limits); err != nil {
			panic(err)
		}
	}
	pipeElapsed := time.Since(tPipe)

	return map[string]any{
		"library":           fmt.Sprintf("GTG (%s %s/%s, core + tlpack)", runtime.Version(), runtime.GOOS, runtime.GOARCH),
		"schema_compile_ms": schemaLoadMs,
		"crypto_64b":        c64,
		"crypto_4kib":       c4k,
		"crypto_512kib":     c512k,
		"tl_send_ops":       float64(tlSendN) / tlSendElapsed.Seconds(),
		"tl_send_us":        float64(tlSendElapsed.Nanoseconds()) / float64(tlSendN) / 1e3,
		"tl_512kib_ops":     float64(tlPartN) / tlPartElapsed.Seconds(),
		"tl_512kib_mbps":    (float64(tlPartN) * 512.0 / 1024.0) / tlPartElapsed.Seconds(),
		"full_pipeline_ops": float64(pipeN) / pipeElapsed.Seconds(),
		"full_pipeline_us":  float64(pipeElapsed.Nanoseconds()) / float64(pipeN) / 1e3,
		"peak_rss_mib":      peakRSSMiB(),
	}
}

func main() {
	mode := flag.String("mode", "botapi", "botapi | mtproto | cold")
	baseURL := flag.String("url", "", "mock Bot API base URL")
	flag.Parse()

	var out map[string]any
	switch *mode {
	case "botapi":
		out = runBotAPI(*baseURL, false)
	case "cold":
		out = runBotAPI(*baseURL, true)
	case "mtproto":
		out = runMTProto()
	default:
		fmt.Fprintf(os.Stderr, "unknown mode: %s\n", *mode)
		os.Exit(2)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(out)
}
