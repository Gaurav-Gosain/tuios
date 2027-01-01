package config

import (
	"bytes"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestSettingsOptionsGenIsCurrent(t *testing.T) {
	want, err := os.ReadFile("settings_options_gen.go")
	if err != nil {
		t.Fatalf("read settings_options_gen.go: %v: run go generate ./internal/config", err)
	}
	cmd := exec.Command("go", "run", "./gensettings", "-")
	got, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run gensettings: %v\n%s", err, got)
	}
	if !bytes.Equal(got, want) {
		t.Error("settings_options_gen.go is out of date: run go generate ./internal/config")
	}
}

type refSettingsOption struct {
	index int
	opt   Option
	keep  bool
}

func refSettingsOptions(t *testing.T) []refSettingsOption {
	t.Helper()
	st := reflect.TypeFor[Settings]()
	var out []refSettingsOption
	for i := range st.NumField() {
		tag, ok := st.Field(i).Tag.Lookup("opt")
		if !ok {
			continue
		}
		path, flag, _ := strings.Cut(tag, ",")
		opt, found := LookupOption(path)
		if !found {
			t.Fatalf("Settings.%s: opt tag %q names no option", st.Field(i).Name, path)
		}
		want := map[string]reflect.Kind{OptionBool: reflect.Bool, OptionString: reflect.String, OptionInt: reflect.Int}[opt.Type]
		if st.Field(i).Type.Kind() != want {
			t.Fatalf("Settings.%s: option %s is %s, the field is %s", st.Field(i).Name, path, opt.Type, st.Field(i).Type.Kind())
		}
		out = append(out, refSettingsOption{index: i, opt: opt, keep: flag == "keep"})
	}
	return out
}

func refOptionUnset(cfg *UserConfig, o Option) bool {
	field, ok := resolveOptionField(cfg, o.Path)
	if !ok {
		return true
	}
	if field.Kind() == reflect.Pointer {
		return field.IsNil()
	}
	switch field.Kind() {
	case reflect.String:
		return field.String() == ""
	case reflect.Int:
		return field.Int() == 0 && o.Zero == ZeroIsDefault
	}
	return false
}

func applyOptionFieldsReference(cfg *UserConfig, s *Settings, opts []refSettingsOption) {
	v := reflect.ValueOf(s).Elem()
	for _, f := range opts {
		if f.keep && refOptionUnset(cfg, f.opt) {
			continue
		}
		text, _ := GetOptionValue(cfg, f.opt.Path)
		switch f.opt.Type {
		case OptionBool:
			b, err := parseOptionBool(text)
			if err != nil {
				b, _ = parseOptionBool(f.opt.Default)
			}
			v.Field(f.index).SetBool(b)
		case OptionString:
			if len(f.opt.Accepted) > 0 && !f.opt.Color {
				if f.opt.Normalize != nil {
					text = f.opt.Normalize(text)
				}
				if !slices.Contains(f.opt.Accepted, text) {
					text = f.opt.Default
				}
			}
			v.Field(f.index).SetString(text)
		case OptionInt:
			v.Field(f.index).SetInt(int64(f.opt.resolveInt(text)))
		}
	}
}

func flippedSeedSettings(opts []refSettingsOption) Settings {
	s := DefaultSettings()
	v := reflect.ValueOf(&s).Elem()
	for _, f := range opts {
		fv := v.Field(f.index)
		switch f.opt.Type {
		case OptionBool:
			fv.SetBool(!fv.Bool())
		case OptionString:
			fv.SetString("sentinel-seed-value")
		case OptionInt:
			fv.SetInt(424242)
		}
	}
	return s
}

func compareSettings(t *testing.T, label string, got, want Settings) {
	t.Helper()
	if reflect.DeepEqual(got, want) {
		return
	}
	st := reflect.TypeFor[Settings]()
	gv := reflect.ValueOf(got)
	wv := reflect.ValueOf(want)
	for i := range st.NumField() {
		if !reflect.DeepEqual(gv.Field(i).Interface(), wv.Field(i).Interface()) {
			t.Errorf("%s: Settings.%s = %#v, want %#v", label, st.Field(i).Name, gv.Field(i).Interface(), wv.Field(i).Interface())
		}
	}
}

func TestApplyOptionFieldsMatchesSpecs(t *testing.T) {
	opts := refSettingsOptions(t)
	flipped := flippedSeedSettings(opts)

	cases := []struct {
		name string
		cfg  *UserConfig
		seed Settings
	}{
		{"default-on-default", DefaultConfig(), DefaultSettings()},
		{"default-on-flipped", DefaultConfig(), flipped},
		{"empty-on-default", &UserConfig{}, DefaultSettings()},
		{"empty-on-flipped", &UserConfig{}, flipped},
	}
	for _, tc := range cases {
		got := tc.seed
		want := tc.seed
		applyOptionFields(tc.cfg, &got)
		applyOptionFieldsReference(tc.cfg, &want, opts)
		compareSettings(t, tc.name, got, want)
	}

	for _, f := range opts {
		switch f.opt.Type {
		case OptionBool:
			for _, val := range []bool{false, true} {
				cfg := &UserConfig{}
				field, ok := resolveOptionField(cfg, f.opt.Path)
				if !ok {
					t.Fatalf("resolve %s failed", f.opt.Path)
				}
				optionTarget(field).SetBool(val)
				got, want := flipped, flipped
				applyOptionFields(cfg, &got)
				applyOptionFieldsReference(cfg, &want, opts)
				compareSettings(t, f.opt.Path, got, want)
			}
		case OptionString:
			samples := []string{"", "not-a-valid-option-value", "#123456"}
			samples = append(samples, f.opt.Accepted...)
			for _, val := range samples {
				cfg := &UserConfig{}
				field, ok := resolveOptionField(cfg, f.opt.Path)
				if !ok {
					t.Fatalf("resolve %s failed", f.opt.Path)
				}
				optionTarget(field).SetString(val)
				got, want := flipped, flipped
				applyOptionFields(cfg, &got)
				applyOptionFieldsReference(cfg, &want, opts)
				compareSettings(t, f.opt.Path+"="+val, got, want)
			}
		case OptionInt:
			samples := []int{-10, 0, 1, f.opt.Min, f.opt.Max, 999999}
			for _, val := range samples {
				cfg := &UserConfig{}
				field, ok := resolveOptionField(cfg, f.opt.Path)
				if !ok {
					t.Fatalf("resolve %s failed", f.opt.Path)
				}
				optionTarget(field).SetInt(int64(val))
				got, want := flipped, flipped
				applyOptionFields(cfg, &got)
				applyOptionFieldsReference(cfg, &want, opts)
				compareSettings(t, f.opt.Path, got, want)
			}
		}
	}
}
