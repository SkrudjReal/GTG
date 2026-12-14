package client

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/i-execute/GTG/internal/mask"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/i-execute/GTG/core"
	"github.com/i-execute/GTG/tlpack"
	"github.com/i-execute/GTG/views"
)

const (
	defaultTransferLanes    = 4
	maxTransferLanes        = 16
	defaultInFlightPerConn  = 1
	maxInFlightPerConn      = 16
	defaultTransferPartSize = 512 * 1024  // 512 KiB (Telegram max upload part size)
	minUploadPartSize       = 1024        // 1 KiB
	maxUploadPartSize       = 512 * 1024  // 512 KiB
	minDownloadPartSize     = 4 * 1024    // 4 KiB
	maxDownloadPartSize     = 1024 * 1024 // 1 MiB
	bigFileThreshold        = 10 * 1024 * 1024
	defaultMaxUploadParts   = 4000
	maxAllowedUploadParts   = 8000 // Telegram Premium ceiling
	defaultMaxBufferedBytes = 16 * 1024 * 1024
	maxCDNReuploadRetries   = 2
)

var (
	ErrTransfer        = errors.New("gtg: parallel file transfer failed")
	ErrCDNHashMismatch = errors.New("gtg: CDN file hash verification failed")
)

// TransferOptions configures parallel multi-lane MTProto file uploads and
// downloads with separate connection count, per-connection multiplexing, and
// memory buffering ceilings.
type TransferOptions struct {
	// ConnectionsPerDC sets the number of independent MTProto connections to
	// open against the target DC (clamped to [1, 16]). If 0, falls back to
	// Lanes (or 4 if both are 0).
	ConnectionsPerDC int
	// Lanes is a legacy alias for ConnectionsPerDC.
	Lanes int
	// InFlightPerConnection controls how many concurrent multiplexed RPCs run
	// on each connection (clamped to [1, 16]; default 1). Values > 1 enable
	// continuous streaming on each lane automatically.
	InFlightPerConnection int
	// PartSize is the chunk size in bytes.
	// Upload rules (Telegram): multiple of 1024, in [1 KiB, 512 KiB], and
	// 512 KiB % PartSize == 0.
	// Download rules (Telegram): multiple of 4096, in [4 KiB, 1 MiB], and
	// 1 MiB % PartSize == 0.
	// Defaults to 512 KiB (valid for both upload and download).
	PartSize int
	// MaxParts caps total upload parts (default 4000, max 8000 for Premium).
	MaxParts int
	// MaxBufferedBytes bounds in-flight chunk buffering in RAM (default 16 MiB).
	MaxBufferedBytes int64
	// TargetDC optionally directs file lanes to a specific DC via
	// auth.exportAuthorization / auth.importAuthorization.
	TargetDC int
	// DCResolver maps a target DC (or FILE_MIGRATE_X DC) to its dial Config.
	DCResolver DCResolver
	// CDNResolver maps a Telegram CDN DC (from upload.fileCdnRedirect) to its
	// anonymous CDN dial Config. Never reuses user authorization export.
	CDNResolver DCResolver
	// Dialer optionally overrides how lane sessions are dialed (for tests).
	Dialer SessionDialer
	// Retry controls per-lane transient retry and FLOOD_WAIT handling.
	Retry RetryPolicy
	// OnProgress is invoked after each part completes.
	OnProgress func(transferred, total int64)
}

