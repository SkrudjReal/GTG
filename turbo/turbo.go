package turbo

import (
	"context"
	"errors"
	"sync"
	"time"
)

var (
	ErrSize      = errors.New("gtg turbo: size mismatch")
	ErrLanes     = errors.New("gtg turbo: lanes rejected")
	ErrFloodWait = errors.New("gtg turbo: flood wait exceeds limit")
	ErrPart      = errors.New("gtg turbo: part rejected")
)

type FloodError struct {
	Wait time.Duration
}

func (f FloodError) Error() string { return "gtg turbo: flood wait" }

type MigrateError struct {
	DC int32
}

func (m MigrateError) Error() string { return "gtg turbo: file migrate" }

type FileClient interface {
	SavePart(ctx context.Context, fileID int64, part int32, data []byte) error
	ReadPart(ctx context.Context, fileID int64, offset int64, limit int32) ([]byte, error)
	Close() error
}

type Dialer interface {
	DialFileDC(ctx context.Context, dc int32) (FileClient, error)
}

type Options struct {
	Lanes      int
	PartSize   int32
	MaxFlood   time.Duration
	MaxRetries int
	Progress   func(done, total int64)
}

type Summary struct {
	Parts    int32
	Lanes    int
	SHA256   [32]byte
	Uploaded int64
	Elapsed  time.Duration
}

const (
	DefaultPartSize = 256 * 1024
	MaxLanes        = 8
	minPartSize     = 1024
	maxPartSize     = 512 * 1024
)

func lanesFor(size int64, partSize int32, want int) (int, error) {
	if partSize < minPartSize || partSize > maxPartSize {
		return 0, ErrLanes
	}
	parts := int((size + int64(partSize) - 1) / int64(partSize))
	if want <= 0 {
		want = (parts + 3) / 4
	}
	if want > MaxLanes {
		want = MaxLanes
	}
	if want > parts {
		want = parts
	}
	if want < 1 {
		want = 1
	}
	return want, nil
}

type laneState struct {
	client FileClient
	bad    bool
}

func runLanes(ctx context.Context, dialer Dialer, dc int32, lanes int, work func(context.Context, *laneState) error) error {
	states := make([]*laneState, lanes)
	var wg sync.WaitGroup
	errs := make([]error, lanes)
	for index := 0; index < lanes; index++ {
		client, err := dialer.DialFileDC(ctx, dc)
		if err != nil {
			for previous := 0; previous < index; previous++ {
				_ = states[previous].client.Close()
			}
			return err
		}
		states[index] = &laneState{client: client}
	}
	for index := 0; index < lanes; index++ {
		wg.Add(1)
		go func(position int) {
			defer wg.Done()
			defer func() { _ = states[position].client.Close() }()
			errs[position] = work(ctx, states[position])
		}(index)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func retry(ctx context.Context, options Options, state *laneState, run func() error) error {
	delay := 50 * time.Millisecond
	for attempt := 0; ; attempt++ {
		err := run()
		if err == nil {
			return nil
		}
		var flood FloodError
		var migrate MigrateError
		switch {
		case errors.As(err, &flood):
			if options.MaxFlood <= 0 || flood.Wait > options.MaxFlood {
				return ErrFloodWait
			}
			if err := sleepContext(ctx, flood.Wait); err != nil {
				return err
			}
		case errors.As(err, &migrate):
			state.bad = true
			return err
		case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
			return err
		default:
			if attempt >= options.MaxRetries {
				return err
			}
			if err := sleepContext(ctx, delay); err != nil {
				return err
			}
			delay *= 2
		}
	}
}

func sleepContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
