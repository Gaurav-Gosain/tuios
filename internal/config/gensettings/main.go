// Command gensettings writes settings_options_gen.go from the opt tags on
// config.Settings and the option registry.
package main

import (
	"bytes"
	"fmt"
	"go/format"
	"os"
	"reflect"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

type enumEntry struct {
	def      string
	accepted string
	keep     bool
}

type intEntry struct {
	def, lo, hi int
	zero        config.ZeroRule
}

func resolveGoPath(root reflect.Type, path string) (string, reflect.Type, error) {
	cur := root
	var parts []string
	for seg := range strings.SplitSeq(path, ".") {
		if cur.Kind() != reflect.Struct {
			return "", nil, errfmt.Errorf("%s: segment %q on non-struct %s", path, seg, cur)
		}
		found := false
		for i := range cur.NumField() {
			f := cur.Field(i)
			name, _, _ := strings.Cut(f.Tag.Get("toml"), ",")
			if name == seg {
				parts = append(parts, f.Name)
				cur = f.Type
				found = true
				break
			}
		}
		if !found {
			return "", nil, errfmt.Errorf("%s: no toml field %q on %s", path, seg, cur)
		}
	}
	return "cfg." + strings.Join(parts, "."), cur, nil
}

func zeroRuleName(z config.ZeroRule) string {
	if z == config.ZeroIsDefault {
		return "ZeroIsDefault"
	}
	return "ZeroIsValue"
}

func generate() ([]byte, error) {
	st := reflect.TypeFor[config.Settings]()
	ut := reflect.TypeFor[config.UserConfig]()

	var enums []enumEntry
	var ints []intEntry
	var stmts []string

	for i := range st.NumField() {
		sf := st.Field(i)
		tag, ok := sf.Tag.Lookup("opt")
		if !ok {
			continue
		}
		path, flag, _ := strings.Cut(tag, ",")
		keep := flag == "keep"
		opt, found := config.LookupOption(path)
		if !found {
			return nil, errfmt.Errorf("field Settings.%s: opt tag %q names no option", sf.Name, path)
		}
		if opt.Auto {
			return nil, errfmt.Errorf("field Settings.%s: auto option %q is not supported by gensettings", sf.Name, path)
		}
		if opt.Normalize != nil {
			return nil, errfmt.Errorf("field Settings.%s: normalized option %q is not supported by gensettings", sf.Name, path)
		}
		srcExpr, srcType, err := resolveGoPath(ut, path)
		if err != nil {
			return nil, errfmt.Errorf("field Settings.%s: %w", sf.Name, err)
		}
		dst := "s." + sf.Name
		isPtr := srcType.Kind() == reflect.Pointer

		switch opt.Type {
		case config.OptionBool:
			if sf.Type.Kind() != reflect.Bool {
				return nil, errfmt.Errorf("field Settings.%s: option %s is bool, field is %s", sf.Name, path, sf.Type.Kind())
			}
			defVal := opt.Default == "true"
			if isPtr {
				if keep {
					stmts = append(stmts, fmt.Sprintf("if p := %s; p != nil { %s = *p }", srcExpr, dst))
				} else {
					stmts = append(stmts, fmt.Sprintf("if p := %s; p != nil { %s = *p } else { %s = %t }", srcExpr, dst, dst, defVal))
				}
			} else {
				stmts = append(stmts, fmt.Sprintf("%s = %s", dst, srcExpr))
			}

		case config.OptionString:
			if sf.Type.Kind() != reflect.String {
				return nil, errfmt.Errorf("field Settings.%s: option %s is string, field is %s", sf.Name, path, sf.Type.Kind())
			}
			hasEnum := len(opt.Accepted) > 0 && !opt.Color
			if hasEnum {
				for _, a := range opt.Accepted {
					if strings.IndexByte(a, 0) >= 0 {
						return nil, errfmt.Errorf("field Settings.%s: accepted value %q contains NUL", sf.Name, a)
					}
				}
				idx := len(enums)
				enums = append(enums, enumEntry{
					def:      opt.Default,
					accepted: strings.Join(opt.Accepted, "\x00"),
					keep:     keep,
				})
				if isPtr {
					if keep {
						stmts = append(stmts, fmt.Sprintf("if p := %s; p != nil { applyOptEnum(&%s, *p, &optEnumSpecs[%d]) }", srcExpr, dst, idx))
					} else {
						stmts = append(stmts, fmt.Sprintf("if p := %s; p != nil { applyOptEnum(&%s, *p, &optEnumSpecs[%d]) } else { %s = %q }", srcExpr, dst, idx, dst, opt.Default))
					}
				} else {
					stmts = append(stmts, fmt.Sprintf("applyOptEnum(&%s, %s, &optEnumSpecs[%d])", dst, srcExpr, idx))
				}
			} else if isPtr {
				if keep {
					stmts = append(stmts, fmt.Sprintf("if p := %s; p != nil { %s = *p }", srcExpr, dst))
				} else {
					stmts = append(stmts, fmt.Sprintf("if p := %s; p != nil { %s = *p } else { %s = %q }", srcExpr, dst, dst, opt.Default))
				}
			} else if keep {
				stmts = append(stmts, fmt.Sprintf("if v := %s; v != \"\" { %s = v }", srcExpr, dst))
			} else {
				stmts = append(stmts, fmt.Sprintf("%s = %s", dst, srcExpr))
			}

		case config.OptionInt:
			if sf.Type.Kind() != reflect.Int {
				return nil, errfmt.Errorf("field Settings.%s: option %s is int, field is %s", sf.Name, path, sf.Type.Kind())
			}
			defVal, _ := strconv.Atoi(opt.Default)
			idx := len(ints)
			ints = append(ints, intEntry{
				def:  defVal,
				lo:   opt.Min,
				hi:   opt.Max,
				zero: opt.Zero,
			})
			if isPtr {
				if keep {
					stmts = append(stmts, fmt.Sprintf("if p := %s; p != nil { applyOptInt(&%s, *p, &optIntSpecs[%d]) }", srcExpr, dst, idx))
				} else {
					stmts = append(stmts, fmt.Sprintf("if p := %s; p != nil { applyOptInt(&%s, *p, &optIntSpecs[%d]) } else { applyOptInt(&%s, %d, &optIntSpecs[%d]) }", srcExpr, dst, idx, dst, defVal, idx))
				}
			} else if keep && opt.Zero == config.ZeroIsDefault {
				stmts = append(stmts, fmt.Sprintf("if v := %s; v != 0 { applyOptInt(&%s, v, &optIntSpecs[%d]) }", srcExpr, dst, idx))
			} else {
				stmts = append(stmts, fmt.Sprintf("applyOptInt(&%s, %s, &optIntSpecs[%d])", dst, srcExpr, idx))
			}

		default:
			return nil, errfmt.Errorf("field Settings.%s: unsupported option type %q", sf.Name, opt.Type)
		}
	}

	var buf bytes.Buffer
	buf.WriteString("// Code generated by go generate ./internal/config; DO NOT EDIT.\n\n")
	buf.WriteString("package config\n\n")

	buf.WriteString("var optEnumSpecs = [...]optEnumSpec{\n")
	for _, e := range enums {
		fmt.Fprintf(&buf, "\t{def: %q, accepted: %q, keep: %t},\n", e.def, e.accepted, e.keep)
	}
	buf.WriteString("}\n\n")

	buf.WriteString("var optIntSpecs = [...]optIntSpec{\n")
	for _, e := range ints {
		fmt.Fprintf(&buf, "\t{def: %d, lo: %d, hi: %d, zero: %s},\n", e.def, e.lo, e.hi, zeroRuleName(e.zero))
	}
	buf.WriteString("}\n\n")

	buf.WriteString("func applyOptionFields(cfg *UserConfig, s *Settings) {\n")
	buf.WriteString("\tif cfg == nil {\n\t\treturn\n\t}\n")
	for _, stmt := range stmts {
		buf.WriteByte('\t')
		buf.WriteString(stmt)
		buf.WriteByte('\n')
	}
	buf.WriteString("}\n")

	return format.Source(buf.Bytes())
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: gensettings FILE")
		os.Exit(2)
	}
	out, err := generate()
	if err != nil {
		fmt.Fprintf(os.Stderr, "gensettings: %v\n", err)
		os.Exit(1)
	}
	if os.Args[1] == "-" {
		if _, err := os.Stdout.Write(out); err != nil {
			fmt.Fprintf(os.Stderr, "gensettings: %v\n", err)
			os.Exit(1)
		}
		return
	}
	if err := os.WriteFile(os.Args[1], out, 0o644); err != nil { //nolint:gosec // generated source file
		fmt.Fprintf(os.Stderr, "gensettings: %v\n", err)
		os.Exit(1)
	}
}