func (o TransferOptions) normalized(upload bool) (TransferOptions, error) {
	conns := o.ConnectionsPerDC
	if conns <= 0 {
		conns = o.Lanes
	}
	if conns <= 0 {
		conns = defaultTransferLanes
	}
	if conns > maxTransferLanes {
		conns = maxTransferLanes
	}
	o.ConnectionsPerDC = conns
	o.Lanes = conns

	if o.InFlightPerConnection <= 0 {
		o.InFlightPerConnection = defaultInFlightPerConn
	}
	if o.InFlightPerConnection > maxInFlightPerConn {
		o.InFlightPerConnection = maxInFlightPerConn
	}
	if o.PartSize <= 0 {
		o.PartSize = defaultTransferPartSize
	}
	if upload {
		if o.PartSize < minUploadPartSize || o.PartSize > maxUploadPartSize || o.PartSize%1024 != 0 || maxUploadPartSize%o.PartSize != 0 {
			return TransferOptions{}, fmt.Errorf("%w: invalid upload part size %d (must divide 512 KiB and be a multiple of 1 KiB)", ErrTransfer, o.PartSize)
		}
	} else {
		if o.PartSize < minDownloadPartSize || o.PartSize > maxDownloadPartSize || o.PartSize%4096 != 0 || maxDownloadPartSize%o.PartSize != 0 {
			return TransferOptions{}, fmt.Errorf("%w: invalid download part size %d (must divide 1 MiB and be a multiple of 4 KiB)", ErrTransfer, o.PartSize)
		}
	}
	if o.MaxParts <= 0 {
		o.MaxParts = defaultMaxUploadParts
	}
	if o.MaxParts > maxAllowedUploadParts {
		o.MaxParts = maxAllowedUploadParts
	}
	if o.MaxBufferedBytes <= 0 {
		o.MaxBufferedBytes = defaultMaxBufferedBytes
	}
	if o.Retry.MaxAttempts < 1 {
		o.Retry = RetryPolicy{MaxAttempts: 3, Backoff: 100 * time.Millisecond, MaxFloodWait: 30 * time.Second}
	}
	if o.Dialer == nil {
		o.Dialer = func(ctx context.Context, cfg Config) (RPCSession, error) {
			return Dial(ctx, cfg)
		}
	}
	return o, nil
}

// UploadResult describes a completed parallel upload.
type UploadResult struct {
	FileID    int64
	Parts     int32
	Size      int64
	Big       bool
	MD5Hex    string
	SHA256    [32]byte
	InputFile *tlpack.Object
}

// DownloadResult describes a completed parallel download.
// SHA256 is the local digest of the downloaded bytes when populated by
// TurboDownloadBytes; it does NOT replace Telegram CDN hash verification.
// CDNVerified is true only when a CDN download was decrypted with AES-256-CTR
// and every byte range passed Telegram's file_hashes SHA-256 check.
type DownloadResult struct {
	Size        int64
	Parts       int
	DC          int
	SHA256      [32]byte
	CDNVerified bool
}

type lanePool struct {
	lanes []*Managed
}

func openLanePool(ctx context.Context, primary *Managed, targetDC int, opts TransferOptions) (*lanePool, int, error) {
	baseCfg := primary.Config()
	defer clear(baseCfg.AuthKey)
	defer clear(baseCfg.APIHash)

	var exportedID int64
	var exportedBytes []byte

	if targetDC > 0 && targetDC != baseCfg.DC {
		if opts.DCResolver == nil {
			return nil, 0, fmt.Errorf("%w: DC %d requires DCResolver", ErrTransfer, targetDC)
		}
		exp, err := primary.ExportAuthorization(ctx, targetDC)
		if err != nil {
			return nil, 0, fmt.Errorf("%w: exportAuthorization dc=%d: %v", ErrTransfer, targetDC, err)
		}
		id, okID := exp.ID()
		raw, okBytes := exp.Bytes()
		if !okID || !okBytes || len(raw) == 0 {
			return nil, 0, fmt.Errorf("%w: invalid exported authorization", ErrTransfer)
		}
		exportedID = id
		exportedBytes = append([]byte(nil), raw...)
		defer clear(exportedBytes)

		resolved, err := opts.DCResolver(ctx, cloneConfig(baseCfg), targetDC)
		if err != nil {
			return nil, 0, fmt.Errorf("%w: resolve dc=%d: %v", ErrTransfer, targetDC, err)
		}
		clear(baseCfg.AuthKey)
		clear(baseCfg.APIHash)
		baseCfg = cloneConfig(resolved)
		baseCfg.DC = targetDC
	}

	return dialManagedLanes(ctx, primary.ActiveSnapshot(), baseCfg, exportedID, exportedBytes, opts)
}

