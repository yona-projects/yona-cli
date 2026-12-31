package api

import (
	"encoding/json"
	"reflect"
	"strings"
)

// Raw는 서버가 준 JSON 객체의 원문이다. `--json`으로 보일 수 있는 구조체에 넣는다. Go의 문자열이나 숫자에는 null이 없어, 구조체만 가지고
// 다시 만들면 서버가 준 null이 빈 값으로 바뀐다. [decode]가 채우고 [Answer]가 읽는다.
type Raw struct{ object map[string]json.RawMessage }

var rawType = reflect.TypeOf(Raw{})

// keepRaw는 data를 읽어 채운 v와 그 안의 구조체에 원문을 붙인다. 모양이 맞지 않는 곳은 지나간다.
func keepRaw(v reflect.Value, data json.RawMessage) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			keepRaw(v.Elem(), data)
		}
	case reflect.Slice:
		var items []json.RawMessage
		if v.Type().Elem().Kind() == reflect.Uint8 || json.Unmarshal(data, &items) != nil {
			return
		}
		for i := range min(v.Len(), len(items)) {
			keepRaw(v.Index(i), items[i])
		}
	case reflect.Struct:
		var object map[string]json.RawMessage
		if json.Unmarshal(data, &object) != nil {
			return
		}
		for i := range v.NumField() {
			field := v.Type().Field(i)
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			switch {
			case field.Type == rawType && v.Field(i).CanSet():
				v.Field(i).Set(reflect.ValueOf(Raw{object}))
			case field.Anonymous && name == "":
				keepRaw(v.Field(i), data)
			case object[name] != nil:
				keepRaw(v.Field(i), object[name])
			}
		}
	}
}

// Answer는 v를 JSON으로 보일 값으로 바꾼다. 서버의 원문이 있는 항목은 원문 그대로이고, CLI가 더한 항목은 구조체의 값이다.
func Answer(v interface{}) (interface{}, error) { return answer(reflect.ValueOf(v)) }

func answer(v reflect.Value) (interface{}, error) {
	for v.Kind() == reflect.Pointer && !v.IsNil() {
		v = v.Elem()
	}
	switch {
	case v.Kind() == reflect.Slice && v.Type().Elem().Kind() != reflect.Uint8 && !v.IsNil():
		out := make([]interface{}, v.Len())
		for i := range out {
			item, err := answer(v.Index(i))
			if err != nil {
				return nil, err
			}
			out[i] = item
		}
		return out, nil
	case v.Kind() == reflect.Map && v.Type().Key().Kind() == reflect.String:
		out := map[string]interface{}{}
		for _, key := range v.MapKeys() {
			item, err := answer(v.MapIndex(key))
			if err != nil {
				return nil, err
			}
			out[key.String()] = item
		}
		return out, nil
	case !v.IsValid():
		return nil, nil
	}
	data, err := json.Marshal(v.Interface())
	if err != nil {
		return nil, err
	}
	var out interface{}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	if object, ok := out.(map[string]interface{}); ok && v.Kind() == reflect.Struct {
		return object, overlay(object, v)
	}
	return out, nil
}

// overlay는 v와 v에 포함된 구조체의 원문을 object에 덮는다. 원문에 없는 항목은 그 안을 본다. Raw는 구조체의 첫 항목이다.
func overlay(object map[string]interface{}, v reflect.Value) error {
	given := map[string]json.RawMessage{}
	for i := range v.NumField() {
		field := v.Type().Field(i)
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		switch {
		case field.Type == rawType:
			raw, _ := v.Field(i).Interface().(Raw)
			for key, value := range raw.object {
				object[key], given[key] = value, value
			}
		case field.Anonymous && name == "":
			if err := overlay(object, v.Field(i)); err != nil {
				return err
			}
		case name != "" && name != "-" && field.IsExported() && given[name] == nil && object[name] != nil:
			item, err := answer(v.Field(i))
			if err != nil {
				return err
			}
			object[name] = item
		}
	}
	return nil
}
