package tlpack

import (
	"strings"

	"github.com/i-execute/GTG/tl"
)

// ResultType resolves generic query wrappers to the nested method's result.
// It rejects missing queries, constructors used as methods and cyclic objects.
func (o *Object) ResultType() (string, error) { return o.resultType(0) }

func (o *Object) resultType(depth int) (string, error) {
	if depth >= 64 {
		return "", ErrLimit
	}
	if o == nil || o.plan == nil || !o.plan.Function {
		return "", ErrCodec
	}
	result := o.plan.Result
	bindings := make(map[string]string)
	for i, op := range o.plan.ops {
		if !strings.HasPrefix(op.typeExpr, "!") || tl.BindResult(o.plan.Result, op.typeExpr[1:], "*") == o.plan.Result {
			continue
		}
		query, ok := o.values[i].Object()
		if !ok {
			return "", ErrCodec
		}
		binding, err := query.resultType(depth + 1)
		if err != nil {
			return "", err
		}
		if prior, exists := bindings[op.typeExpr]; exists && prior != binding {
			return "", ErrCodec
		}
		bindings[op.typeExpr] = binding
		result = tl.BindResult(result, op.typeExpr[1:], binding)
	}
	return result, nil
}
