package bridge

import (
	"encoding/json"
	"fmt"
	"reflect"
)

var errorType = reflect.TypeOf((*error)(nil)).Elem()

// dispatch calls an exported method of target by name, with arguments in
// JSON, the way Wails calls a bound method for the page.
func dispatch(target any, method string, args []json.RawMessage) (result any, err error) {
	m := reflect.ValueOf(target).MethodByName(method)
	if method == "" || !m.IsValid() {
		return nil, fmt.Errorf("the app has no %s", method)
	}
	t := m.Type()
	if t.IsVariadic() || len(args) != t.NumIn() {
		return nil, fmt.Errorf("%s takes %d arguments, not %d", method, t.NumIn(), len(args))
	}
	in := make([]reflect.Value, len(args))
	for i, raw := range args {
		v := reflect.New(t.In(i))
		if err := json.Unmarshal(raw, v.Interface()); err != nil {
			return nil, fmt.Errorf("%s, argument %d: %w", method, i+1, err)
		}
		in[i] = v.Elem()
	}
	defer func() {
		if p := recover(); p != nil {
			result, err = nil, fmt.Errorf("%s failed: %v", method, p)
		}
	}()
	out := m.Call(in)
	switch {
	case len(out) == 0:
		return nil, nil
	case len(out) == 1 && t.Out(0) == errorType:
		return nil, errorOf(out[0])
	case len(out) == 1:
		return out[0].Interface(), nil
	case len(out) == 2 && t.Out(1) == errorType:
		return out[0].Interface(), errorOf(out[1])
	}
	return nil, fmt.Errorf("%s answers in a way a window cannot take", method)
}

func errorOf(v reflect.Value) error {
	if v.IsNil() {
		return nil
	}
	return v.Interface().(error)
}
