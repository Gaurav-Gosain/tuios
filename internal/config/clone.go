package config

import "reflect"

// Clone returns a copy of cfg that shares no map, slice or pointer of its
// exported fields with cfg. Sessions of one process each keep their own copy,
// because a session writes to its configuration.
func (cfg *UserConfig) Clone() *UserConfig {
	if cfg == nil {
		return nil
	}
	next := *cfg
	separate(reflect.ValueOf(&next).Elem())
	return &next
}

func separate(v reflect.Value) {
	if !v.CanSet() {
		return
	}
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			separate(v.Field(i))
		}
	case reflect.Array:
		for i := range v.Len() {
			separate(v.Index(i))
		}
	case reflect.Pointer:
		if !v.IsNil() {
			v.Set(separated(v.Elem()).Addr())
		}
	case reflect.Interface:
		if !v.IsNil() {
			v.Set(separated(v.Elem()))
		}
	case reflect.Slice:
		if !v.IsNil() {
			next := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
			reflect.Copy(next, v)
			for i := range next.Len() {
				separate(next.Index(i))
			}
			v.Set(next)
		}
	case reflect.Map:
		if !v.IsNil() {
			next := reflect.MakeMapWithSize(v.Type(), v.Len())
			for it := v.MapRange(); it.Next(); {
				next.SetMapIndex(it.Key(), separated(it.Value()))
			}
			v.Set(next)
		}
	}
}

func separated(v reflect.Value) reflect.Value {
	next := reflect.New(v.Type()).Elem()
	next.Set(v)
	separate(next)
	return next
}