func openCDNLanePool(ctx context.Context, primary *Managed, cdnDC int, opts TransferOptions) (*lanePool, error) {
	if opts.CDNResolver == nil {
		return nil, fmt.Errorf("%w: CDN DC %d requires CDNResolver", ErrTransfer, cdnDC)
	}
	baseCfg := primary.Config()
	defer clear(baseCfg.AuthKey)
	defer clear(baseCfg.APIHash)

	resolved, err := opts.CDNResolver(ctx, cloneConfig(baseCfg), cdnDC)
	if err != nil {
		return nil, fmt.Errorf("%w: resolve CDN dc=%d: %v", ErrTransfer, cdnDC, err)
	}
	resolved.DC = cdnDC
	defer clear(resolved.AuthKey)
	defer clear(resolved.APIHash)
	pool, _, err := dialManagedLanes(ctx, primary.ActiveSnapshot(), resolved, 0, nil, opts)
	return pool, err
}

func dialManagedLanes(ctx context.Context, snap *SchemaSnapshot, baseCfg Config, exportedID int64, exportedBytes []byte, opts TransferOptions) (*lanePool, int, error) {
	if snap == nil || snap.Registry == nil || snap.Schema == nil || snap.Layer <= 0 {
		return nil, 0, ErrTransfer
	}
	reg := snap.Registry
	pool := &lanePool{lanes: make([]*Managed, 0, opts.ConnectionsPerDC)}

	for i := 0; i < opts.ConnectionsPerDC; i++ {
		laneCfg := cloneConfig(baseCfg)
		laneCfg.Schema = nil
		laneCfg.SchemaLoader = nil
		// Transfer lanes use the primary's immutable snapshot for this transfer.
		laneCfg.skipSchemaRefresh = true
		if opts.InFlightPerConnection > 1 && laneCfg.UpdateBuffer < opts.InFlightPerConnection*4 {
			laneCfg.UpdateBuffer = opts.InFlightPerConnection * 4
		}
		m, err := NewManaged(laneCfg, opts.Dialer, opts.DCResolver, opts.Retry)
		clear(laneCfg.AuthKey)
		clear(laneCfg.APIHash)
		if err != nil {
			pool.close()
			return nil, 0, err
		}
		if err := m.setCompiledSchema(snap.Schema, reg, snap.Layer); err != nil {
			_ = m.Close()
			pool.close()
			return nil, 0, err
		}
		if len(exportedBytes) > 0 {
			importReq, err := views.AuthImportAuthorization(reg, exportedID, exportedBytes)
			if err != nil {
				_ = m.Close()
				pool.close()
				return nil, 0, err
			}
			if _, err := m.CallObject(ctx, importReq); err != nil {
				_ = m.Close()
				pool.close()
				return nil, 0, fmt.Errorf("%w: lane %d importAuthorization: %v", ErrTransfer, i, err)
			}
		}
		pool.lanes = append(pool.lanes, m)
	}
	return pool, baseCfg.DC, nil
}

func (p *lanePool) close() {
	if p == nil {
		return
	}
	for _, lane := range p.lanes {
		if lane != nil {
			_ = lane.Close()
		}
	}
	p.lanes = nil
}

type uploadChunk struct {
	part int32
	data []byte
}

