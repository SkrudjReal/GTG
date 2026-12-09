package client

import (
	"context"
	"crypto/rand"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/goleak"

	"github.com/i-execute/GTG/core"
	"github.com/i-execute/GTG/entities"
	"github.com/i-execute/GTG/internal/bootstrap"
	"github.com/i-execute/GTG/internal/tlgen"
	"github.com/i-execute/GTG/runtime"
	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/updates"
)

func TestSoakFakeGoleak(t *testing.T) {
	key := make([]byte, 256)
	for index := range key {
		key[index] = byte(index + 1)
	}
	var salt [8]byte
	salt[0] = 5
	server, err := bootstrap.StartFake(bootstrap.FakeConfig{Handshake: true, AuthKey: key, Salt: salt})
	if err != nil {
		t.Fatal(err)
	}
	server.SetHandler(func(request tl.Dynamic) ([]byte, error) {
		if request.Name == "updates.getDifference" {
			pts := int(0)
			switch value := request.Fields["pts"].(type) {
			case int:
				pts = value
			case int32:
				pts = int(value)
			case int64:
				pts = int(value)
			}
			if pts < 5 {
				return fakeDifferencePayload(t, true), nil
			}
			return fakeDifferencePayload(t, false), nil
		}
		return bootstrap.FakeDefaultResult(request.Name)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runCtx, cancelRun := context.WithCancel(context.Background())
	var runDone chan error
	var managed *Managed
	defer func() {
		cancelRun()
		if managed != nil {
			_ = managed.Close()
		}
		_ = server.Close()
		goleak.VerifyNone(t)
	}()

	public, _ := server.PublicKey()
	authResult, err := bootstrap.CreateAuthKeyWithKeys(ctx, server.Addr(), bootstrap.Intermediate, false, 1, []core.RSAPublicKey{public}, rand.Reader)
	if err != nil {
		t.Fatalf("handshake: %v", err)
	}
	defer authResult.Close()

	policy := RetryPolicy{MaxAttempts: 3, Backoff: 20 * time.Millisecond, MaxFloodWait: 3 * time.Second}
	managed, err = NewManaged(configFromAuth(authResult), func(ctx context.Context, value Config) (RPCSession, error) {
		return Dial(ctx, value)
	}, nil, policy)
	if err != nil {
		t.Fatalf("managed: %v", err)
	}
	authorize := tlgen.MethodAuthImportBotAuthorization_67A3FF2C{
		FFlags1:        0,
		FApiId2:        7,
		FApiHash3:      "api-hash",
		FBotAuthToken4: "token",
	}.Request()
	if value, err := managed.Call(ctx, authorize); err != nil || value.Name != "auth.authorization" {
		t.Fatalf("authorize: %v %v", err, value)
	}

	entitiesCache := entities.New()
	entitiesCache.Put(entities.Entity{ID: 9, AccessHash: 10, Kind: entities.User})
	state, err := updates.New(updates.Snapshot{})
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := runtime.NewMTProtoAdapter(managed, state, entitiesCache, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	var events atomic.Int64
	var unique sync.Map
	duplicates := atomic.Int64{}
	router := runtime.NewRouter()
	if _, err := router.Handle(0, 0, func(handlerCtx context.Context, update runtime.Update) error {
		message := update.PrimaryMessage()
		if message == nil {
			return nil
		}
		events.Add(1)
		key := message.ID
		if _, loaded := unique.LoadOrStore(key, true); loaded {
			duplicates.Add(1)
		}
		return nil
	}, runtime.Type(runtime.KindMessage)); err != nil {
		t.Fatalf("router: %v", err)
	}
	bot, err := runtime.NewClient(runtime.WithTransport(runtime.TransportMTProto), runtime.WithMTProto(adapter), runtime.WithRouter(router))
	if err != nil {
		t.Fatalf("bot: %v", err)
	}
	runDone = make(chan error, 1)
	go func() {
		runDone <- bot.Run(runCtx)
	}()

	for _, moment := range []time.Duration{3 * time.Second, 6 * time.Second} {
		time.Sleep(moment)
		if err := managed.Disconnect(); err != nil {
			t.Fatalf("disconnect: %v", err)
		}
	}
	time.Sleep(3 * time.Second)
	cancelRun()
	select {
	case err := <-runDone:
		if err != nil && runCtx.Err() == nil {
			t.Fatalf("run: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not stop")
	}
	if events.Load() == 0 {
		t.Fatal("no events during soak")
	}
	t.Logf("soak events=%d dups=%d", events.Load(), duplicates.Load())
}
