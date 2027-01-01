package apischema

import "reflect"

// Filled gives the contract's word for an empty list: [] where Go holds a nil
// slice, which encoding/json would write as null, and {} for a nil map. v
// itself is not changed.
// Raw bytes, and fields left out when empty, stay as they are.
func Filled(v any) any {
	r := reflect.ValueOf(v)
	if !r.IsValid() {
		return v
	}
	if out, changed := filled(r, 0); changed {
		return out.Interface()
	}
	return v
}

func filled(v reflect.Value, depth int) (reflect.Value, bool) {
	if depth > 32 {
		return v, false
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return v, false
		}
		in, changed := filled(v.Elem(), depth+1)
		if !changed {
			return v, false
		}
		if v.Kind() == reflect.Interface {
			return in, true
		}
		out := reflect.New(v.Type().Elem())
		out.Elem().Set(in)
		return out, true
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return v, false
		}
		if v.IsNil() {
			return reflect.MakeSlice(v.Type(), 0, 0), true
		}
		var out reflect.Value
		for i := range v.Len() {
			x, changed := filled(v.Index(i), depth+1)
			if !changed {
				continue
			}
			if !out.IsValid() {
				out = reflect.MakeSlice(v.Type(), v.Len(), v.Len())
				reflect.Copy(out, v)
			}
			out.Index(i).Set(x)
		}
		return out, out.IsValid()
	case reflect.Map:
		if v.IsNil() {
			return reflect.MakeMap(v.Type()), true
		}
		var out reflect.Value
		for _, k := range v.MapKeys() {
			x, changed := filled(v.MapIndex(k), depth+1)
			if !changed {
				continue
			}
			if !out.IsValid() {
				out = reflect.MakeMapWithSize(v.Type(), v.Len())
				for _, k := range v.MapKeys() {
					out.SetMapIndex(k, v.MapIndex(k))
				}
			}
			out.SetMapIndex(k, x)
		}
		return out, out.IsValid()
	case reflect.Struct:
		var out reflect.Value
		// The fields of an embedded struct are set in place: the struct itself
		// may be unexported while its fields are not.
		var walk func(reflect.Value, []int)
		walk = func(part reflect.Value, at []int) {
			for i := range part.NumField() {
				f, here := part.Type().Field(i), append(at[:len(at):len(at)], i)
				if f.Anonymous && f.Type.Kind() == reflect.Struct {
					walk(part.Field(i), here)
					continue
				}
				if !f.IsExported() {
					continue
				}
				x, changed := filled(part.Field(i), depth+1)
				if !changed {
					continue
				}
				if !out.IsValid() {
					out = reflect.New(v.Type()).Elem()
					out.Set(v)
				}
				out.FieldByIndex(here).Set(x)
			}
		}
		walk(v, nil)
		return out, out.IsValid()
	}
	return v, false
}
