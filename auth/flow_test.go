package auth

import (
	"context"
	"testing"

	"github.com/i-execute/GTG/internal/tlparse"
	"github.com/i-execute/GTG/tlpack"
)

const flowFixtureSchema = `
codeSettings#ad253d78 flags:# allow_flashcall:flags.0?true = CodeSettings;
inputCheckPasswordSRP#d27ff082 srp_id:long A:bytes M1:bytes = InputCheckPasswordSRP;
passwordKdfAlgoUnknown#d45ab096 = PasswordKdfAlgo;
passwordKdfAlgoSHA256SHA256PBKDF2HMACSHA512iter100000SHA256ModPow#3a912d4a g:int p:bytes salt1:bytes salt2:bytes = PasswordKdfAlgo;
account.password#957b50fb flags:# has_password:flags.0?true current_algo:flags.3?PasswordKdfAlgo srp_B:flags.4?bytes srp_id:flags.5?long = account.Password;
auth.sentCode#5e002502 type:SentCodeType = auth.SentCode;
sentCodeTypeApp#3dbb5986 length:int = SentCodeType;
`

func flowRegistry(t *testing.T) *tlpack.Registry {
	t.Helper()
	parsed, err := tlparse.Parse([]byte(flowFixtureSchema))
	if err != nil {
		t.Fatal(err)
	}
	reg, err := tlpack.Compile(parsed)
	if err != nil {
		t.Fatal(err)
	}
	tlpack.Set(reg)
	return reg
}

func flowObject(t *testing.T, name string, fields map[string]any) *tlpack.Object {
	t.Helper()
	reg := flowRegistry(t)
	plan, ok := reg.PlanByName(name)
	if !ok {
		t.Fatalf("missing %s", name)
	}
	obj := tlpack.NewObject(plan)
	for key, value := range fields {
		converted := tlpack.Value{}
		switch value := value.(type) {
		case *tlpack.Object:
			converted = tlpack.VObject(value)
		case int32:
			converted = tlpack.VInt32(value)
		case int64:
			converted = tlpack.VInt64(value)
		case string:
			converted = tlpack.VString(value)
		case []byte:
			converted = tlpack.VBytes(value)
		case bool:
			if value {
				converted = tlpack.VTrue()
			}
		default:
			t.Fatalf("unsupported fixture value %T", value)
		}
		if !obj.Set(key, converted) {
			t.Fatalf("%s: set %s failed", name, key)
		}
	}
	return obj
}

type flowRequest struct {
	name   string
	fields map[string]tlpack.Value
}

type flowCaller struct {
	requests []flowRequest
	result   *tlpack.Object
}

func (x *flowCaller) CallObject(ctx context.Context, name string, fields map[string]tlpack.Value) (*tlpack.Object, error) {
	x.requests = append(x.requests, flowRequest{name: name, fields: fields})
	return x.result, nil
}

func TestFlowBuildsPhoneRequests(t *testing.T) {
	caller := &flowCaller{result: flowObject(t, "auth.sentCode", map[string]any{
		"type": flowObject(t, "sentCodeTypeApp", map[string]any{"length": int32(5)}),
	})}
	flow, err := NewFlow(caller, 123, []byte("api-hash"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := flow.SendCode(context.Background(), "+123456789"); err != nil {
		t.Fatal(err)
	}
	request := caller.requests[0]
	if request.name != "auth.sendCode" {
		t.Fatal("send code request mismatch")
	}
	if value, ok := request.fields["api_id"]; !ok {
		t.Fatal("api_id missing")
	} else if number, ok := value.Int32(); !ok || number != 123 {
		t.Fatal("api_id mismatch")
	}
	if value, ok := request.fields["settings"]; !ok {
		t.Fatal("settings missing")
	} else if settings, ok := value.Object(); !ok || settings.Plan().Name != "codeSettings" {
		t.Fatal("settings mismatch")
	}
	if _, err := flow.SignIn(context.Background(), "+123456789", "hash", []byte("12345")); err != nil {
		t.Fatal(err)
	}
	request = caller.requests[1]
	if request.name != "auth.signIn" {
		t.Fatal("sign in request mismatch")
	}
	if value, ok := request.fields["phone_code"]; !ok {
		t.Fatal("phone_code missing")
	} else if text, ok := value.String(); !ok || text != "12345" {
		t.Fatal("phone_code mismatch")
	}
	if _, ok := request.fields["phone_code_hash"]; !ok {
		t.Fatal("phone_code_hash missing")
	}
	flow.Close()
	if _, err := flow.SendCode(context.Background(), "+123456789"); err != ErrFlow {
		t.Fatal("closed flow accepted request")
	}
}

func TestFlowPasswordRejectsUnsupportedParameters(t *testing.T) {
	caller := &flowCaller{result: flowObject(t, "account.password", map[string]any{
		"has_password": true,
		"current_algo": flowObject(t, "passwordKdfAlgoUnknown", nil),
		"srp_B":        []byte{1},
		"srp_id":       int64(3),
	})}
	flow, err := NewFlow(caller, 123, []byte("api-hash"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := flow.CheckPassword(context.Background(), []byte("password")); err != ErrFlow {
		t.Fatalf("unexpected error %v", err)
	}
	if len(caller.requests) != 1 || caller.requests[0].name != "account.getPassword" {
		t.Fatal("password request mismatch")
	}
}

func TestValidPhone(t *testing.T) {
	for _, value := range []string{"+123", "123456789"} {
		if !validPhone(value) {
			t.Fatalf("valid phone rejected: %q", value)
		}
	}
	for _, value := range []string{"12", "+", "+12a", "1 23"} {
		if validPhone(value) {
			t.Fatalf("invalid phone accepted: %q", value)
		}
	}
}
