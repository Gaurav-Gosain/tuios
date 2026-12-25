package testutil

import (
	"reflect"
	"unsafe"
)

// EachFieldSet calls visit once for each bool, number, string and pointer
// field of the struct T, fields of nested structs included. Each call gets a
// new zero T in which only that field is set, and the name of the field.
func EachFieldSet[T any](visit func(name string, v *T)) {
	typ := reflect.TypeFor[T]()
	eachField(typ, typ.Name(), nil, func(name string, index []int) {
		v := new(T)
		f := reflect.ValueOf(v).Elem().FieldByIndex(index)
		setField(reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem())
		visit(name, v)
	})
}

func eachField(typ reflect.Type, name string, index []int, visit func(string, []int)) {
	for i := range typ.NumField() {
		f := typ.Field(i)
		at := append(index[:len(index):len(index)], i)
		switch f.Type.Kind() {
		case reflect.Struct:
			if pkg := f.Type.PkgPath(); pkg != "sync" && pkg != "sync/atomic" {
				eachField(f.Type, name+"."+f.Name, at, visit)
			}
		case reflect.Bool, reflect.Int, reflect.Int8, reflect.Uint8, reflect.String, reflect.Pointer:
			visit(name+"."+f.Name, at)
		}
	}
}

func setField(v reflect.Value) {
	switch v.Kind() {
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8:
		v.SetInt(1)
	case reflect.Uint8:
		v.SetUint(1)
	case reflect.String:
		v.SetString("x")
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
	}
}