// TurboUpload streams r in parallel across ConnectionsPerDC × InFlightPerConnection
// workers using upload.saveFilePart (<= 10 MiB) or upload.saveBigFilePart (> 10 MiB).
// When size < 0, r is streamed strictly with bounded memory using upload.saveFilePart
// up to the 10 MiB small-file ceiling (no unbounded io.ReadAll); files exceeding
// 10 MiB require an explicit size so totalParts can be validated and sent to
// upload.saveBigFilePart.
func TurboUpload(ctx context.Context, primary *Managed, name string, r io.Reader, size int64, opts TransferOptions) (*UploadResult, error) {
	if primary == nil || r == nil || name == "" {
		return nil, ErrTransfer
	}
	opts, err := opts.normalized(true)
	if err != nil {
		return nil, err
	}
	if size == 0 {
		return nil, fmt.Errorf("%w: empty upload", ErrTransfer)
	}

	knownSize := size > 0
	var totalParts int32
	big := false
	if knownSize {
		parts64 := (size + int64(opts.PartSize) - 1) / int64(opts.PartSize)
		if parts64 <= 0 || parts64 > int64(opts.MaxParts) {
			return nil, fmt.Errorf("%w: upload requires %d parts (max %d for part size %d)", ErrTransfer, parts64, opts.MaxParts, opts.PartSize)
		}
		totalParts = int32(parts64)
		big = size > bigFileThreshold
		if int(totalParts) < opts.ConnectionsPerDC {
			opts.ConnectionsPerDC = int(totalParts)
		}
	}

	var idRaw [8]byte
	if _, err := rand.Read(idRaw[:]); err != nil {
		return nil, err
	}
	fileID := int64(binary.LittleEndian.Uint64(idRaw[:]))

	pool, _, err := openLanePool(ctx, primary, opts.TargetDC, opts)
	if err != nil {
		return nil, err
	}
	defer pool.close()

	reg := primary.ActiveRegistry()
	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	queueCap := int(opts.MaxBufferedBytes / int64(opts.PartSize))
	if queueCap < 1 {
		queueCap = 1
	}
	maxWorkers := opts.ConnectionsPerDC * opts.InFlightPerConnection
	if queueCap > maxWorkers*2 {
		queueCap = maxWorkers * 2
	}
	jobs := make(chan uploadChunk, queueCap)
	var firstErr error
	var errOnce sync.Once
	setErr := func(e error) {
		errOnce.Do(func() {
			firstErr = e
			cancel()
		})
	}

	var transferred atomic.Int64
	var wg sync.WaitGroup
	for _, lane := range pool.lanes {
		lane := lane
		for w := 0; w < opts.InFlightPerConnection; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for chunk := range jobs {
					if workCtx.Err() != nil {
						clear(chunk.data)
						return
					}
					var req *tlpack.Object
					var buildErr error
					if big {
						req, buildErr = views.UploadSaveBigFilePart(reg, fileID, chunk.part, totalParts, chunk.data)
					} else {
						req, buildErr = views.UploadSaveFilePart(reg, fileID, chunk.part, chunk.data)
					}
					if buildErr != nil {
						clear(chunk.data)
						setErr(buildErr)
						return
					}
					if _, callErr := lane.CallObject(workCtx, req); callErr != nil {
						clear(chunk.data)
						setErr(callErr)
						return
					}
					n := int64(len(chunk.data))
					clear(chunk.data)
					done := transferred.Add(n)
					if opts.OnProgress != nil {
						opts.OnProgress(done, size)
					}
				}
			}()
		}
	}

	md5Hash := md5.New()
	shaHash := sha256.New()
	var part int32
	var totalRead int64
	for {
		buf := make([]byte, opts.PartSize)
		n, readErr := io.ReadFull(r, buf)
		if n > 0 {
			chunk := buf[:n]
			totalRead += int64(n)
			if !knownSize && totalRead > bigFileThreshold {
				clear(chunk)
				setErr(fmt.Errorf("%w: explicit size required for uploads exceeding %d bytes", ErrTransfer, bigFileThreshold))
				break
			}
			if int(part) >= opts.MaxParts {
				clear(chunk)
				setErr(fmt.Errorf("%w: upload exceeded max %d parts", ErrTransfer, opts.MaxParts))
				break
			}
			if !big {
				_, _ = md5Hash.Write(chunk)
			}
			_, _ = shaHash.Write(chunk)
			select {
			case jobs <- uploadChunk{part: part, data: chunk}:
			case <-workCtx.Done():
				clear(chunk)
				break
			}
			part++
		}
		if readErr == io.EOF || readErr == io.ErrUnexpectedEOF {
			break
		}
		if readErr != nil {
			setErr(readErr)
			break
		}
		if workCtx.Err() != nil {
			break
		}
	}
	close(jobs)
	wg.Wait()

	if firstErr != nil {
		return nil, firstErr
	}
	if part == 0 {
		return nil, fmt.Errorf("%w: empty upload", ErrTransfer)
	}
	if knownSize && totalRead != size {
		return nil, fmt.Errorf("%w: upload read %d bytes, expected %d", ErrTransfer, totalRead, size)
	}

	var md5Hex string
	var inputFile *tlpack.Object
	if big {
		inputFile, err = views.InputFileBig(reg, fileID, part, name)
	} else {
		md5Hex = hex.EncodeToString(md5Hash.Sum(nil))
		inputFile, err = views.InputFile(reg, fileID, part, name, md5Hex)
	}
	if err != nil {
		return nil, err
	}

	var sum [32]byte
	copy(sum[:], shaHash.Sum(nil))
	return &UploadResult{
		FileID:    fileID,
		Parts:     part,
		Size:      totalRead,
		Big:       big,
		MD5Hex:    md5Hex,
		SHA256:    sum,
		InputFile: inputFile,
	}, nil
}

