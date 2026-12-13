package client

import "github.com/i-execute/GTG/internal/bootstrap"

// TransportError is a signed MTProto transport status, distinct from RPCError.
// -404 means the DC could not accept the auth-key/packet; -429 is a transport
// flood without a server-specified retry duration. Neither authorizes automatic
// key deletion, session rotation or repeated reconnects.
type TransportError = bootstrap.TransportError

// BadMessageError retains the final service code when protocol retries stop.
type BadMessageError = bootstrap.BadMessageError

// FrameDiag captures bounded, secret-free wire frame metadata for diagnostics.
type FrameDiag = bootstrap.FrameDiag

// ErrReceiveLimit rejects a compressed frame exceeding bounded decoded work.
var ErrReceiveLimit = bootstrap.ErrReceiveLimit
