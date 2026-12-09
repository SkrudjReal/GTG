package client

import (
	"reflect"
	"sync"

	"github.com/i-execute/GTG/internal/tlgen"
	"github.com/i-execute/GTG/tl"
)

var (
	converterLock sync.RWMutex
	converters    = map[reflect.Type]func(tl.Dynamic) (any, bool){}
)

func RegisterConverter(sample any, convert func(tl.Dynamic) (any, bool)) error {
	if sample == nil || convert == nil {
		return ErrRPC
	}
	converterLock.Lock()
	converters[reflect.TypeOf(sample)] = convert
	converterLock.Unlock()
	return nil
}

func As[T any](result *Result) (T, bool) {
	var zero T
	if result == nil {
		return zero, false
	}
	converterLock.RLock()
	convert, ok := converters[reflect.TypeOf(&zero).Elem()]
	converterLock.RUnlock()
	if !ok {
		return zero, false
	}
	value, ok := convert(result.value)
	if !ok {
		return zero, false
	}
	typed, ok := value.(T)
	return typed, ok
}

func init() {
	_ = RegisterConverter(tlgen.ConstructorMessage_7600B9D3{}, func(value tl.Dynamic) (any, bool) {
		return tlgen.ConstructorMessage_7600B9D3FromDynamic(value)
	})
	_ = RegisterConverter(tlgen.ConstructorUser_B1B8CC83{}, func(value tl.Dynamic) (any, bool) {
		return tlgen.ConstructorUser_B1B8CC83FromDynamic(value)
	})
	_ = RegisterConverter(tlgen.ConstructorChat_41CBF256{}, func(value tl.Dynamic) (any, bool) {
		return tlgen.ConstructorChat_41CBF256FromDynamic(value)
	})
	_ = RegisterConverter(tlgen.ConstructorChannel_7AD15240{}, func(value tl.Dynamic) (any, bool) {
		return tlgen.ConstructorChannel_7AD15240FromDynamic(value)
	})
	_ = RegisterConverter(tlgen.ConstructorUpdates_74AE4240{}, func(value tl.Dynamic) (any, bool) {
		return tlgen.ConstructorUpdates_74AE4240FromDynamic(value)
	})
}