// TurboDownload downloads a Telegram file location in parallel across
// ConnectionsPerDC × InFlightPerConnection workers into w.
//   - On FILE_MIGRATE_X, lanes authorize on the file DC via
//     auth.exportAuthorization / auth.importAuthorization.
//   - On upload.fileCdnRedirect, download switches to upload.getCdnFile on the
//     CDN DC (resolved via CDNResolver without user auth export), decrypts with
//     AES-256-CTR, handles upload.cdnFileReuploadNeeded, and verifies every byte
//     against Telegram's file_hashes SHA-256 digests before writing to w.
func TurboDownload(ctx context.Context, primary *Managed, location *tlpack.Object, size int64, w io.WriterAt, opts TransferOptions) (*DownloadResult, error) {
	if primary == nil || location == nil || w == nil {
		return nil, ErrTransfer
	}
	opts, err := opts.normalized(false)
	if err != nil {
		return nil, err
	}

	reg := primary.ActiveRegistry()
	targetDC := opts.TargetDC

	// Probe part 0 on primary when targetDC is not explicitly set so that
	// FILE_MIGRATE_X or upload.fileCdnRedirect is discovered before spawning lanes.
	var firstChunk []byte
	var probeDC int
	if targetDC == 0 {
		probeReq, err := views.UploadGetFile(reg, location, 0, int32(opts.PartSize), true)
		if err != nil {
			return nil, err
		}
		res, err := primary.CallObject(ctx, probeReq)
		if err != nil {
			var rpcErr *RPCError
			if errors.As(err, &rpcErr) && rpcErr.MigrateDC > 0 {
				targetDC = rpcErr.MigrateDC
			} else {
				return nil, err
			}
		} else {
			uf, ok := views.UploadFileOf(res.Object())
			if !ok {
				return nil, fmt.Errorf("%w: unexpected "+mask.UploadGetFile.String()+" response", ErrTransfer)
			}
			if uf.Kind() == mask.UploadFileCdnRedirect.String() {
				return downloadCDN(ctx, primary, uf, size, w, opts)
			}
			data, _ := uf.Bytes()
			firstChunk = append([]byte(nil), data...)
			probeDC = primary.Config().DC
		}
	}

	var written int64
	var partsDone int
	if len(firstChunk) > 0 {
		if _, err := w.WriteAt(firstChunk, 0); err != nil {
			return nil, err
		}
		written = int64(len(firstChunk))
		partsDone = 1
		if opts.OnProgress != nil {
			opts.OnProgress(written, size)
		}
		if len(firstChunk) < opts.PartSize || (size > 0 && written >= size) {
			return &DownloadResult{
				Size:   written,
				Parts:  partsDone,
				DC:     probeDC,
				SHA256: sha256.Sum256(firstChunk),
			}, nil
		}
	}

	startOffset := int64(0)
	if len(firstChunk) > 0 {
		startOffset = int64(len(firstChunk))
	}

	pool, activeDC, err := openLanePool(ctx, primary, targetDC, opts)
	if err != nil {
		return nil, err
	}
	defer pool.close()

	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var firstErr error
	var errOnce sync.Once
	var cdnRedirect atomic.Pointer[views.UploadFile]
	setErr := func(e error) {
		errOnce.Do(func() {
			firstErr = e
			cancel()
		})
	}

	var transferred atomic.Int64
	transferred.Store(written)
	var partsCount atomic.Int64
	partsCount.Store(int64(partsDone))

	var mu sync.Mutex
	maxEnd := written
	eofReached := false
	eofOffset := int64(-1)
	nextOffset := startOffset

	claimOffset := func() (int64, bool) {
		mu.Lock()
		defer mu.Unlock()
		if eofReached && nextOffset >= eofOffset {
			return 0, false
		}
		if size > 0 && nextOffset >= size {
			return 0, false
		}
		off := nextOffset
		nextOffset += int64(opts.PartSize)
		return off, true
	}

	var wg sync.WaitGroup
	for _, lane := range pool.lanes {
		lane := lane
		for worker := 0; worker < opts.InFlightPerConnection; worker++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					if workCtx.Err() != nil {
						return
					}
					offset, ok := claimOffset()
					if !ok {
						return
					}
					req, err := views.UploadGetFile(reg, location, offset, int32(opts.PartSize), true)
					if err != nil {
						setErr(err)
						return
					}
					res, err := lane.CallObject(workCtx, req)
					if err != nil {
						setErr(err)
						return
					}
					uf, ok := views.UploadFileOf(res.Object())
					if !ok {
						setErr(fmt.Errorf("%w: unexpected "+mask.UploadGetFile.String()+" response at offset %d", ErrTransfer, offset))
						return
					}
					if uf.Kind() == mask.UploadFileCdnRedirect.String() {
						uCopy := uf
						cdnRedirect.CompareAndSwap(nil, &uCopy)
						cancel()
						return
					}
					data, _ := uf.Bytes()
					if len(data) == 0 {
						mu.Lock()
						if !eofReached || offset < eofOffset {
							eofReached = true
							eofOffset = offset
						}
						mu.Unlock()
						return
					}
					if _, err := w.WriteAt(data, offset); err != nil {
						setErr(err)
						return
					}
					end := offset + int64(len(data))
					mu.Lock()
					if end > maxEnd {
						maxEnd = end
					}
					if len(data) < opts.PartSize {
						if !eofReached || end < eofOffset {
							eofReached = true
							eofOffset = end
						}
					}
					mu.Unlock()

					done := transferred.Add(int64(len(data)))
					partsCount.Add(1)
					if opts.OnProgress != nil {
						opts.OnProgress(done, size)
					}
				}
			}()
		}
	}
	wg.Wait()

	if redir := cdnRedirect.Load(); redir != nil {
		return downloadCDN(ctx, primary, *redir, size, w, opts)
	}
	if firstErr != nil {
		return nil, firstErr
	}
	finalSize := maxEnd
	if eofReached && eofOffset >= 0 && eofOffset < finalSize {
		finalSize = eofOffset
	}
	return &DownloadResult{
		Size:  finalSize,
		Parts: int(partsCount.Load()),
		DC:    activeDC,
	}, nil
}

