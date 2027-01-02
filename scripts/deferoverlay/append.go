package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const slicexPath = `"github.com/Gaurav-Gosain/tuios/internal/slicex"`
const slicexImport = "; import " + slicexPath

type pkgAppendInfo struct {
	structs      map[string]bool
	structFields map[string]map[string]string
	structMaps   map[string]map[string]string
	fieldStruct  map[string]map[string]string
	counts       map[string]int
}

func allowAppendPackage(rel string) bool {
	dir := filepath.ToSlash(filepath.Dir(rel))
	if dir == "cmd/tuios" || strings.HasPrefix(dir, "pkg/") {
		return true
	}
	if !strings.HasPrefix(dir, "internal/") {
		return false
	}
	switch dir {
	case "internal/slicex", "internal/input", "internal/terminal", "internal/termio",
		"internal/cellconv", "internal/keyenc", "internal/fnv", "internal/dockengine",
		"internal/lint", "internal/perf", "internal/fuzz":
		return false
	}
	if strings.HasPrefix(dir, "internal/lint/") || strings.HasPrefix(dir, "internal/fuzz/") {
		return false
	}
	return true
}

func baseStructIdent(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			return id.Name
		}
	}
	return ""
}

func collectPkgAppendInfo(root, dir string, cache map[string]*pkgAppendInfo) *pkgAppendInfo {
	if info, ok := cache[dir]; ok {
		return info
	}
	info := &pkgAppendInfo{
		structs:      make(map[string]bool),
		structFields: make(map[string]map[string]string),
		structMaps:   make(map[string]map[string]string),
		fieldStruct:  make(map[string]map[string]string),
		counts:       make(map[string]int),
	}
	entries, err := os.ReadDir(filepath.Join(root, dir))
	if err != nil {
		cache[dir] = info
		return info
	}
	fset := token.NewFileSet()
	var parsed []*ast.File
	var structDefs []*ast.TypeSpec
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(root, dir, name), nil, parser.SkipObjectResolution)
		if err != nil || ast.IsGenerated(f) {
			continue
		}
		parsed = append(parsed, f)
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, spec := range gd.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok || ts.TypeParams != nil {
					continue
				}
				if _, isStruct := ts.Type.(*ast.StructType); isStruct {
					info.structs[ts.Name.Name] = true
					structDefs = append(structDefs, ts)
				}
			}
		}
	}
	for _, ts := range structDefs {
		st := ts.Type.(*ast.StructType)
		if st.Fields == nil {
			continue
		}
		sName := ts.Name.Name
		for _, fld := range st.Fields.List {
			k := sliceElemKind(fld.Type, info.structs)
			mk := mapValueSliceKind(fld.Type, info.structs)
			sub := baseStructIdent(fld.Type)
			if !info.structs[sub] {
				sub = ""
			}
			for _, id := range fld.Names {
				if k != "" {
					if info.structFields[sName] == nil {
						info.structFields[sName] = make(map[string]string)
					}
					info.structFields[sName][id.Name] = k
				} else if mk != "" {
					if info.structMaps[sName] == nil {
						info.structMaps[sName] = make(map[string]string)
					}
					info.structMaps[sName][id.Name] = mk
				} else if sub != "" {
					if info.fieldStruct[sName] == nil {
						info.fieldStruct[sName] = make(map[string]string)
					}
					info.fieldStruct[sName][id.Name] = sub
				}
			}
		}
	}
	for _, f := range parsed {
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			_, defs := exprNames(fn)
			if defs["append"] != 0 || defs["slicex"] != 0 {
				continue
			}
			lt := collectLocalTypes(fn, defs, info)
			for node := range ast.Preorder(fn.Body) {
				call, ok := node.(*ast.CallExpr)
				if !ok || len(call.Args) < 2 || len(call.Args) > 5 {
					continue
				}
				id, ok := call.Fun.(*ast.Ident)
				if !ok || id.Name != "append" {
					continue
				}
				if skipsEllipsisCompilerOpt(call) {
					continue
				}
				k := resolveSliceKind(call.Args[0], lt, info)
				if k == "" {
					continue
				}
				info.counts[appendCountKey(k, len(call.Args)-1, call.Ellipsis.IsValid())]++
			}
		}
	}
	cache[dir] = info
	return info
}

