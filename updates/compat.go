package updates

import (
	"context"

	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
)

func LegacyHandler(handle func(context.Context, tl.Dynamic) error) Handler {
	if handle == nil {
		return nil
	}
	return func(ctx context.Context, value *tlpack.Object) error {
		return handle(ctx, LegacyDynamic(value))
	}
}

func LegacyDynamic(value *tlpack.Object) tl.Dynamic {
	if value == nil {
		return tl.Dynamic{}
	}
	name := objectName(value)
	fields := make(map[string]any, value.Plan().Len())
	value.EachField(func(fieldName string, field tlpack.Value) bool {
		fields[fieldName] = legacyValue(field)
		return true
	})
	return tl.Dynamic{Name: name, Fields: fields}
}

func legacyValue(value tlpack.Value) any {
	if nested, ok := value.Object(); ok {
		return LegacyDynamic(nested)
	}
	if list, ok := value.List(); ok {
		items := make([]any, 0, len(list))
		for _, item := range list {
			items = append(items, legacyValue(item))
		}
		return items
	}
	switch value.Kind() {
	case tlpack.KindTrue:
		return true
	case tlpack.KindInt32:
		number, _ := value.Int32()
		return number
	case tlpack.KindInt64:
		number, _ := value.Int64()
		return number
	case tlpack.KindString:
		text, _ := value.String()
		return text
	case tlpack.KindBytes:
		data, _ := value.Bytes()
		return data
	}
	return nil
}
