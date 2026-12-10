package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"math"
	"strings"

	"github.com/i-execute/GTG/core"
	"github.com/i-execute/GTG/tlpack"
)

var ErrFlow = errors.New("gtg: invalid authorization flow request")

type ObjectCaller interface {
	CallObject(ctx context.Context, name string, fields map[string]tlpack.Value) (*tlpack.Object, error)
}

type Flow struct {
	call    ObjectCaller
	apiID   int32
	apiHash []byte
}

func NewFlow(call ObjectCaller, apiID int, apiHash []byte) (*Flow, error) {
	if call == nil || apiID <= 0 || apiID > math.MaxInt32 || len(apiHash) == 0 {
		return nil, ErrFlow
	}
	return &Flow{call: call, apiID: int32(apiID), apiHash: append([]byte(nil), apiHash...)}, nil
}

func (x *Flow) Close() {
	if x == nil {
		return
	}
	clear(x.apiHash)
	x.apiHash = nil
	x.call = nil
	x.apiID = 0
}

func (x *Flow) SendCode(ctx context.Context, phone string) (*tlpack.Object, error) {
	if x == nil || x.call == nil || !validPhone(phone) || len(x.apiHash) == 0 {
		return nil, ErrFlow
	}
	reg := tlpack.Current()
	if reg == nil {
		return nil, ErrFlow
	}
	settings, ok := reg.PlanByName("codeSettings")
	if !ok {
		return nil, ErrFlow
	}
	return x.call.CallObject(ctx, "auth.sendCode", map[string]tlpack.Value{
		"phone_number": tlpack.VString(phone),
		"api_id":       tlpack.VInt32(x.apiID),
		"api_hash":     tlpack.VString(string(x.apiHash)),
		"settings":     tlpack.VObject(tlpack.NewObject(settings)),
	})
}

func (x *Flow) SignIn(ctx context.Context, phone, codeHash string, code []byte) (*tlpack.Object, error) {
	if x == nil || x.call == nil || !validPhone(phone) || codeHash == "" || len(code) == 0 || len(code) > 128 {
		return nil, ErrFlow
	}
	copyCode := append([]byte(nil), code...)
	defer clear(copyCode)
	return x.call.CallObject(ctx, "auth.signIn", map[string]tlpack.Value{
		"phone_number":    tlpack.VString(phone),
		"phone_code_hash": tlpack.VString(codeHash),
		"phone_code":      tlpack.VString(string(copyCode)),
	})
}

func (x *Flow) SignUp(ctx context.Context, phone, codeHash, firstName, lastName string) (*tlpack.Object, error) {
	if x == nil || x.call == nil || !validPhone(phone) || codeHash == "" || strings.TrimSpace(firstName) == "" {
		return nil, ErrFlow
	}
	fields := map[string]tlpack.Value{
		"phone_number":    tlpack.VString(phone),
		"phone_code_hash": tlpack.VString(codeHash),
		"first_name":      tlpack.VString(firstName),
		"last_name":       tlpack.VString(lastName),
	}
	return x.call.CallObject(ctx, "auth.signUp", fields)
}

