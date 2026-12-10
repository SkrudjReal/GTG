package turbo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"sync"
	"time"
)

type readerAt struct {
	data []byte
}

func (r readerAt) ReadAt(buffer []byte, offset int64) (int, error) {
	if offset >= int64(len(r.data)) {
		return 0, io.EOF
	}
	n := copy(buffer, r.data[offset:])
	if n < len(buffer) {
		return n, io.EOF
	}
	return n, nil
}

type UploadTarget struct {
	DC     int32
	FileID int64
	Data   []byte
	Parts  int32
}

type DownloadTarget struct {
	DC     int32
	FileID int64
	Size   int64
}

type partQueue struct {
	mu    sync.Mutex
	done  []bool
	parts int32
	next  int32
	count int64
	size  int64
	step  int64
}

func newPartQueue(parts int32, size, step int64) *partQueue {
	return &partQueue{done: make([]bool, parts), parts: parts, size: size, step: step}
}

func (q *partQueue) claim() int32 {
	q.mu.Lock()
	defer q.mu.Unlock()
	for q.next < q.parts && q.done[q.next] {
		q.next++
	}
	if q.next >= q.parts {
		return -1
	}
	part := q.next
	q.next++
	return part
}

func (q *partQueue) complete(part int32, length int64, progress func(int64, int64)) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.done[part] {
		return
	}
	q.done[part] = true
	q.count += length
	if progress != nil {
		progress(q.count, q.size)
	}
}

func (q *partQueue) rewind() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.next = 0
}

func (q *partQueue) finished() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.count == q.size
}

func Upload(ctx context.Context, dialer Dialer, target UploadTarget, options Options) (Summary, error) {
	start := time.Now()
	var summary Summary
	if options.PartSize == 0 {
		options.PartSize = DefaultPartSize
	}
	if options.MaxRetries == 0 {
		options.MaxRetries = 4
	}
	size := int64(len(target.Data))
	parts := int32((size + int64(options.PartSize) - 1) / int64(options.PartSize))
	if target.Parts != 0 && target.Parts != parts {
		return summary, ErrSize
	}
	lanes, err := lanesFor(size, options.PartSize, options.Lanes)
	if err != nil {
		return summary, err
	}
	summary.Parts = parts
	summary.Lanes = lanes
	hash := sha256.New()
	hash.Write(target.Data)
	summary.SHA256 = *(*[32]byte)(hash.Sum(nil))
	queue := newPartQueue(parts, size, int64(options.PartSize))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for {
		err = runLanes(ctx, dialer, target.DC, lanes, func(ctx context.Context, state *laneState) error {
			for {
				if err := ctx.Err(); err != nil {
					return err
				}
				part := queue.claim()
				if part < 0 {
					return nil
				}
				startOffset := int64(part) * int64(options.PartSize)
				endOffset := startOffset + int64(options.PartSize)
				if endOffset > size {
					endOffset = size
				}
				chunk := target.Data[startOffset:endOffset]
				if err := retry(ctx, options, state, func() error {
					return state.client.SavePart(ctx, target.FileID, part, chunk)
				}); err != nil {
					return err
				}
				queue.complete(part, int64(len(chunk)), options.Progress)
			}
		})
		var migrate MigrateError
		if err == nil || !errors.As(err, &migrate) {
			break
		}
		target.DC = migrate.DC
		queue.rewind()
	}
	summary.Uploaded = queue.count
	summary.Elapsed = time.Since(start)
	if err != nil {
		return summary, err
	}
	if !queue.finished() {
		return summary, ErrSize
	}
	return summary, nil
}

func Download(ctx context.Context, dialer Dialer, target DownloadTarget, options Options) ([]byte, Summary, error) {
	start := time.Now()
	var summary Summary
	if options.PartSize == 0 {
		options.PartSize = DefaultPartSize
	}
	if options.MaxRetries == 0 {
		options.MaxRetries = 4
	}
	parts := int32((target.Size + int64(options.PartSize) - 1) / int64(options.PartSize))
	lanes, err := lanesFor(target.Size, options.PartSize, options.Lanes)
	if err != nil {
		return nil, summary, err
	}
	summary.Parts = parts
	summary.Lanes = lanes
	out := make([]byte, target.Size)
	queue := newPartQueue(parts, target.Size, int64(options.PartSize))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for {
		err = runLanes(ctx, dialer, target.DC, lanes, func(ctx context.Context, state *laneState) error {
			for {
				if err := ctx.Err(); err != nil {
					return err
				}
				part := queue.claim()
				if part < 0 {
					return nil
				}
				offset := int64(part) * int64(options.PartSize)
				limit := int32(options.PartSize)
				if offset+int64(limit) > target.Size {
					limit = int32(target.Size - offset)
				}
				var chunk []byte
				if err := retry(ctx, options, state, func() error {
					data, err := state.client.ReadPart(ctx, target.FileID, offset, limit)
					if err != nil {
						return err
					}
					if int32(len(data)) != limit {
						return ErrPart
					}
					chunk = data
					return nil
				}); err != nil {
					return err
				}
				copy(out[offset:offset+int64(limit)], chunk)
				queue.complete(part, int64(limit), options.Progress)
			}
		})
		var migrate MigrateError
		if err == nil || !errors.As(err, &migrate) {
			break
		}
		target.DC = migrate.DC
		queue.rewind()
	}
	summary.Uploaded = queue.count
	summary.Elapsed = time.Since(start)
	if err != nil {
		return nil, summary, err
	}
	if !queue.finished() {
		return nil, summary, ErrSize
	}
	summary.SHA256 = sha256.Sum256(out)
	return out, summary, nil
}

type BufferFile struct {
	mu   sync.Mutex
	data map[int32][]byte
	size int64
}

func NewBufferFile(size int64) *BufferFile {
	return &BufferFile{data: make(map[int32][]byte), size: size}
}

func (b *BufferFile) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]byte, 0, b.size)
	for part := int32(0); ; part++ {
		chunk, ok := b.data[part]
		if !ok {
			break
		}
		out = append(out, chunk...)
	}
	return out
}

func (b *BufferFile) Parts() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.data)
}

func (b *BufferFile) save(part int32, data []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, exists := b.data[part]; exists {
		if bytes.Equal(b.data[part], data) {
			return nil
		}
		return ErrPart
	}
	b.data[part] = append([]byte(nil), data...)
	return nil
}
