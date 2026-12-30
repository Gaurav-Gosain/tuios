package config

import (
	"reflect"
	"testing"
)

// TestCloneSharesNothing fills every field of a configuration, clones it, and
// looks for a map, slice or pointer that both hold.
func TestCloneSharesNothing(t *testing.T) {
	cfg := &UserConfig{}
	seen := 0
	fill(reflect.ValueOf(cfg).Elem(), 0)
	next := cfg.Clone()
	if !reflect.DeepEqual(cfg, next) {
		t.Fatal("the clone differs from the configuration")
	}
	walkShared(t, "cfg", reflect.ValueOf(cfg).Elem(), reflect.ValueOf(next).Elem(), &seen)
	if seen < 50 {
		t.Fatalf("vacuous: looked at %d references", seen)
	}
	if (*UserConfig)(nil).Clone() != nil {
		t.Error("the clone of nil is not nil")
	}
}

func fill(v reflect.Value, depth int) {
	if !v.CanSet() || depth > 12 {
		return
	}
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			fill(v.Field(i), depth+1)
		}
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem(), depth+1)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(v.Index(0), depth+1)
	case reflect.Map:
		key, value := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fill(key, depth+1)
		fill(value, depth+1)
		v.Set(reflect.MakeMap(v.Type()))
		v.SetMapIndex(key, value)
	case reflect.String:
		v.SetString("x")
	case reflect.Interface:
		if v.NumMethod() == 0 {
			v.Set(reflect.ValueOf([]string{"x"}))
		}
	}
}

func walkShared(t *testing.T, path string, a, b reflect.Value, seen *int) {
	t.Helper()
	switch a.Kind() {
	case reflect.Struct:
		for i := range a.NumField() {
			if f := a.Type().Field(i); f.IsExported() {
				walkShared(t, path+"."+f.Name, a.Field(i), b.Field(i), seen)
			}
		}
	case reflect.Pointer, reflect.Slice, reflect.Map:
		if a.IsNil() {
			return
		}
		*seen++
		if a.Pointer() == b.Pointer() {
			t.Errorf("%s is shared", path)
			return
		}
		switch a.Kind() {
		case reflect.Pointer:
			walkShared(t, path, a.Elem(), b.Elem(), seen)
		case reflect.Slice:
			for i := range a.Len() {
				walkShared(t, path+"[]", a.Index(i), b.Index(i), seen)
			}
		case reflect.Map:
			for _, k := range a.MapKeys() {
				walkShared(t, path+"{}", a.MapIndex(k), b.MapIndex(k), seen)
			}
		}
	case reflect.Interface:
		if !a.IsNil() {
			walkShared(t, path, a.Elem(), b.Elem(), seen)
		}
	}
}
