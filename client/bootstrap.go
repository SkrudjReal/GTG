package client

import (
	"context"
	"github.com/i-execute/GTG/internal/mask"
	"net"
	"strconv"
	"sync"

	"github.com/i-execute/GTG/internal/bootstrap"
	"github.com/i-execute/GTG/session"
)

// AuthKeyResult holds the freshly negotiated MTProto authorization key,
// initial server salt, and server time offset returned by CreateAuthKey.
type AuthKeyResult struct {
	AuthKey    []byte
	ServerSalt [8]byte
	TimeOffset int64
	Endpoint   string
	Transport  Transport
	DC         int
}

// Clear wipes sensitive key material from the result.
func (r *AuthKeyResult) Clear() {
	if r == nil {
		return
	}
	clear(r.AuthKey)
	r.AuthKey = nil
	clear(r.ServerSalt[:])
}

// CreateAuthKey performs a fresh MTProto DH handshake against endpoint on dc
// and returns the negotiated authorization key and initial server salt.
func CreateAuthKey(ctx context.Context, endpoint string, transport Transport, testDC bool, dc int) (AuthKeyResult, error) {
	if endpoint == "" || dc <= 0 {
		return AuthKeyResult{}, ErrRPC
	}
	res, err := bootstrap.CreateAuthKeyDC(ctx, endpoint, bootstrap.Transport(transport), testDC, int32(dc))
	if err != nil {
		return AuthKeyResult{}, err
	}
	defer res.Close()
	return AuthKeyResult{
		AuthKey:    append([]byte(nil), res.AuthKey...),
		ServerSalt: res.ServerSalt,
		TimeOffset: res.TimeOffset,
		Endpoint:   res.Endpoint,
		Transport:  Transport(res.Transport),
		DC:         dc,
	}, nil
}

// HandshakeCount returns the cumulative count of DH handshakes performed in
// this process (useful for verifying zero-handshake session restores).
func HandshakeCount() int64 {
	return bootstrap.HandshakeCount()
}

// DCMapResolver returns a thread-safe DCResolver backed by dcs (defaulting to
// session.ProductionDCs() when nil). It caches negotiated auth keys per DC and
// runs CreateAuthKey on demand during DC migrations (BOT_MIGRATE, USER_MIGRATE,
// FILE_MIGRATE).
func DCMapResolver(dcs []session.DC, transport Transport, testDC bool) DCResolver {
	if len(dcs) == 0 {
		dcs = session.ProductionDCs()
	} else if !testDC {
		dcs = healLegacyProductionDCs(dcs)
	}
	endpoints := make(map[int]string, len(dcs))
	for _, dc := range dcs {
		if dc.ID > 0 && dc.Address != "" && dc.Port > 0 {
			endpoints[int(dc.ID)] = net.JoinHostPort(dc.Address, strconv.Itoa(int(dc.Port)))
		}
	}
	var mu sync.Mutex
	cache := make(map[int]AuthKeyResult)

	return func(ctx context.Context, cfg Config, targetDC int) (Config, error) {
		mu.Lock()
		cached, ok := cache[targetDC]
		mu.Unlock()
		if ok && len(cached.AuthKey) == 256 {
			out := cloneConfig(cfg)
			out.Endpoint = cached.Endpoint
			out.AuthKey = append([]byte(nil), cached.AuthKey...)
			out.ServerSalt = cached.ServerSalt
			out.TimeOffset = cached.TimeOffset
			out.Transport = cached.Transport
			out.DC = targetDC
			return out, nil
		}
		ep, exists := endpoints[targetDC]
		if !exists {
			return Config{}, ErrLifecycle
		}
		fresh, err := CreateAuthKey(ctx, ep, transport, testDC, targetDC)
		if err != nil {
			return Config{}, err
		}
		mu.Lock()
		cache[targetDC] = AuthKeyResult{
			AuthKey:    append([]byte(nil), fresh.AuthKey...),
			ServerSalt: fresh.ServerSalt,
			TimeOffset: fresh.TimeOffset,
			Endpoint:   fresh.Endpoint,
			Transport:  fresh.Transport,
			DC:         targetDC,
		}
		mu.Unlock()
		out := cloneConfig(cfg)
		out.Endpoint = fresh.Endpoint
		out.AuthKey = fresh.AuthKey
		out.ServerSalt = fresh.ServerSalt
		out.TimeOffset = fresh.TimeOffset
		out.Transport = fresh.Transport
		out.DC = targetDC
		return out, nil
	}
}

// healLegacyProductionDCs repairs the exact swapped DC3/DC4 pair written into
// vaults by GTG v0.0.3 (DC3=149.154.167.91, DC4=149.154.175.100) without
// modifying custom DC lists or any other endpoints.
func healLegacyProductionDCs(dcs []session.DC) []session.DC {
	dc3Idx, dc4Idx := -1, -1
	for i, dc := range dcs {
		if dc.ID == 3 && dc.Address == mask.IP14915416791.String() {
			dc3Idx = i
		} else if dc.ID == 4 && dc.Address == mask.IP149154175100.String() {
			dc4Idx = i
		}
	}
	if dc3Idx < 0 || dc4Idx < 0 {
		return dcs
	}
	fixed := append([]session.DC(nil), dcs...)
	fixed[dc3Idx].Address = mask.IP149154175100.String()
	fixed[dc4Idx].Address = mask.IP14915416791.String()
	return fixed
}
