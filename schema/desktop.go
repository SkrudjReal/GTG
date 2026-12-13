package schema

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var ErrDesktop = errors.New("gtg: desktop schema fetch failed")

const (
	DefaultDesktopPrimary = "https://raw.githubusercontent.com/telegramdesktop/tdesktop/dev/Telegram/SourceFiles/mtproto/scheme"
	DefaultDesktopMirror  = "https://cdn.jsdelivr.net/gh/telegramdesktop/tdesktop@dev/Telegram/SourceFiles/mtproto/scheme"
	DesktopCommitURL      = "https://api.github.com/repos/telegramdesktop/tdesktop/commits?sha=dev&path=Telegram/SourceFiles/mtproto/scheme/api.tl&per_page=1"
	defaultMaxSchemaBytes = int64(8 << 20)
	defaultFetchTimeout   = 20 * time.Second
)

type DesktopFileMeta struct {
	URL    string `json:"url"`
	ETag   string `json:"etag,omitempty"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type DesktopMeta struct {
	Layer     int                        `json:"layer"`
	Commit    string                     `json:"commit,omitempty"`
	Source    string                     `json:"source"`
	FetchedAt time.Time                  `json:"fetched_at"`
	Files     map[string]DesktopFileMeta `json:"files"`
}

type DesktopBundle struct {
	API     []byte
	MTProto []byte
	Meta    DesktopMeta
}

type DesktopOptions struct {
	Dir           string
	Client        *http.Client
	MaxBytes      int64
	PrimaryBase   string
	MirrorBase    string
	CommitURL     string
	ResolveCommit func(ctx context.Context, location string) string
	Now           func() time.Time
}

type DesktopStore struct {
	dir           string
	client        *http.Client
	maxBytes      int64
	primaryBase   string
	mirrorBase    string
	commitURL     string
	resolveCommit func(ctx context.Context, location string) string
	now           func() time.Time
}

func NewDesktop(options DesktopOptions) (*DesktopStore, error) {
	if options.Dir == "" {
		return nil, fmt.Errorf("%w: missing cache directory", ErrDesktop)
	}
	if options.Client == nil {
		options.Client = &http.Client{Timeout: defaultFetchTimeout}
	}
	if options.MaxBytes <= 0 {
		options.MaxBytes = defaultMaxSchemaBytes
	}
	if options.PrimaryBase == "" {
		options.PrimaryBase = DefaultDesktopPrimary
	}
	if options.MirrorBase == "" {
		options.MirrorBase = DefaultDesktopMirror
	}
	if options.CommitURL == "" {
		options.CommitURL = DesktopCommitURL
	}
	options.PrimaryBase = strings.TrimSuffix(options.PrimaryBase, "/")
	options.MirrorBase = strings.TrimSuffix(options.MirrorBase, "/")
	if options.ResolveCommit == nil {
		options.ResolveCommit = fetchCommitSHA
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	return &DesktopStore{
		dir:           options.Dir,
		client:        options.Client,
		maxBytes:      options.MaxBytes,
		primaryBase:   options.PrimaryBase,
		mirrorBase:    options.MirrorBase,
		commitURL:     options.CommitURL,
		resolveCommit: options.ResolveCommit,
		now:           options.Now,
	}, nil
}

func (x *DesktopStore) Fetch(ctx context.Context) (DesktopBundle, error) {
	return x.fetch(ctx, true)
}

// FetchCandidate fetches without replacing the on-disk cache. Validate and
// compile the candidate before committing it with Restore.
func (x *DesktopStore) FetchCandidate(ctx context.Context) (DesktopBundle, error) {
	return x.fetch(ctx, false)
}

func (x *DesktopStore) fetch(ctx context.Context, persist bool) (DesktopBundle, error) {
	cached, cachedErr := x.Load()
	names := []string{"api.tl", "mtproto.tl"}
	bodies := make(map[string][]byte, len(names))
	metas := make(map[string]DesktopFileMeta, len(names))
	source := "primary"
	usedMirror := false
	for _, name := range names {
		body, meta, viaMirror, err := x.fetchOne(ctx, name, cached, cachedErr == nil)
		if err != nil {
			return DesktopBundle{}, fmt.Errorf("%w: %s: %v", ErrDesktop, name, err)
		}
		bodies[name] = body
		metas[name] = meta
		if viaMirror {
			usedMirror = true
		}
	}
	if usedMirror {
		source = "mirror"
	}
	layer, err := layerFromTL(bodies["api.tl"])
	if err != nil {
		return DesktopBundle{}, fmt.Errorf("%w: layer: %v", ErrDesktop, err)
	}
	commit := x.resolveCommit(ctx, x.primaryBase+"/api.tl")
	meta := DesktopMeta{
		Layer:     layer,
		Commit:    commit,
		Source:    source,
		FetchedAt: x.now().UTC(),
		Files:     metas,
	}
	if persist {
		if err := x.persist(bodies, meta); err != nil {
			return DesktopBundle{}, fmt.Errorf("%w: %v", ErrDesktop, err)
		}
	}
	return DesktopBundle{API: bodies["api.tl"], MTProto: bodies["mtproto.tl"], Meta: meta}, nil
}

func (x *DesktopStore) Load() (DesktopBundle, error) {
	lock, err := lockCache(x.dir, false)
	if err != nil {
		return DesktopBundle{}, fmt.Errorf("%w: cache lock: %v", ErrDesktop, err)
	}
	defer lock.Close()
	meta, err := x.readMeta()
	if err != nil {
		return DesktopBundle{}, err
	}
	bodies := make(map[string][]byte, 2)
	for _, name := range []string{"api.tl", "mtproto.tl"} {
		data, err := os.ReadFile(filepath.Join(x.dir, name))
		if err != nil {
			return DesktopBundle{}, fmt.Errorf("%w: read %s: %v", ErrDesktop, name, err)
		}
		fileMeta, ok := meta.Files[name]
		if !ok {
			return DesktopBundle{}, fmt.Errorf("%w: meta missing %s", ErrDesktop, name)
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != fileMeta.SHA256 {
			return DesktopBundle{}, fmt.Errorf("%w: cache digest mismatch for %s", ErrDesktop, name)
		}
		bodies[name] = data
	}
	return DesktopBundle{API: bodies["api.tl"], MTProto: bodies["mtproto.tl"], Meta: meta}, nil
}

func (x *DesktopStore) Restore(bundle DesktopBundle) error {
	if len(bundle.API) == 0 || len(bundle.MTProto) == 0 {
		return fmt.Errorf("%w: empty bundle", ErrDesktop)
	}
	return x.persist(map[string][]byte{"api.tl": bundle.API, "mtproto.tl": bundle.MTProto}, bundle.Meta)
}

func (x *DesktopStore) fetchOne(ctx context.Context, name string, cached DesktopBundle, haveCache bool) ([]byte, DesktopFileMeta, bool, error) {
	var lastErr error
	for attempt, base := range []string{x.primaryBase, x.mirrorBase} {
		location := base + "/" + name
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
		if err != nil {
			lastErr = err
			continue
		}
		if haveCache {
			if fileMeta, ok := cached.Meta.Files[name]; ok && fileMeta.ETag != "" {
				request.Header.Set("If-None-Match", fileMeta.ETag)
			}
		}
		response, err := x.client.Do(request)
		if err != nil {
			lastErr = err
			continue
		}
		if response.StatusCode == http.StatusNotModified {
			response.Body.Close()
			if !haveCache {
				lastErr = fmt.Errorf("not modified without cache")
				continue
			}
			return cached.File(name), cached.Meta.Files[name], attempt == 1, nil
		}
		if response.StatusCode != http.StatusOK {
			response.Body.Close()
			lastErr = fmt.Errorf("status %d", response.StatusCode)
			continue
		}
		data, err := readDesktopLimited(response.Body, x.maxBytes)
		response.Body.Close()
		if err != nil {
			lastErr = err
			continue
		}
		sum := sha256.Sum256(data)
		fileMeta := DesktopFileMeta{
			URL:    location,
			ETag:   strings.TrimSpace(response.Header.Get("ETag")),
			SHA256: hex.EncodeToString(sum[:]),
			Size:   int64(len(data)),
		}
		return data, fileMeta, attempt == 1, nil
	}
	return nil, DesktopFileMeta{}, false, lastErr
}

func (b DesktopBundle) File(name string) []byte {
	if name == "api.tl" {
		return b.API
	}
	return b.MTProto
}

func (x *DesktopStore) persist(bodies map[string][]byte, meta DesktopMeta) error {
	if err := os.MkdirAll(x.dir, 0o755); err != nil {
		return err
	}
	lock, err := lockCache(x.dir, true)
	if err != nil {
		return err
	}
	defer lock.Close()
	encoded, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	for name, data := range bodies {
		if err := atomicWrite(filepath.Join(x.dir, name), data, 0o644); err != nil {
			return err
		}
	}
	return atomicWrite(filepath.Join(x.dir, "meta.json"), encoded, 0o644)
}

func (x *DesktopStore) readMeta() (DesktopMeta, error) {
	var meta DesktopMeta
	data, err := os.ReadFile(filepath.Join(x.dir, "meta.json"))
	if err != nil {
		return meta, fmt.Errorf("%w: meta: %v", ErrDesktop, err)
	}
	if err := json.Unmarshal(data, &meta); err != nil {
		return DesktopMeta{}, fmt.Errorf("%w: meta: %v", ErrDesktop, err)
	}
	if meta.Layer <= 0 || len(meta.Files) != 2 {
		return DesktopMeta{}, fmt.Errorf("%w: meta incomplete", ErrDesktop)
	}
	return meta, nil
}

func layerFromTL(data []byte) (int, error) {
	for len(data) != 0 {
		var line []byte
		line, data, _ = bytes.Cut(data, []byte{'\n'})
		line = bytes.TrimSpace(line)
		if !bytes.HasPrefix(line, []byte("//")) {
			continue
		}
		fields := strings.Fields(string(line[2:]))
		if len(fields) != 2 || fields[0] != "LAYER" {
			continue
		}
		layer, err := strconv.Atoi(fields[1])
		if err != nil || layer <= 0 {
			continue
		}
		return layer, nil
	}
	return 0, fmt.Errorf("layer marker not found")
}

func readDesktopLimited(source io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(source, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("schema exceeds %d bytes", limit)
	}
	return data, nil
}

func fetchCommitSHA(ctx context.Context, location string) string {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, DesktopCommitURL, nil)
	if err != nil {
		return ""
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	client := &http.Client{Timeout: 10 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return ""
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return ""
	}
	data, err := readDesktopLimited(response.Body, 1<<20)
	if err != nil {
		return ""
	}
	var payload []struct {
		SHA string `json:"sha"`
	}
	if err := json.Unmarshal(data, &payload); err != nil || len(payload) == 0 {
		return ""
	}
	return payload[0].SHA
}