func appendCountKey(kind string, nargs int, ellipsis bool) string {
	if ellipsis {
		return kind + ":..."
	}
	return kind + ":" + strconv.Itoa(nargs)
}

func qualifiedNonInterface(pkg, name string) bool {
	switch pkg + "." + name {
	case "overlay.Hint", "tea.Cmd", "config.ValidationError",
		"transcriptview.Entry", "tape.Command", "sessiontree.Node",
		"session.AttentionItem", "session.WindowState", "session.TaskRow",
		"session.PaneInfo", "session.SessionInfo", "session.WorktreeInfo":
		return true
	}
	return false
}

func sliceElemKind(expr ast.Expr, pkgStructs map[string]bool) string {
	arr, ok := expr.(*ast.ArrayType)
	if !ok || arr.Len != nil {
		return ""
	}
	switch elt := arr.Elt.(type) {
	case *ast.Ident:
		switch elt.Name {
		case "string", "byte", "int", "any":
			return elt.Name
		default:
			if pkgStructs[elt.Name] {
				return "struct:" + elt.Name
			}
		}
	case *ast.SelectorExpr:
		if pkgID, ok := elt.X.(*ast.Ident); ok && qualifiedNonInterface(pkgID.Name, elt.Sel.Name) {
			return "qual:" + pkgID.Name + "." + elt.Sel.Name
		}
	case *ast.ArrayType:
		if elt.Len == nil {
			if id, ok := elt.Elt.(*ast.Ident); ok && id.Name == "string" {
				return "struct:[]string"
			}
		}
	case *ast.StarExpr:
		switch elt.X.(type) {
		case *ast.Ident, *ast.SelectorExpr:
			return "ptr"
		}
	}
	return ""
}

func mapValueSliceKind(expr ast.Expr, pkgStructs map[string]bool) string {
	mt, ok := expr.(*ast.MapType)
	if !ok {
		return ""
	}
	return sliceElemKind(mt.Value, pkgStructs)
}

func ptrSliceElemKind(expr ast.Expr, pkgStructs map[string]bool) string {
	st, ok := expr.(*ast.StarExpr)
	if !ok {
		return ""
	}
	return sliceElemKind(st.X, pkgStructs)
}

type localAppendTypes struct {
	slices    map[string]string
	ptrSlices map[string]string
	maps      map[string]string
	structs   map[string]string
}

func collectLocalTypes(fn *ast.FuncDecl, defs map[string]int, info *pkgAppendInfo) *localAppendTypes {
	lt := &localAppendTypes{
		slices:    make(map[string]string),
		ptrSlices: make(map[string]string),
		maps:      make(map[string]string),
		structs:   make(map[string]string),
	}
	recordType := func(id *ast.Ident, t ast.Expr) {
		if id == nil || defs[id.Name] != 1 {
			return
		}
		if k := sliceElemKind(t, info.structs); k != "" {
			lt.slices[id.Name] = k
		} else if pk := ptrSliceElemKind(t, info.structs); pk != "" {
			lt.ptrSlices[id.Name] = pk
		} else if mk := mapValueSliceKind(t, info.structs); mk != "" {
			lt.maps[id.Name] = mk
		} else if s := baseStructIdent(t); info.structs[s] {
			lt.structs[id.Name] = s
		}
	}
	recordFields := func(fl *ast.FieldList) {
		if fl == nil {
			return
		}
		for _, f := range fl.List {
			for _, id := range f.Names {
				recordType(id, f.Type)
			}
		}
	}
	recordFields(fn.Recv)
	recordFields(fn.Type.Params)
	recordFields(fn.Type.Results)
	for node := range ast.Preorder(fn.Body) {
		switch s := node.(type) {
		case *ast.ValueSpec:
			for _, id := range s.Names {
				recordType(id, s.Type)
			}
		case *ast.AssignStmt:
			if s.Tok != token.DEFINE || len(s.Lhs) != 1 || len(s.Rhs) != 1 {
				continue
			}
			id, ok := s.Lhs[0].(*ast.Ident)
			if !ok || defs[id.Name] != 1 {
				continue
			}
			switch rhs := s.Rhs[0].(type) {
			case *ast.CompositeLit:
				recordType(id, rhs.Type)
			case *ast.UnaryExpr:
				if rhs.Op == token.AND {
					if cl, ok := rhs.X.(*ast.CompositeLit); ok {
						recordType(id, cl.Type)
					}
				}
			case *ast.CallExpr:
				if fnID, ok := rhs.Fun.(*ast.Ident); ok {
					switch fnID.Name {
					case "make":
						if len(rhs.Args) >= 1 {
							recordType(id, rhs.Args[0])
						}
					case "append":
						if len(rhs.Args) >= 1 {
							if k := resolveSliceKind(rhs.Args[0], lt, info); k != "" {
								lt.slices[id.Name] = k
							}
						}
					}
				} else if sel, ok := rhs.Fun.(*ast.SelectorExpr); ok {
					if pkgID, ok := sel.X.(*ast.Ident); ok {
						switch pkgID.Name + "." + sel.Sel.Name {
						case "strings.Split", "strings.SplitN", "strings.SplitAfter", "strings.Fields":
							if defs["strings"] == 0 {
								lt.slices[id.Name] = "string"
							}
						case "slices.Clone":
							if defs["slices"] == 0 && len(rhs.Args) == 1 {
								if k := resolveSliceKind(rhs.Args[0], lt, info); k != "" {
									lt.slices[id.Name] = k
								}
							}
						}
					}
				}
			}
		}
	}
	return lt
}