type cdnHashBook struct {
	mu    sync.Mutex
	byOff map[int64]core.CDNFileHash
}

func newCDNHashBook(initial []views.FileHash) *cdnHashBook {
	b := &cdnHashBook{byOff: make(map[int64]core.CDNFileHash, len(initial))}
	b.addViews(initial)
	return b
}

func (b *cdnHashBook) addViews(items []views.FileHash) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, item := range items {
		off, okOff := item.Offset()
		lim, okLim := item.Limit()
		raw, okHash := item.Hash()
		if !okOff || !okLim || !okHash || off < 0 || lim <= 0 || len(raw) != 32 {
			continue
		}
		var h core.CDNFileHash
		h.Offset = off
		h.Limit = int(lim)
		copy(h.Hash[:], raw)
		b.byOff[off] = h
	}
}

func (b *cdnHashBook) addList(list []tlpack.Value) {
	var parsed []views.FileHash
	for _, v := range list {
		if obj, ok := v.Object(); ok {
			if fh, ok := views.FileHashOf(obj); ok {
				parsed = append(parsed, fh)
			}
		}
	}
	b.addViews(parsed)
}

func (b *cdnHashBook) lookup(offset int64) (core.CDNFileHash, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	h, ok := b.byOff[offset]
	return h, ok
}

