package util

import "reflect"

// Unmasked returns a copy of v in which every MaskedString marshals to its real
// value, for writing secrets to somewhere they are meant to be, such as a
// configuration file. v itself is not changed and still marshals masked.
//
// Only marshaling through MarshalText, as encoding/json and yaml do, is
// affected: the copy is still masked when printed with fmt. Anything that
// marshals the copy will contain the secrets, including a structured logger, so
// pass it straight to an encoder and do not keep it.
//
// The pointers, slices, maps, arrays, interfaces and exported struct fields
// leading to a MaskedString are copied; everything else is shared with v. A
// MaskedString reachable only through an unexported field, or an embedded
// pointer to an unexported type, stays masked. SaveStructToFile does this
// itself.
//
// Example:
//
//	data, err := json.Marshal(util.Unmasked(config))
func Unmasked[T any](v T) T {
	out, _ := unmask(v)
	return out
}

// unmask implements Unmasked, also reporting whether v holds a non-empty secret.
func unmask[T any](v T) (T, bool) {
	src := reflect.ValueOf(&v).Elem()
	// An empty MaskedString may still marshal as a mask, so it is revealed like
	// any other, though there is no secret in it to protect.
	if !holds(src, anyString, map[visit]bool{}) {
		return v, false
	}

	var out T
	reflect.ValueOf(&out).Elem().Set(unmaskValue(src, map[visit]reflect.Value{}))
	return out, holds(src, nonEmpty, map[visit]bool{})
}

func anyString(string) bool { return true }

func nonEmpty(s string) bool { return s != "" }

var maskedStringType = reflect.TypeFor[MaskedString]()

// visit identifies a pointer, slice or map that has already been walked, so
// that cyclic values are handled.
type visit struct {
	addr   uintptr
	typ    reflect.Type
	length int
}

func visitOf(v reflect.Value) visit {
	key := visit{addr: v.Pointer(), typ: v.Type()}
	if v.Kind() == reflect.Slice {
		key.length = v.Len()
	}
	return key
}

// walkable reports whether a struct field is one that unmaskValue can replace,
// or, for an embedded struct, look inside.
func walkable(f reflect.StructField) bool {
	return f.IsExported() || (f.Anonymous && f.Type.Kind() == reflect.Struct)
}

// holds reports whether a MaskedString with a value satisfying match is
// reachable from v.
func holds(v reflect.Value, match func(string) bool, seen map[visit]bool) bool {
	if v.Type() == maskedStringType {
		return match(v.Field(0).String())
	}

	switch v.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map:
		if v.IsNil() || seen[visitOf(v)] {
			return false
		}
		seen[visitOf(v)] = true
	}

	switch v.Kind() {
	case reflect.Pointer:
		return holds(v.Elem(), match, seen)
	case reflect.Interface:
		return !v.IsNil() && holds(v.Elem(), match, seen)
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			if holds(v.Index(i), match, seen) {
				return true
			}
		}
	case reflect.Map:
		for iter := v.MapRange(); iter.Next(); {
			if holds(iter.Key(), match, seen) || holds(iter.Value(), match, seen) {
				return true
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if walkable(v.Type().Field(i)) && holds(v.Field(i), match, seen) {
				return true
			}
		}
	}

	return false
}

// unmaskValue returns v, or a copy of it if it leads to a MaskedString. done maps what
// has already been copied to its copy.
func unmaskValue(v reflect.Value, done map[visit]reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map:
		if v.IsNil() {
			return v
		}
		if c, ok := done[visitOf(v)]; ok {
			return c
		}
	}

	if !holds(v, anyString, map[visit]bool{}) {
		return v
	}

	// A settable shallow copy of v, for the kinds that are changed in place.
	out := reflect.New(v.Type()).Elem()
	out.Set(v)

	if v.Type() == maskedStringType {
		out.Addr().Interface().(*MaskedString).reveal = true
		return out
	}

	switch v.Kind() {
	case reflect.Pointer:
		p := reflect.New(v.Type().Elem())
		out.Set(p)
		done[visitOf(v)] = out
		p.Elem().Set(v.Elem())
		p.Elem().Set(unmaskValue(v.Elem(), done))
	case reflect.Interface:
		out.Set(unmaskValue(v.Elem(), done))
	case reflect.Slice:
		out.Set(reflect.MakeSlice(v.Type(), v.Len(), v.Len()))
		done[visitOf(v)] = out
		for i := range v.Len() {
			out.Index(i).Set(unmaskValue(v.Index(i), done))
		}
	case reflect.Array:
		for i := range v.Len() {
			out.Index(i).Set(unmaskValue(v.Index(i), done))
		}
	case reflect.Map:
		out.Set(reflect.MakeMapWithSize(v.Type(), v.Len()))
		done[visitOf(v)] = out
		for iter := v.MapRange(); iter.Next(); {
			out.SetMapIndex(unmaskValue(iter.Key(), done), unmaskValue(iter.Value(), done))
		}
	case reflect.Struct:
		unmaskFields(out, done)
	}

	return out
}

// unmaskFields unmasks the fields of the settable struct v in place.
func unmaskFields(v reflect.Value, done map[visit]reflect.Value) {
	for i := range v.NumField() {
		f := v.Type().Field(i)
		switch {
		case f.IsExported():
			v.Field(i).Set(unmaskValue(v.Field(i), done))
		case walkable(f):
			// An embedded unexported struct cannot be set as a whole, but its
			// exported fields can.
			unmaskFields(v.Field(i), done)
		}
	}
}