func resolveMapSliceKind(expr ast.Expr, lt *localAppendTypes, info *pkgAppendInfo) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return lt.maps[e.Name]
	case *ast.SelectorExpr:
		if id, ok := e.X.(*ast.Ident); ok {
			if st := lt.structs[id.Name]; st != "" {
				return info.structMaps[st][e.Sel.Name]
			}
		} else if inner, ok := e.X.(*ast.SelectorExpr); ok {
			if id, ok := inner.X.(*ast.Ident); ok {
				if st := lt.structs[id.Name]; st != "" {
					if sub := info.fieldStruct[st][inner.Sel.Name]; sub != "" {
						return info.structMaps[sub][e.Sel.Name]
					}
				}
			}
		}
	}
	return ""
}

func resolveSliceKind(expr ast.Expr, lt *localAppendTypes, info *pkgAppendInfo) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return lt.slices[e.Name]
	case *ast.SliceExpr:
		return resolveSliceKind(e.X, lt, info)
	case *ast.CompositeLit:
		return sliceElemKind(e.Type, info.structs)
	case *ast.StarExpr:
		if id, ok := e.X.(*ast.Ident); ok {
			return lt.ptrSlices[id.Name]
		}
	case *ast.IndexExpr:
		return resolveMapSliceKind(e.X, lt, info)
	case *ast.CallExpr:
		if k := sliceElemKind(e.Fun, info.structs); k != "" && len(e.Args) == 1 {
			return k
		}
		if id, ok := e.Fun.(*ast.Ident); ok && id.Name == "append" && len(e.Args) >= 1 {
			return resolveSliceKind(e.Args[0], lt, info)
		}
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok {
			if pkgID, ok := sel.X.(*ast.Ident); ok && pkgID.Name == "slices" && sel.Sel.Name == "Clone" && len(e.Args) == 1 {
				return resolveSliceKind(e.Args[0], lt, info)
			}
		}
	case *ast.SelectorExpr:
		if id, ok := e.X.(*ast.Ident); ok {
			if st := lt.structs[id.Name]; st != "" {
				return info.structFields[st][e.Sel.Name]
			}
		} else if inner, ok := e.X.(*ast.SelectorExpr); ok {
			if id, ok := inner.X.(*ast.Ident); ok {
				if st := lt.structs[id.Name]; st != "" {
					if sub := info.fieldStruct[st][inner.Sel.Name]; sub != "" {
						return info.structFields[sub][e.Sel.Name]
					}
				}
			}
		}
	}
	return ""
}

func skipsEllipsisCompilerOpt(call *ast.CallExpr) bool {
	if !call.Ellipsis.IsValid() || len(call.Args) != 2 {
		return false
	}
	arg := call.Args[1]
	if sl, ok := arg.(*ast.SliceExpr); ok {
		arg = sl.X
	}
	src, ok := arg.(*ast.CallExpr)
	if !ok {
		return false
	}
	if id, ok := src.Fun.(*ast.Ident); ok && (id.Name == "make" || id.Name == "string") {
		return true
	}
	if arr, ok := src.Fun.(*ast.ArrayType); ok && arr.Len == nil {
		if id, ok := arr.Elt.(*ast.Ident); ok && id.Name == "byte" {
			return true
		}
	}
	return false
}

