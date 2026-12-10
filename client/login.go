package client

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"

	"github.com/i-execute/GTG/core"
	"github.com/i-execute/GTG/tl"
)

type Params = map[string]any

func (x *Client) Invoke(ctx context.Context, name string, params Params) (tl.Dynamic, error) {
	fields := make(map[string]any, len(params))
	for key, value := range params {
		converted, err := invokeValue(value)
		if err != nil {
			return tl.Dynamic{}, fmt.Errorf("%w: %s: %s: %v", ErrParam, name, key, err)
		}
		fields[key] = converted
	}
	return x.Call(ctx, tl.Dynamic{Name: name, Fields: fields})
}

func invokeValue(value any) (any, error) {
	switch typed := value.(type) {
	case map[string]any:
		constructor, ok := typed["_"].(string)
		if !ok {
			return nil, fmt.Errorf("nested value without constructor marker")
		}
		fields := make(map[string]any, len(typed)-1)
		for key, item := range typed {
			if key == "_" {
				continue
			}
			converted, err := invokeValue(item)
			if err != nil {
				return nil, err
			}
			fields[key] = converted
		}
		return tl.Dynamic{Name: constructor, Fields: fields}, nil
	case []any:
		items := make([]any, 0, len(typed))
		for _, item := range typed {
			converted, err := invokeValue(item)
			if err != nil {
				return nil, err
			}
			items = append(items, converted)
		}
		return items, nil
	default:
		return value, nil
	}
}

// Login flow for a fresh user session: auth.sendCode → auth.signIn →
// (optional) auth.checkPassword with the cloud-password SRP proof. All calls
// go through the dynamic Invoke against the runtime schema.

// SendCode requests a login code for the phone number and returns the
// phone_code_hash needed by SignIn plus the delivery type constructor name
// (auth.sentCodeTypeApp, auth.sentCodeTypeSms, ...).
func (x *Client) SendCode(ctx context.Context, phone string) (string, string, error) {
	if x == nil || phone == "" {
		return "", "", ErrRPC
	}
	value, err := x.Invoke(ctx, "auth.sendCode", Params{
		"phone_number": phone,
		"api_id":       int32(x.apiID),
		"api_hash":     string(x.apiHash),
		"settings":     tl.Dynamic{Name: "codeSettings", Fields: map[string]any{}},
	})
	if err != nil {
		return "", "", err
	}
	hash, _ := value.Fields["phone_code_hash"].(string)
	if hash == "" {
		return "", "", fmt.Errorf("%w: sendCode without phone_code_hash", ErrRPC)
	}
	sentType, _ := value.Fields["type"].(tl.Dynamic)
	return hash, sentType.Name, nil
}

// SignIn exchanges the code for authorization. A 2FA-protected account
// returns the SESSION_PASSWORD_NEEDED RPC error; follow up with
// CheckPassword.
func (x *Client) SignIn(ctx context.Context, phone, codeHash, code string) error {
	if x == nil || phone == "" || codeHash == "" || code == "" {
		return ErrRPC
	}
	_, err := x.Invoke(ctx, "auth.signIn", Params{
		"phone_number":    phone,
		"phone_code_hash": codeHash,
		"phone_code":      code,
	})
	return err
}

// CheckPassword proves the cloud password with SRP and completes the
// authorization.
func (x *Client) CheckPassword(ctx context.Context, password string) error {
	if x == nil || password == "" {
		return ErrRPC
	}
	value, err := x.Invoke(ctx, "account.getPassword", Params{})
	if err != nil {
		return err
	}
	fields := value.Fields
	algoValue, _ := fields["current_algo"].(tl.Dynamic)
	serverB, _ := fields["srp_B"].([]byte)
	srpID, _ := fields["srp_id"].(int64)
	if algoValue.Name == "" || len(serverB) == 0 {
		return fmt.Errorf("%w: no current password algo", ErrRPC)
	}
	params := core.SRPParameters{ID: srpID}
	params.Salt1, _ = algoValue.Fields["salt1"].([]byte)
	params.Salt2, _ = algoValue.Fields["salt2"].([]byte)
	gValue, _ := algoValue.Fields["g"].(int32)
	params.Generator = int(gValue)
	params.Prime, _ = algoValue.Fields["p"].([]byte)
	params.PublicB = serverB
	if err := core.ValidateSafePrime(params.Prime, params.Generator); err != nil {
		return err
	}
	if err := core.ValidateDHPublic(params.Prime, params.PublicB); err != nil {
		return err
	}
	privateA := make([]byte, len(params.Prime))
	if _, err := io.ReadFull(rand.Reader, privateA); err != nil {
		return err
	}
	proof, err := core.BuildSRPProof(params, password, privateA)
	if err != nil {
		return err
	}
	_, err = x.Invoke(ctx, "auth.checkPassword", Params{
		"password": tl.Dynamic{Name: "inputCheckPasswordSRP", Fields: map[string]any{
			"srp_id": proof.ID,
			"A":      proof.A,
			"M1":     proof.M1[:],
		}},
	})
	return err
}

// rpcMessage extracts the RPC error message when present.
func rpcMessage(err error) string {
	var rpcErr *RPCError
	if errors.As(err, &rpcErr) {
		return rpcErr.Message
	}
	return ""
}

// IsPasswordNeeded reports whether the error is SESSION_PASSWORD_NEEDED.
func IsPasswordNeeded(err error) bool {
	return rpcMessage(err) == "SESSION_PASSWORD_NEEDED"
}

// IsSessionInvalid reports whether the session can no longer be used
// (revoked, expired or unbound key): the owner must import a fresh session.
func IsSessionInvalid(err error) bool {
	switch rpcMessage(err) {
	case "SESSION_REVOKED", "AUTH_KEY_EXPIRED", "AUTH_KEY_UNBOUND", "SESSION_EXPIRED":
		return true
	}
	return false
}
