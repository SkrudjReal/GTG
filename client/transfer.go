package client

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/i-execute/GTG/tlpack"
	"github.com/i-execute/GTG/views"
)

const (
	defaultTransferLanes    = 4
	maxTransferLanes        = 16
	defaultTransferPartSize = 512 * 1024 // 512 KiB (Telegram max part size)
	minTransferPartSize     = 4 * 1024   // 4 KiB
	bigFileThreshold        = 10 * 1024 * 1024
)

var ErrTransfer = errors.New("gtg: parallel file transfer failed")

// TransferOptions configures parallel multi-lane MTProto file uploads and
// downloads (turbo lanes).
type TransferOptions struct {
	// Lanes is the number of concurrent authorized MTProto connections to open.
	// Defaults to 4, clamped to [1, 16].
	Lanes int
	// PartSize is the chunk size in bytes. Must be a multiple of 4096 in
	// [4 KiB, 512 KiB]. Defaults to 512 KiB.
	PartSize int
	// TargetDC optionally directs file lanes to a specific DC via
	// auth.exportAuthorization / auth.importAuthorization.
	TargetDC int
	// DCResolver maps a target DC (or FILE_MIGRATE_X DC) to its dial Config.
	DCResolver DCResolver
	// Dialer optionally overrides how lane sessions are dialed (for tests).
	Dialer SessionDialer
	// Retry controls per-lane transient retry and FLOOD_WAIT handling.
	Retry RetryPolicy
	// OnProgress is invoked after each part completes.
	OnProgress func(transferred, total int64)
}

func (o TransferOptions) normalized() (TransferOptions, error) {
	if o.Lanes <= 0 {
		o.Lanes = defaultTransferLanes
	}
	if o.Lanes > maxTransferLanes {
		o.Lanes = maxTransferLanes
	}
	if o.PartSize <= 0 {
		o.PartSize = defaultTransferPartSize
	}
	if o.PartSize < minTransferPartSize || o.PartSize > defaultTransferPartSize || o.PartSize%4096 != 0 {
		return TransferOptions{}, fmt.Errorf("%w: invalid part size %d", ErrTransfer, o.PartSize)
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
type DownloadResult struct {
	Size   int64
	Parts  int
	DC     int
	SHA256 [32]byte
}

// lanePool manages N independent authorized MTProto connections for strided
// parallel chunk transfer.
type lanePool struct {
	lanes []*Managed
}

func openLanePool(ctx context.Context, primary *Managed, targetDC int, opts TransferOptions) (*lanePool, int, error) {
	baseCfg := primary.Config()
	defer clear(baseCfg.AuthKey)
	defer clear(baseCfg.APIHash)

	dc := baseCfg.DC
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
		dc = targetDC
	}

	reg := primary.ActiveRegistry()
	layer := primary.ActiveLayer()
	pool := &lanePool{lanes: make([]*Managed, 0, opts.Lanes)}

	for i := 0; i < opts.Lanes; i++ {
		laneCfg := cloneConfig(baseCfg)
		laneCfg.Schema = nil
		m, err := NewManaged(laneCfg, opts.Dialer, opts.DCResolver, opts.Retry)
		clear(laneCfg.AuthKey)
		clear(laneCfg.APIHash)
		if err != nil {
			pool.close()
			return nil, 0, err
		}
		if reg != nil && layer > 0 {
			_ = m.SetRegistry(reg, layer)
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
	return pool, dc, nil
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

// TurboUpload uploads r in parallel across N authorized MTProto lanes using
// upload.saveFilePart (<= 10 MiB) or upload.saveBigFilePart (> 10 MiB).
// If size <= 0, r is buffered once to determine the total part count.
func TurboUpload(ctx context.Context, primary *Managed, name string, r io.Reader, size int64, opts TransferOptions) (*UploadResult, error) {
	if primary == nil || r == nil || name == "" {
		return nil, ErrTransfer
	}
	opts, err := opts.normalized()
	if err != nil {
		return nil, err
	}

	// If caller did not supply total size, buffer to determine exact part count
	// (required by upload.saveBigFilePart and inputFile).
	if size < 0 {
		buf, err := io.ReadAll(r)
		if err != nil {
			return nil, err
		}
		size = int64(len(buf))
		r = bytes.NewReader(buf)
	}
	if size == 0 {
		return nil, fmt.Errorf("%w: empty upload", ErrTransfer)
	}

	var idRaw [8]byte
	if _, err := rand.Read(idRaw[:]); err != nil {
		return nil, err
	}
	fileID := int64(binary.LittleEndian.Uint64(idRaw[:]))

	totalParts := int32((size + int64(opts.PartSize) - 1) / int64(opts.PartSize))
	big := size > bigFileThreshold
	if int(totalParts) < opts.Lanes {
		opts.Lanes = int(totalParts)
	}

	pool, _, err := openLanePool(ctx, primary, opts.TargetDC, opts)
	if err != nil {
		return nil, err
	}
	defer pool.close()

	reg := primary.ActiveRegistry()
	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobs := make(chan uploadChunk, opts.Lanes*2)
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
		wg.Add(1)
		go func() {
			defer wg.Done()
			for chunk := range jobs {
				if workCtx.Err() != nil {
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
					setErr(buildErr)
					return
				}
				if _, callErr := lane.CallObject(workCtx, req); callErr != nil {
					setErr(callErr)
					return
				}
				done := transferred.Add(int64(len(chunk.data)))
				if opts.OnProgress != nil {
					opts.OnProgress(done, size)
				}
			}
		}()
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
			if !big {
				_, _ = md5Hash.Write(chunk)
			}
			_, _ = shaHash.Write(chunk)
			select {
			case jobs <- uploadChunk{part: part, data: chunk}:
			case <-workCtx.Done():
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
		return nil, fmt.Errorf("%w: no parts uploaded", ErrTransfer)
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

// TurboDownload downloads a Telegram file location in parallel across N
// authorized MTProto lanes into w. If FILE_MIGRATE_X is encountered (or
// opts.TargetDC differs from primary's DC), lanes automatically authorize on
// the target file DC via auth.exportAuthorization / auth.importAuthorization.
func TurboDownload(ctx context.Context, primary *Managed, location *tlpack.Object, size int64, w io.WriterAt, opts TransferOptions) (*DownloadResult, error) {
	if primary == nil || location == nil || w == nil {
		return nil, ErrTransfer
	}
	opts, err := opts.normalized()
	if err != nil {
		return nil, err
	}

	reg := primary.ActiveRegistry()
	targetDC := opts.TargetDC

	// Probe part 0 on primary when targetDC is not explicitly set so that
	// FILE_MIGRATE_X is discovered immediately before spawning N lanes.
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
				return nil, fmt.Errorf("%w: unexpected upload.getFile response", ErrTransfer)
			}
			if uf.Kind() == "upload.fileCdnRedirect" {
				if dc, ok := uf.DCID(); ok && dc > 0 {
					targetDC = int(dc)
				}
			} else {
				data, _ := uf.Bytes()
				firstChunk = append([]byte(nil), data...)
				probeDC = primary.Config().DC
			}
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
		// Single-part file finished on probe!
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
					setErr(fmt.Errorf("%w: unexpected upload.getFile response at offset %d", ErrTransfer, offset))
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
	wg.Wait()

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
// and returns the raw bytes along with a SHA-256 verified DownloadResult.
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