func appendHelper(kind string, nargs int, ellipsis bool, counts map[string]int) string {
	if ellipsis {
		if nargs != 1 {
			return ""
		}
		switch kind {
		case "string":
			return "slicex.AppendStrings"
		case "byte":
			return "slicex.AppendBytes"
		case "int":
			return "slicex.AppendInts"
		case "any":
			return "slicex.AppendAnys"
		}
		if kind == "ptr" || (strings.HasPrefix(kind, "struct:") || strings.HasPrefix(kind, "qual:")) && counts[appendCountKey(kind, nargs, true)] >= 4 {
			return "slicex.AppendSlice"
		}
		return ""
	}
	switch kind {
	case "string":
		switch nargs {
		case 1:
			return "slicex.AppendString"
		case 2:
			return "slicex.AppendString2"
		case 3:
			return "slicex.AppendString3"
		case 4:
			return "slicex.AppendString4"
		}
	case "byte":
		switch nargs {
		case 1:
			return "slicex.AppendByte"
		case 2:
			return "slicex.AppendByte2"
		case 3:
			return "slicex.AppendByte3"
		case 4:
			return "slicex.AppendByte4"
		}
	case "int":
		switch nargs {
		case 1:
			return "slicex.AppendInt"
		case 2:
			return "slicex.AppendInt2"
		}
	case "any":
		switch nargs {
		case 1:
			return "slicex.AppendAny"
		case 2:
			return "slicex.AppendAny2"
		}
	default:
		if kind == "ptr" || (strings.HasPrefix(kind, "struct:") || strings.HasPrefix(kind, "qual:")) && counts[appendCountKey(kind, nargs, false)] >= 4 {
			switch nargs {
			case 1:
				return "slicex.Append"
			case 2:
				return "slicex.Append2"
			case 3:
				return "slicex.Append3"
			case 4:
				return "slicex.Append4"
			}
		}
	}
	return ""
}

func rewriteAppend(root, rel string, src []byte, cache map[string]*pkgAppendInfo) ([]byte, error) {
	if !allowAppendPackage(rel) || !bytes.Contains(src, []byte("append(")) {
		return src, nil
	}
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, rel, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil || ast.IsGenerated(file) {
		return src, err
	}
	hasImport := imports(file, slicexPath)
	if !hasImport && bytes.Contains(src, []byte("slicex")) {
		return src, nil
	}
	info := collectPkgAppendInfo(root, filepath.Dir(rel), cache)
	offset := fs.File(file.Pos()).Offset
	var edits []edit
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || !bytes.Contains(src[offset(fn.Body.Pos()):offset(fn.End())], []byte("append(")) {
			continue
		}
		_, defs := exprNames(fn)
		if defs["append"] != 0 || defs["slicex"] != 0 {
			continue
		}
		lt := collectLocalTypes(fn, defs, info)
		for node := range ast.Preorder(fn.Body) {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) < 2 || len(call.Args) > 5 {
				continue
			}
			id, ok := call.Fun.(*ast.Ident)
			if !ok || id.Name != "append" {
				continue
			}
			kind := resolveSliceKind(call.Args[0], lt, info)
			if kind == "" {
				continue
			}
			switch kind {
			case "string", "byte", "int", "any":
				if defs[kind] != 0 {
					continue
				}
			}
			if skipsEllipsisCompilerOpt(call) {
				continue
			}
			helper := appendHelper(kind, len(call.Args)-1, call.Ellipsis.IsValid(), info.counts)
			if helper == "" {
				continue
			}
			start, end := offset(id.Pos()), offset(id.End())
			if string(src[start:end]) != "append" {
				continue
			}
			edits = append(edits, edit{start, end, helper})
			if call.Ellipsis.IsValid() {
				epos := offset(call.Ellipsis)
				edits = append(edits, edit{epos, epos + 3, ""})
			}
		}
	}
	if len(edits) > 0 && !hasImport {
		end := offset(file.Name.End())
		edits = append(edits, edit{end, end, slicexImport})
	}
	return applyEdits(src, edits), nil
}