func (x *Flow) CheckPassword(ctx context.Context, password []byte) (*tlpack.Object, error) {
	if x == nil || x.call == nil || len(password) == 0 {
		return nil, ErrFlow
	}
	account, err := x.call.CallObject(ctx, "account.getPassword", nil)
	if err != nil {
		return nil, err
	}
	parameters, err := passwordParameters(account)
	if err != nil {
		return nil, err
	}
	defer destroyParameters(&parameters)
	private := make([]byte, len(parameters.Prime))
	if _, err := rand.Read(private); err != nil {
		clear(private)
		return nil, err
	}
	defer clear(private)
	copyPassword := append([]byte(nil), password...)
	defer clear(copyPassword)
	proof, err := core.BuildSRPProof(parameters, string(copyPassword), private)
	if err != nil {
		return nil, err
	}
	defer clear(proof.A)
	reg := tlpack.Current()
	if reg == nil {
		return nil, ErrFlow
	}
	plan, ok := reg.PlanByName("inputCheckPasswordSRP")
	if !ok {
		return nil, ErrFlow
	}
	input := tlpack.NewObject(plan)
	input.Set("srp_id", tlpack.VInt64(proof.ID))
	m1 := append([]byte(nil), proof.M1[:]...)
	defer clear(m1)
	input.Set("A", tlpack.VBytes(append([]byte(nil), proof.A...)))
	input.Set("M1", tlpack.VBytes(m1))
	return x.call.CallObject(ctx, "auth.checkPassword", map[string]tlpack.Value{"password": tlpack.VObject(input)})
}

func (x *Flow) LogOut(ctx context.Context) (*tlpack.Object, error) {
	if x == nil || x.call == nil {
		return nil, ErrFlow
	}
	return x.call.CallObject(ctx, "auth.logOut", nil)
}

func passwordParameters(value *tlpack.Object) (core.SRPParameters, error) {
	if value == nil || value.Plan().Name != "account.password" {
		return core.SRPParameters{}, ErrFlow
	}
	hasPassword := false
	if flag, ok := value.Field("has_password"); ok {
		hasPassword, _ = flag.True()
	}
	algoValue, hasAlgo := value.Field("current_algo")
	srpBValue, hasB := value.Field("srp_B")
	srpIDValue, hasID := value.Field("srp_id")
	algo, algoOK := algoValue.Object()
	srpB, bOK := srpBValue.Bytes()
	srpID, idOK := srpIDValue.Int64()
	if !hasPassword || !hasAlgo || !hasB || !hasID || !algoOK || !bOK || !idOK {
		return core.SRPParameters{}, ErrFlow
	}
	if algo.Plan().Name != "passwordKdfAlgoSHA256SHA256PBKDF2HMACSHA512iter100000SHA256ModPow" {
		return core.SRPParameters{}, ErrFlow
	}
	gValue, hasG := algo.Field("g")
	pValue, hasP := algo.Field("p")
	salt1Value, hasSalt1 := algo.Field("salt1")
	salt2Value, hasSalt2 := algo.Field("salt2")
	g, gOK := gValue.Int32()
	p, pOK := pValue.Bytes()
	salt1, salt1OK := salt1Value.Bytes()
	salt2, salt2OK := salt2Value.Bytes()
	if !hasG || !hasP || !hasSalt1 || !hasSalt2 || !gOK || !pOK || !salt1OK || !salt2OK {
		return core.SRPParameters{}, ErrFlow
	}
	parameters := core.SRPParameters{
		ID:        srpID,
		Generator: int(g),
		Prime:     append([]byte(nil), p...),
		Salt1:     append([]byte(nil), salt1...),
		Salt2:     append([]byte(nil), salt2...),
		PublicB:   append([]byte(nil), srpB...),
	}
	if err := core.ValidateSafePrime(parameters.Prime, parameters.Generator); err != nil {
		destroyParameters(&parameters)
		return core.SRPParameters{}, err
	}
	if err := core.ValidateDHPublic(parameters.Prime, parameters.PublicB); err != nil {
		destroyParameters(&parameters)
		return core.SRPParameters{}, err
	}
	return parameters, nil
}

func destroyParameters(value *core.SRPParameters) {
	if value == nil {
		return
	}
	clear(value.Prime)
	clear(value.Salt1)
	clear(value.Salt2)
	clear(value.PublicB)
	*value = core.SRPParameters{}
}

func validPhone(value string) bool {
	if len(value) < 3 || len(value) > 32 {
		return false
	}
	for index, r := range value {
		if r == '+' && index == 0 {
			continue
		}
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func clear(value []byte) {
	for index := range value {
		value[index] = 0
	}
}
