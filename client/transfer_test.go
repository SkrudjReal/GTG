package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/goleak"

	"github.com/i-execute/GTG/internal/bootstrap"
	"github.com/i-execute/GTG/schema"
	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/views"
)

func TestTurboUploadAndDownloadParallelLanes(t *testing.T) {
	defer goleak.VerifyNone(t)

	// Generate deterministic 64 KiB payload split into 16 parts of 4 KiB across 4 lanes.
	payload := make([]byte, 64*1024)
	if _, err := rand.Read(payload); err != nil {
		t.Fatal(err)
	}
	wantSHA := sha256.Sum256(payload)

	var mu sync.Mutex
	storedParts := map[int32][]byte{}
	var uploadCalls atomic.Int32
	var downloadCalls atomic.Int32

	server, primary := startFakeManaged(t, func(req tl.Dynamic) ([]byte, error) {
		switch req.Name {
		case "upload.saveFilePart":
			uploadCalls.Add(1)
			part, _ := req.Fields["file_part"].(int32)
			data, _ := req.Fields["bytes"].([]byte)
			mu.Lock()
			storedParts[part] = append([]byte(nil), data...)
			mu.Unlock()
			return schema.Builtin().Encode(tl.Dynamic{Name: "boolTrue", Fields: map[string]any{}})
		case "upload.getFile":
			downloadCalls.Add(1)
			offset, _ := req.Fields["offset"].(int64)
			limit, _ := req.Fields["limit"].(int32)
			var chunk []byte
			if int(offset) < len(payload) {
				end := int(offset) + int(limit)
				if end > len(payload) {
					end = len(payload)
				}
				chunk = payload[offset:end]
			}
			return schema.Builtin().Encode(tl.Dynamic{
				Name: "upload.file",
				Fields: map[string]any{
					"type":  tl.Dynamic{Name: "storage.filePartial", Fields: map[string]any{}},
					"mtime": int32(1700000000),
					"bytes": chunk,
				},
			})
		default:
			return bootstrap.FakeDefaultResult(req.Name)
		}
	}, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Parallel upload across 4 lanes.
	upRes, err := TurboUpload(ctx, primary, "test.bin", bytes.NewReader(payload), int64(len(payload)), TransferOptions{
		Lanes:    4,
		PartSize: 4096,
	})
	if err != nil {
		t.Fatalf("TurboUpload: %v", err)
	}
	if upRes.Parts != 16 || upRes.Size != int64(len(payload)) || upRes.SHA256 != wantSHA {
		t.Fatalf("unexpected upload result: %+v", upRes)
	}
	if upRes.InputFile == nil || upRes.InputFile.Plan().Name != "inputFile" {
		t.Fatalf("unexpected InputFile: %v", upRes.InputFile)
	}
	if uploadCalls.Load() != 16 {
		t.Fatalf("uploadCalls = %d, want 16", uploadCalls.Load())
	}
	// Verify every part landed accurately on server.
	mu.Lock()
	var reassembled []byte
	for i := int32(0); i < 16; i++ {
		reassembled = append(reassembled, storedParts[i]...)
	}
	mu.Unlock()
	if !bytes.Equal(reassembled, payload) {
		t.Fatal("uploaded parts do not match original payload")
	}

	// Parallel download across 4 lanes.
	loc, err := views.InputDocumentFileLocation(primary.ActiveRegistry(), 1, 2, []byte{9, 8, 7}, "")
	if err != nil {
		t.Fatal(err)
	}
	gotBytes, dlRes, err := TurboDownloadBytes(ctx, primary, loc, int64(len(payload)), TransferOptions{
		Lanes:    4,
		PartSize: 4096,
	})
	if err != nil {
		t.Fatalf("TurboDownloadBytes: %v", err)
	}
	if dlRes.Size != int64(len(payload)) || dlRes.SHA256 != wantSHA || !bytes.Equal(gotBytes, payload) {
		t.Fatalf("download mismatch: size=%d shaMatch=%v", dlRes.Size, dlRes.SHA256 == wantSHA)
	}
	if downloadCalls.Load() != 16 {
		t.Fatalf("downloadCalls = %d, want 16", downloadCalls.Load())
	}

	_ = primary.Close()
	_ = server.Close()
}

func TestTurboDownloadFileMigrateExportImportAuth(t *testing.T) {
	defer goleak.VerifyNone(t)

	payload := make([]byte, 24*1024+123) // unaligned tail
	if _, err := rand.Read(payload); err != nil {
		t.Fatal(err)
	}
	wantSHA := sha256.Sum256(payload)

	key := make([]byte, 256)
	for i := range key {
		key[i] = byte(i + 3)
	}
	var salt [8]byte
	salt[0] = 9

	var exported atomic.Int32
	var imported atomic.Int32

	// DC 2 (primary): responds FILE_MIGRATE_4 to upload.getFile, serves auth.exportAuthorization.
	primarySrv, err := bootstrap.StartFake(bootstrap.FakeConfig{
		AuthKey: key,
		Salt:    salt,
		Handler: func(req tl.Dynamic) ([]byte, error) {
			switch req.Name {
			case "upload.getFile":
				return schema.Builtin().Encode(tl.Dynamic{
					Name: "rpc_error",
					Fields: map[string]any{
						"error_code":    int32(303),
						"error_message": "FILE_MIGRATE_4",
					},
				})
			case "auth.exportAuthorization":
				exported.Add(1)
				return schema.Builtin().Encode(tl.Dynamic{
					Name: "auth.exportedAuthorization",
					Fields: map[string]any{
						"id":    int64(777),
						"bytes": []byte("dc4-transfer-token"),
					},
				})
			default:
				return bootstrap.FakeDefaultResult(req.Name)
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer primarySrv.Close()

	// DC 4 (file DC): requires auth.importAuthorization, then serves chunks.
	fileSrv, err := bootstrap.StartFake(bootstrap.FakeConfig{
		AuthKey: key,
		Salt:    salt,
		Handler: func(req tl.Dynamic) ([]byte, error) {
			switch req.Name {
			case "auth.importAuthorization":
				imported.Add(1)
				user, _ := bootstrap.FakeDynamic("user", map[string]any{"id": int64(777)})
				authz, _ := bootstrap.FakeDynamic("auth.authorization", map[string]any{"user": user})
				return schema.Builtin().Encode(authz)
			case "upload.getFile":
				offset, _ := req.Fields["offset"].(int64)
				limit, _ := req.Fields["limit"].(int32)
				var chunk []byte
				if int(offset) < len(payload) {
					end := int(offset) + int(limit)
					if end > len(payload) {
						end = len(payload)
					}
					chunk = payload[offset:end]
				}
				return schema.Builtin().Encode(tl.Dynamic{
					Name: "upload.file",
					Fields: map[string]any{
						"type":  tl.Dynamic{Name: "storage.filePartial", Fields: map[string]any{}},
						"mtime": int32(1700000000),
						"bytes": chunk,
					},
				})
			default:
				return bootstrap.FakeDefaultResult(req.Name)
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer fileSrv.Close()

	primary, err := DialManaged(Config{
		Endpoint:      primarySrv.Addr(),
		Transport:     Intermediate,
		AuthKey:       key,
		ServerSalt:    salt,
		APIID:         7,
		APIHash:       []byte("api-hash"),
		DeviceModel:   "test",
		SystemVersion: "test",
		AppVersion:    "test",
		Language:      "en",
		DC:            2,
	}, nil, RetryPolicy{MaxAttempts: 2, Backoff: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer primary.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	loc, err := views.InputDocumentFileLocation(primary.ActiveRegistry(), 11, 22, []byte{1, 2, 3}, "")
	if err != nil {
		t.Fatal(err)
	}

	got, res, err := TurboDownloadBytes(ctx, primary, loc, 0, TransferOptions{
		Lanes:    3,
		PartSize: 4096,
		DCResolver: func(ctx context.Context, cfg Config, dc int) (Config, error) {
			if dc != 4 {
				t.Fatalf("resolved unexpected dc %d", dc)
			}
			cfg.Endpoint = fileSrv.Addr()
			cfg.DC = dc
			return cfg, nil
		},
	})
	if err != nil {
		t.Fatalf("TurboDownloadBytes across DC: %v", err)
	}
	if res.DC != 4 || res.Size != int64(len(payload)) || res.SHA256 != wantSHA || !bytes.Equal(got, payload) {
		t.Fatalf("cross-DC download mismatch: dc=%d size=%d want=%d shaMatch=%v", res.DC, res.Size, len(payload), res.SHA256 == wantSHA)
	}
	if exported.Load() != 1 {
		t.Fatalf("exported = %d, want 1", exported.Load())
	}
	if imported.Load() != 3 {
		t.Fatalf("imported = %d, want 3 (one per lane)", imported.Load())
	}
	_ = primary.Close()
	_ = fileSrv.Close()
	_ = primarySrv.Close()
}