// downloadCDN implements Telegram's CDN download protocol:
//  1. Opens anonymous connections to cdnDC via opts.CDNResolver.
//  2. Fetches encrypted chunks via upload.getCdnFile(file_token, offset, limit).
//  3. Handles upload.cdnFileReuploadNeeded via upload.reuploadCdnFile on primary.
//  4. Decrypts chunks via AES-256-CTR (core.CDN with IV + offset/16 counter).
//  5. Verifies every byte range against Telegram's SHA-256 file_hashes (fetching
//     additional hashes via upload.getCdnFileHashes on primary when needed)
//     BEFORE writing verified plaintext to w.
func downloadCDN(ctx context.Context, primary *Managed, redirect views.UploadFile, size int64, w io.WriterAt, opts TransferOptions) (*DownloadResult, error) {
	cdnDC32, okDC := redirect.DCID()
	fileToken, okTok := redirect.FileToken()
	encKey, okKey := redirect.EncryptionKey()
	encIV, okIV := redirect.EncryptionIV()
	if !okDC || cdnDC32 <= 0 || !okTok || len(fileToken) == 0 || !okKey || len(encKey) != 32 || !okIV || len(encIV) != 16 {
		return nil, fmt.Errorf("%w: malformed "+mask.UploadFileCdnRedirect.String(), ErrTransfer)
	}
	cdnDC := int(cdnDC32)
	initialHashes, _ := redirect.FileHashes()
	hashes := newCDNHashBook(initialHashes)

	pool, err := openCDNLanePool(ctx, primary, cdnDC, opts)
	if err != nil {
		return nil, err
	}
	defer pool.close()

	reg := primary.ActiveRegistry()
	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var firstErr error
	var errOnce sync.Once
	setErr := func(e error) {
		errOnce.Do(func() {
			firstErr = e
			cancel()
		})
	}

	verifyPlain := func(offset int64, plain []byte) error {
		pos := int64(0)
		total := int64(len(plain))
		for pos < total {
			curOff := offset + pos
			expected, ok := hashes.lookup(curOff)
			if !ok {
				hashReq, err := views.UploadGetCdnFileHashes(reg, fileToken, curOff)
				if err != nil {
					return err
				}
				hashRes, err := primary.CallObject(workCtx, hashReq)
				if err != nil {
					return err
				}
				hashes.addList(hashRes.List())
				expected, ok = hashes.lookup(curOff)
				if !ok {
					return fmt.Errorf("%w: missing CDN file hash for offset %d", ErrCDNHashMismatch, curOff)
				}
			}
			if expected.Limit <= 0 || pos+int64(expected.Limit) > total {
				return fmt.Errorf("%w: CDN hash limit %d exceeds decrypted chunk at offset %d", ErrCDNHashMismatch, expected.Limit, curOff)
			}
			if err := core.VerifyCDNPart(expected, plain[pos:pos+int64(expected.Limit)]); err != nil {
				return fmt.Errorf("%w: offset %d limit %d", ErrCDNHashMismatch, curOff, expected.Limit)
			}
			pos += int64(expected.Limit)
		}
		return nil
	}

	var transferred atomic.Int64
	var partsCount atomic.Int64
	var mu sync.Mutex
	var maxEnd int64
	eofReached := false
	eofOffset := int64(-1)
	var nextOffset int64

	claimOffset := func() (int64, bool) {
		mu.Lock()
		defer mu.Unlock()
		if eofReached && nextOffset >= eofOffset {
			return 0, false
		}
		if size > 0 && nextOffset >= size {
			return 0, false
		}
		off := nextOffset
		nextOffset += int64(opts.PartSize)
		return off, true
	}

	var wg sync.WaitGroup
	for _, lane := range pool.lanes {
		lane := lane
		for worker := 0; worker < opts.InFlightPerConnection; worker++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					if workCtx.Err() != nil {
						return
					}
					offset, ok := claimOffset()
					if !ok {
						return
					}
					var cipherBytes []byte
					for retry := 0; retry <= maxCDNReuploadRetries; retry++ {
						req, err := views.UploadGetCdnFile(reg, fileToken, offset, int32(opts.PartSize))
						if err != nil {
							setErr(err)
							return
						}
						res, err := lane.CallObject(workCtx, req)
						if err != nil {
							setErr(err)
							return
						}
						cf, ok := views.UploadCdnFileOf(res.Object())
						if !ok {
							setErr(fmt.Errorf("%w: unexpected "+mask.UploadGetCdnFile.String()+" response at offset %d", ErrTransfer, offset))
							return
						}
						if cf.Kind() == mask.UploadCdnFileReuploadNeeded.String() {
							if retry == maxCDNReuploadRetries {
								setErr(fmt.Errorf("%w: CDN reupload retry limit exceeded at offset %d", ErrTransfer, offset))
								return
							}
							reqTok, okTok := cf.RequestToken()
							if !okTok || len(reqTok) == 0 {
								setErr(fmt.Errorf("%w: empty CDN request_token", ErrTransfer))
								return
							}
							reupReq, err := views.UploadReuploadCdnFile(reg, fileToken, reqTok)
							if err != nil {
								setErr(err)
								return
							}
							reupRes, err := primary.CallObject(workCtx, reupReq)
							if err != nil {
								setErr(err)
								return
							}
							hashes.addList(reupRes.List())
							continue
						}
						raw, _ := cf.Bytes()
						cipherBytes = raw
						break
					}
					if len(cipherBytes) == 0 {
						mu.Lock()
						if !eofReached || offset < eofOffset {
							eofReached = true
							eofOffset = offset
						}
						mu.Unlock()
						return
					}
					plain := make([]byte, len(cipherBytes))
					if err := core.CTRCDN(plain, encKey, encIV, cipherBytes, offset); err != nil {
						clear(plain)
						setErr(fmt.Errorf("%w: CDN decrypt failed at offset %d: %v", ErrTransfer, offset, err))
						return
					}
					if err := verifyPlain(offset, plain); err != nil {
						clear(plain)
						setErr(err)
						return
					}
					if _, err := w.WriteAt(plain, offset); err != nil {
						clear(plain)
						setErr(err)
						return
					}
					end := offset + int64(len(plain))
					chunkLen := len(plain)
					clear(plain)

					mu.Lock()
					if end > maxEnd {
						maxEnd = end
					}
					if chunkLen < opts.PartSize {
						if !eofReached || end < eofOffset {
							eofReached = true
							eofOffset = end
						}
					}
					mu.Unlock()

					done := transferred.Add(int64(chunkLen))
					partsCount.Add(1)
					if opts.OnProgress != nil {
						opts.OnProgress(done, size)
					}
				}
			}()
		}
	}
	wg.Wait()

	if firstErr != nil {
		return nil, firstErr
	}
	finalSize := maxEnd
	if eofReached && eofOffset >= 0 && eofOffset < finalSize {
		finalSize = eofOffset
	}
	return &DownloadResult{
		Size:        finalSize,
		Parts:       int(partsCount.Load()),
		DC:          cdnDC,
		CDNVerified: true,
	}, nil
}

type sliceWriterAt struct {
	mu  sync.Mutex
	buf []byte
}

func (s *sliceWriterAt) WriteAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, ErrTransfer
	}
	end := int(off) + len(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	if end > len(s.buf) {
		grown := make([]byte, end)
		copy(grown, s.buf)
		s.buf = grown
	}
	copy(s.buf[off:end], p)
	return len(p), nil
}

// TurboDownloadBytes downloads a file into memory using parallel turbo lanes
// and returns the raw bytes along with a DownloadResult (including local SHA-256
// transfer digest, and CDNVerified=true when verified via Telegram CDN hashes).
func TurboDownloadBytes(ctx context.Context, primary *Managed, location *tlpack.Object, size int64, opts TransferOptions) ([]byte, *DownloadResult, error) {
	dst := &sliceWriterAt{}
	if size > 0 {
		dst.buf = make([]byte, size)
	}
	res, err := TurboDownload(ctx, primary, location, size, dst, opts)
	if err != nil {
		return nil, nil, err
	}
	out := dst.buf[:res.Size]
	res.SHA256 = sha256.Sum256(out)
	return out, res, nil
}
