package config

import (
	"path/filepath"
	"reflect"
	"testing"
)

// TestEveryHostFieldSurvivesAWrite: tuios hosts add rewrites a whole
// [hosts.NAME] table from a HostConfig. A field the writer does not know is
// dropped without a word, and for the link policy fields that silently
// widens what a linked machine may do. Each field is set, written and read
// back, so a new field fails here until renderHostBlock writes it.
func TestEveryHostFieldSurvivesAWrite(t *testing.T) {
	valid := map[string]any{
		"Allow":        []string{"list", "files"},
		"HostedGrace":  "10m",
		"FilesMinFree": "5GiB",
		"FilesRoots":   []string{"~/share"},
		"Pair":         "ABCDEFGHIJKLMNOPQRSTUVWXYZ",
	}
	var h HostConfig
	v := reflect.ValueOf(&h).Elem()
	for i := range v.NumField() {
		name := v.Type().Field(i).Name
		f := v.Field(i)
		if x, ok := valid[name]; ok {
			f.Set(reflect.ValueOf(x))
			continue
		}
		switch f.Kind() {
		case reflect.String:
			f.SetString("value-" + name)
		case reflect.Int:
			f.SetInt(int64(i + 1))
		case reflect.Bool:
			f.SetBool(true)
		case reflect.Slice:
			f.Set(reflect.ValueOf([]string{"value-" + name}))
		case reflect.Pointer:
			p := reflect.New(f.Type().Elem())
			switch p.Elem().Kind() {
			case reflect.Bool:
				p.Elem().SetBool(true)
			case reflect.Int64:
				p.Elem().SetInt(int64(i + 1))
			default:
				t.Fatalf("field %s points at a %s, which this test does not fill", name, p.Elem().Kind())
			}
			f.Set(p)
		default:
			t.Fatalf("field %s has kind %s, which this test does not fill", name, f.Kind())
		}
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	if _, err := SetHostInFile(path, "build", h); err != nil {
		t.Fatal(err)
	}
	hosts, err := HostsInFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := hosts["build"]
	gv := reflect.ValueOf(got)
	for i := range v.NumField() {
		if !reflect.DeepEqual(gv.Field(i).Interface(), v.Field(i).Interface()) {
			t.Errorf("ASSERTION: %s is %#v after a write, want %#v", v.Type().Field(i).Name, gv.Field(i).Interface(), v.Field(i).Interface())
		}
	}
}
