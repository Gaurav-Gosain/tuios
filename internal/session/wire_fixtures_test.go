package session

import (
	"bytes"
	"encoding"
	"encoding/base64"
	"encoding/gob"
	"encoding/json"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

const wireFixtureDir = "testdata/wire"

const wireFixtureMax = 2048

type wireFixtureFile struct {
	Version      string               `json:"version"`
	Protocol     int                  `json:"protocol"`
	VerbProtocol int                  `json:"verb_protocol"`
	Messages     []wireFixtureMessage `json:"messages"`
	Binary       []wireFixtureBinary  `json:"binary"`
	Verbs        []wireFixtureVerb    `json:"verbs"`
	Types        map[string]any       `json:"types"`
}

type wireFixtureMessage struct {
	Type    MessageType `json:"type"`
	Name    string      `json:"name"`
	Payload string      `json:"payload,omitempty"`
	Frame   []byte      `json:"frame"`
	Value   any         `json:"value,omitempty"`
	Schema  any         `json:"schema,omitempty"`
}

type wireFixtureBinary struct {
	Type  MessageType `json:"type"`
	Name  string      `json:"name"`
	PTY   string      `json:"pty"`
	Data  []byte      `json:"data"`
	Frame []byte      `json:"frame"`
}

type wireFixtureVerb struct {
	Request string `json:"request"`
	Error   string `json:"error,omitempty"`
	Result  any    `json:"result,omitempty"`
}

var wireFixturePayloads = map[string]any{
	"session.AgentMailPayload":         AgentMailPayload{},
	"session.AttachPayload":            AttachPayload{},
	"session.AttachedPayload":          AttachedPayload{},
	"session.ClientFocusPayload":       ClientFocusPayload{},
	"session.ClientGraphicsPayload":    ClientGraphicsPayload{},
	"session.ClientJoinedPayload":      ClientJoinedPayload{},
	"session.ClientLeftPayload":        ClientLeftPayload{},
	"session.ClientThemePayload":       ClientThemePayload{},
	"session.ClosePTYPayload":          ClosePTYPayload{},
	"session.CommandResultPayload":     CommandResultPayload{},
	"session.CreatePTYPayload":         CreatePTYPayload{},
	"session.DaemonUpgradingPayload":   DaemonUpgradingPayload{},
	"session.DirChangedPayload":        DirChangedPayload{},
	"session.DirListingPayload":        DirListingPayload{},
	"session.ErrorPayload":             ErrorPayload{},
	"session.ExecuteCommandPayload":    ExecuteCommandPayload{},
	"session.GetLogsPayload":           GetLogsPayload{},
	"session.GetTerminalStatePayload":  GetTerminalStatePayload{},
	"session.GoodbyePayload":           GoodbyePayload{},
	"session.HelloPayload":             HelloPayload{},
	"session.HistoryPagePayload":       HistoryPagePayload{},
	"session.HostsChangedPayload":      HostsChangedPayload{},
	"session.KeepAwakePayload":         KeepAwakePayload{},
	"session.KillPayload":              KillPayload{},
	"session.LayoutTreePayload":        LayoutTreePayload{},
	"session.LogsDataPayload":          LogsDataPayload{},
	"session.MasterLayoutPayload":      MasterLayoutPayload{},
	"session.NewPayload":               NewPayload{},
	"session.PTYCreatedPayload":        PTYCreatedPayload{},
	"session.PTYFrameDrawnPayload":     PTYFrameDrawnPayload{},
	"session.PTYFramePayload":          PTYFramePayload{},
	"session.PTYGraphicsMarkPayload":   PTYGraphicsMarkPayload{},
	"session.PTYLagPayload":            PTYLagPayload{},
	"session.PTYResizedPayload":        PTYResizedPayload{},
	"session.PaneMarkPayload":          PaneMarkPayload{},
	"session.PromptPayload":            PromptPayload{},
	"session.PromptTypedPayload":       PromptTypedPayload{},
	"session.ReadDirPayload":           ReadDirPayload{},
	"session.ReadHistoryPayload":       ReadHistoryPayload{},
	"session.RemoteCommandPayload":     RemoteCommandPayload{},
	"session.ResizePTYPayload":         ResizePTYPayload{},
	"session.ResizePayload":            ResizePayload{},
	"session.ScrollColumnsPayload":     ScrollColumnsPayload{},
	"session.SessionEndedPayload":      SessionEndedPayload{},
	"session.SessionListPayload":       SessionListPayload{},
	"session.SessionResizePayload":     SessionResizePayload{},
	"session.SessionState":             SessionState{},
	"session.SidebarVisibilityPayload": SidebarVisibilityPayload{},
	"session.StateSyncPayload":         StateSyncPayload{},
	"session.SubscribePTYPayload":      SubscribePTYPayload{},
	"session.TerminalStatePayload":     TerminalStatePayload{},
	"session.TypeAtPromptPayload":      TypeAtPromptPayload{},
	"session.UnsubscribePTYPayload":    UnsubscribePTYPayload{},
	"session.WatchDirPayload":          WatchDirPayload{},
	"session.WelcomePayload":           WelcomePayload{},
}

func wireFixtureType(name string) (reflect.Type, bool) {
	v, ok := wireFixturePayloads[name]
	if !ok {
		return nil, false
	}
	return reflect.TypeOf(v), true
}

func wireTypeName(t reflect.Type) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t.String()
}

var wireRetiredFields = map[string]string{}

var (
	gobEncoderType    = reflect.TypeFor[gob.GobEncoder]()
	binaryMarshalType = reflect.TypeFor[encoding.BinaryMarshaler]()
	textMarshalType   = reflect.TypeFor[encoding.TextMarshaler]()
)

func wireOpaque(t reflect.Type) bool {
	for _, i := range []reflect.Type{gobEncoderType, binaryMarshalType, textMarshalType} {
		if t.Implements(i) || reflect.PointerTo(t).Implements(i) {
			return true
		}
	}
	return false
}

func wireView(v reflect.Value) any {
	if !v.IsValid() {
		return nil
	}
	t := v.Type()
	if t.Kind() != reflect.Pointer && t.Kind() != reflect.Interface && wireOpaque(t) {
		p := reflect.New(t)
		p.Elem().Set(v)
		if tm, ok := reflect.TypeAssert[*time.Time](p); ok {
			if tm.IsZero() {
				return nil
			}
			return tm.UTC().Format(time.RFC3339Nano)
		}
		var b []byte
		switch x := p.Interface().(type) {
		case gob.GobEncoder:
			b, _ = x.GobEncode()
		case encoding.BinaryMarshaler:
			b, _ = x.MarshalBinary()
		case encoding.TextMarshaler:
			b, _ = x.MarshalText()
		}
		if len(b) == 0 {
			return nil
		}
		return base64.StdEncoding.EncodeToString(b)
	}
	switch t.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return nil
		}
		return wireView(v.Elem())
	case reflect.Interface:
		if v.IsNil() {
			return nil
		}
		return map[string]any{"type": wireTypeName(v.Elem().Type()), "value": wireView(v.Elem())}
	case reflect.Struct:
		out := map[string]any{}
		for i := range t.NumField() {
			f := t.Field(i)
			if !f.IsExported() || f.Type.Kind() == reflect.Chan || f.Type.Kind() == reflect.Func {
				continue
			}
			if fv := wireView(v.Field(i)); fv != nil {
				out[f.Name] = fv
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case reflect.Map:
		if v.Len() == 0 {
			return nil
		}
		out := map[string]any{}
		iter := v.MapRange()
		for iter.Next() {
			out[fmt.Sprint(iter.Key().Interface())] = wireView(iter.Value())
		}
		return out
	case reflect.Slice, reflect.Array:
		if v.Len() == 0 {
			return nil
		}
		if t.Elem().Kind() == reflect.Uint8 {
			b := make([]byte, v.Len())
			reflect.Copy(reflect.ValueOf(b), v)
			if t.Kind() == reflect.Array && !slices.ContainsFunc(b, func(c byte) bool { return c != 0 }) {
				return nil
			}
			return base64.StdEncoding.EncodeToString(b)
		}
		out := make([]any, v.Len())
		zero := true
		for i := range v.Len() {
			out[i] = wireView(v.Index(i))
			zero = zero && out[i] == nil
		}
		if zero && t.Kind() == reflect.Array {
			return nil
		}
		return out
	case reflect.Bool:
		if !v.Bool() {
			return nil
		}
		return true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if v.Int() == 0 {
			return nil
		}
		return v.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		if v.Uint() == 0 {
			return nil
		}
		return v.Uint()
	case reflect.Float32, reflect.Float64:
		if v.Float() == 0 {
			return nil
		}
		return v.Float()
	case reflect.Complex64, reflect.Complex128:
		if v.Complex() == 0 {
			return nil
		}
		return fmt.Sprint(v.Complex())
	case reflect.String:
		if v.String() == "" {
			return nil
		}
		return v.String()
	}
	return nil
}

func wireSchema(t reflect.Type, types map[string]any) map[string]any {
	root := wireSchemaOf(t, types)
	return map[string]any{"root": root, "types": types}
}

func wireSchemaOf(t reflect.Type, types map[string]any) any {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if wireOpaque(t) {
		return "encoder"
	}
	switch t.Kind() {
	case reflect.Interface:
		return "interface"
	case reflect.Struct:
		name := t.String()
		ref := "@" + name
		if t.Name() != "" {
			if _, ok := types[name]; ok {
				return ref
			}
			types[name] = nil
		}
		fields := map[string]any{}
		for f := range t.Fields() {
			if !f.IsExported() || f.Type.Kind() == reflect.Chan || f.Type.Kind() == reflect.Func {
				continue
			}
			fields[f.Name] = wireSchemaOf(f.Type, types)
		}
		if t.Name() == "" {
			return map[string]any{"struct": fields}
		}
		types[name] = fields
		return ref
	case reflect.Map:
		return []any{"map", wireSchemaOf(t.Key(), types), wireSchemaOf(t.Elem(), types)}
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return "bytes"
		}
		return []any{"slice", wireSchemaOf(t.Elem(), types)}
	case reflect.Bool:
		return "bool"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return "int"
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return "uint"
	case reflect.Float32, reflect.Float64:
		return "float"
	case reflect.Complex64, reflect.Complex128:
		return "complex"
	case reflect.String:
		return "string"
	}
	return "unsupported:" + t.Kind().String()
}

func wireSchemaProblems(old, cur map[string]any) []string {
	oldTypes, _ := old["types"].(map[string]any)
	curTypes, _ := cur["types"].(map[string]any)
	var problems []string
	seen := map[[2]string]bool{}
	var walk func(path string, o, c any)
	walk = func(path string, o, c any) {
		oStr, oIsStr := o.(string)
		cStr, cIsStr := c.(string)
		if oIsStr && cIsStr && strings.HasPrefix(oStr, "@") && strings.HasPrefix(cStr, "@") {
			key := [2]string{oStr, cStr}
			if seen[key] {
				return
			}
			seen[key] = true
			oFields, _ := oldTypes[oStr[1:]].(map[string]any)
			cFields, _ := curTypes[cStr[1:]].(map[string]any)
			walkFields(path, oStr[1:], oFields, cFields, walk, &problems)
			return
		}
		if oIsStr || cIsStr {
			if oStr != cStr || oIsStr != cIsStr {
				problems = append(problems, fmt.Sprintf("%s: was %v, now %v", path, o, c))
			}
			return
		}
		om, oIsMap := o.(map[string]any)
		cm, cIsMap := c.(map[string]any)
		if oIsMap || cIsMap {
			if !oIsMap || !cIsMap {
				problems = append(problems, fmt.Sprintf("%s: was %v, now %v", path, o, c))
				return
			}
			of, _ := om["struct"].(map[string]any)
			cf, _ := cm["struct"].(map[string]any)
			walkFields(path, "", of, cf, walk, &problems)
			return
		}
		ol, _ := o.([]any)
		cl, _ := c.([]any)
		if len(ol) != len(cl) || len(ol) == 0 || ol[0] != cl[0] {
			problems = append(problems, fmt.Sprintf("%s: was %v, now %v", path, o, c))
			return
		}
		for i := 1; i < len(ol); i++ {
			walk(fmt.Sprintf("%s[%s %d]", path, ol[0], i), ol[i], cl[i])
		}
	}
	walk("payload", old["root"], cur["root"])
	return problems
}

func walkFields(path, typeName string, oFields, cFields map[string]any, walk func(string, any, any), problems *[]string) {
	names := make([]string, 0, len(oFields))
	for n := range oFields {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		cf, ok := cFields[n]
		if !ok {
			if typeName != "" {
				if _, retired := wireRetiredFields[shortTypeName(typeName)+"."+n]; retired {
					continue
				}
			}
			*problems = append(*problems, fmt.Sprintf("%s.%s: field %s.%s is gone from this build", path, n, typeName, n))
			continue
		}
		walk(path+"."+n, oFields[n], cf)
	}
}

func shortTypeName(name string) string {
	if _, after, ok := strings.CutLast(name, "."); ok {
		return after
	}
	return name
}

func wireNormal(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	return wireDecodeJSON(t, b)
}

func wireDecodeJSON(t *testing.T, b []byte) any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		t.Fatalf("decode JSON: %v", err)
	}
	return out
}

func wireValueProblems(path string, old, cur any) []string {
	switch o := old.(type) {
	case map[string]any:
		c, ok := cur.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s: sent %s, decoded %s", path, short(old), short(cur))}
		}
		var out []string
		keys := make([]string, 0, len(o))
		for k := range o {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out = append(out, wireValueProblems(path+"."+k, o[k], c[k])...)
		}
		return out
	case []any:
		c, ok := cur.([]any)
		if !ok || len(c) != len(o) {
			return []string{fmt.Sprintf("%s: sent %s, decoded %s", path, short(old), short(cur))}
		}
		var out []string
		for i := range o {
			out = append(out, wireValueProblems(fmt.Sprintf("%s[%d]", path, i), o[i], c[i])...)
		}
		return out
	}
	if !reflect.DeepEqual(old, cur) {
		return []string{fmt.Sprintf("%s: sent %s, decoded %s", path, short(old), short(cur))}
	}
	return nil
}

func short(v any) string {
	s := fmt.Sprintf("%v", v)
	if len(s) > 80 {
		s = s[:80] + "..."
	}
	return s
}

func wireShape(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			out[k] = wireShape(e)
		}
		return out
	case []any:
		if len(x) == 0 {
			return []any{}
		}
		return []any{wireShape(x[0])}
	case string:
		return "string"
	case json.Number, float64:
		return "number"
	case bool:
		return "bool"
	}
	return "null"
}

func wireShapeProblems(path string, old, cur any) []string {
	switch o := old.(type) {
	case map[string]any:
		c, ok := cur.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s: was an object, now %s", path, short(cur))}
		}
		var out []string
		keys := make([]string, 0, len(o))
		for k := range o {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			ce, ok := c[k]
			if !ok {
				out = append(out, fmt.Sprintf("%s.%s: the key is gone", path, k))
				continue
			}
			out = append(out, wireShapeProblems(path+"."+k, o[k], ce)...)
		}
		return out
	case []any:
		c, ok := cur.([]any)
		if !ok {
			if cur == "null" {
				return nil
			}
			return []string{fmt.Sprintf("%s: was a list, now %s", path, short(cur))}
		}
		if len(o) == 0 || len(c) == 0 {
			return nil
		}
		return wireShapeProblems(path+"[0]", o[0], c[0])
	case string:
		if o == "null" || cur == "null" || cur == o {
			return nil
		}
		return []string{fmt.Sprintf("%s: was %s, now %s", path, o, short(cur))}
	}
	return nil
}

type wireScrubber struct{ pairs []string }

func newWireScrubber() *wireScrubber {
	var pairs [][2]string
	add := func(from, to string) {
		if len(from) >= 3 && from != to {
			pairs = append(pairs, [2]string{from, to})
		}
	}
	for _, env := range []string{"XDG_RUNTIME_DIR", "XDG_STATE_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "TMPDIR"} {
		add(os.Getenv(env), "/run/tuios")
	}
	add(os.TempDir(), "/tmp")
	if home, err := os.UserHomeDir(); err == nil {
		add(home, "/home/user")
	}
	if wd, err := os.Getwd(); err == nil {
		add(wd, "/src")
	}
	if h, err := os.Hostname(); err == nil {
		add(h, "host")
	}
	if u, err := user.Current(); err == nil {
		add(u.Username, "user")
		add(u.Name, "user")
	}
	sort.SliceStable(pairs, func(i, j int) bool { return len(pairs[i][0]) > len(pairs[j][0]) })
	s := &wireScrubber{}
	for _, p := range pairs {
		s.pairs = append(s.pairs, p[0], p[1])
	}
	return s
}

func (s *wireScrubber) text(v string) string {
	if len(s.pairs) == 0 {
		return v
	}
	return strings.NewReplacer(s.pairs...).Replace(v)
}

func (s *wireScrubber) value(v reflect.Value) {
	if !v.IsValid() {
		return
	}
	t := v.Type()
	if t.Kind() != reflect.Pointer && t.Kind() != reflect.Interface && wireOpaque(t) {
		return
	}
	switch t.Kind() {
	case reflect.String:
		if v.CanSet() {
			v.SetString(s.text(v.String()))
		}
	case reflect.Pointer:
		if !v.IsNil() {
			s.value(v.Elem())
		}
	case reflect.Interface:
		if v.IsNil() || !v.CanSet() {
			return
		}
		cp := reflect.New(v.Elem().Type()).Elem()
		cp.Set(v.Elem())
		s.value(cp)
		v.Set(cp)
	case reflect.Struct:
		for i := range t.NumField() {
			if t.Field(i).IsExported() {
				s.value(v.Field(i))
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			s.value(v.Index(i))
		}
	case reflect.Map:
		if v.IsNil() {
			return
		}
		keys := v.MapKeys()
		for _, k := range keys {
			nk := reflect.New(k.Type()).Elem()
			nk.Set(k)
			s.value(nk)
			nv := reflect.New(t.Elem()).Elem()
			nv.Set(v.MapIndex(k))
			s.value(nv)
			v.SetMapIndex(k, reflect.Value{})
			v.SetMapIndex(nk, nv)
		}
	}
}

type wireRecorder struct {
	mu      sync.Mutex
	scrub   *wireScrubber
	seen    map[string]wireFixtureMessage
	types   map[string]any
	unknown map[string]bool
	errs    []string
}

func (r *wireRecorder) tap(typ MessageType, payload any) {
	name := ""
	if payload != nil {
		name = wireTypeName(reflect.TypeOf(payload))
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	rt, known := wireFixtureType(name)
	if payload != nil && !known {
		r.unknown[name] = true
		rt = reflect.TypeOf(payload)
		for rt.Kind() == reflect.Pointer {
			rt = rt.Elem()
		}
	}
	var body []byte
	var view, schema any
	if payload != nil {
		copied := reflect.New(rt)
		raw, err := encodePayload(payload)
		if err == nil {
			err = decodePayload(raw, copied.Interface())
		}
		if err != nil {
			r.errs = append(r.errs, fmt.Sprintf("%s %s: %v", MessageTypeName(typ), name, err))
			return
		}
		r.scrub.value(copied.Elem())
		body, err = encodePayload(copied.Interface())
		if err != nil {
			r.errs = append(r.errs, fmt.Sprintf("%s %s: %v", MessageTypeName(typ), name, err))
			return
		}
		view = wireView(copied.Elem())
		schema = wireSchema(rt, r.types)["root"]
	}
	key := fmt.Sprintf("%03d %s", typ, name)
	if prev, ok := r.seen[key]; ok && !wireBetter(len(body), len(prev.Frame)-6) {
		return
	}
	var frame bytes.Buffer
	if err := WriteMessage(&frame, &Message{Type: typ, Payload: body}); err != nil {
		r.errs = append(r.errs, fmt.Sprintf("%s: frame: %v", MessageTypeName(typ), err))
		return
	}
	r.seen[key] = wireFixtureMessage{
		Type: typ, Name: MessageTypeName(typ), Payload: name,
		Frame: frame.Bytes(), Value: view, Schema: schema,
	}
}

func wireBetter(n, prev int) bool {
	switch {
	case n <= wireFixtureMax && prev <= wireFixtureMax:
		return n > prev
	case n <= wireFixtureMax:
		return true
	case prev <= wireFixtureMax:
		return false
	}
	return n < prev
}

// TestRecordWireFixtures records the wire of this build into
// testdata/wire/$TUIOS_WIRE_RECORD.json. It runs only when that variable
// names a version, and it refuses to write over a release already recorded.
func TestRecordWireFixtures(t *testing.T) {
	version := os.Getenv("TUIOS_WIRE_RECORD")
	if version == "" {
		t.Skip("set TUIOS_WIRE_RECORD=vX.Y.Z to record that release's wire fixtures")
	}
	out := filepath.Join(wireFixtureDir, version+".json")
	if _, err := os.Stat(out); err == nil && os.Getenv("TUIOS_WIRE_RECORD_FORCE") == "" {
		t.Fatalf("%s exists. A recorded release is history: record a new version instead", out)
	}

	rec := &wireRecorder{scrub: newWireScrubber(), seen: map[string]wireFixtureMessage{}, types: map[string]any{}, unknown: map[string]bool{}}
	tap := rec.tap
	wireTap.Store(&tap)
	t.Cleanup(func() { wireTap.Store(nil) })

	d, sp := startTestDaemon(t)
	runWireScenarioBase(t, d)
	verbs := runWireVerbs(t, sp, nil)
	runWireScenario(t, d, sp)
	wireTap.Store(nil)

	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.errs) > 0 {
		t.Fatalf("recording failed:\n%s", strings.Join(rec.errs, "\n"))
	}

	file := wireFixtureFile{Version: version, Protocol: ProtocolVersion, VerbProtocol: VerbProtocolVersion, Verbs: verbs, Types: rec.types}
	keys := make([]string, 0, len(rec.seen))
	for k := range rec.seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		file.Messages = append(file.Messages, rec.seen[k])
	}
	for _, b := range []struct {
		typ   MessageType
		write func(*bytes.Buffer, string, []byte) error
	}{
		{MsgPTYOutput, func(w *bytes.Buffer, id string, data []byte) error { return WritePTYOutput(w, id, data) }},
		{MsgInput, func(w *bytes.Buffer, id string, data []byte) error { return WritePTYInput(w, id, data) }},
	} {
		const id = "0f8fad5b-d9cb-469f-a165-70867728950e"
		data := []byte("echo wire\r\n\x1b[1;32mok\x1b[m\r\n")
		var frame bytes.Buffer
		if err := b.write(&frame, id, data); err != nil {
			t.Fatalf("binary frame: %v", err)
		}
		file.Binary = append(file.Binary, wireFixtureBinary{Type: b.typ, Name: MessageTypeName(b.typ), PTY: id, Data: data, Frame: frame.Bytes()})
	}

	var missing []string
	have := map[MessageType]bool{}
	for _, m := range file.Messages {
		have[m.Type] = true
	}
	for _, b := range file.Binary {
		have[b.Type] = true
	}
	for typ := MessageType(1); typ < msgTypeEnd; typ++ {
		if !have[typ] {
			missing = append(missing, MessageTypeName(typ))
		}
	}
	t.Logf("recorded %d message examples, %d binary frames, %d verb calls", len(file.Messages), len(file.Binary), len(file.Verbs))
	t.Logf("message types the scenario does not reach: %s", strings.Join(missing, " "))

	b, err := encodeWireFixtures(file)
	if err != nil {
		t.Fatalf("encode fixtures: %v", err)
	}
	if err := os.MkdirAll(wireFixtureDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, b, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s (%d bytes)", out, len(b))
	if len(rec.unknown) > 0 {
		names := make([]string, 0, len(rec.unknown))
		for n := range rec.unknown {
			names = append(names, n)
		}
		sort.Strings(names)
		t.Errorf("add these payload types to wireFixturePayloads: %s", strings.Join(names, ", "))
	}
}

// TestWireFixturesOfEveryRelease replays the wire fixtures of every release,
// kept in testdata/wire/VERSION.json, against this build:
//
//   - each gob frame is read with this build's reader, its type number must
//     still carry the same name, and its payload must decode into this build's
//     type with every value the release sent;
//   - each payload's recorded schema must still match this build's type, so a
//     frame this build sends still decodes in the release (gob refuses a field
//     whose kind changed, also one that was zero in the fixture);
//   - each binary PTY frame must parse to the same pane and bytes;
//   - each JSON verb request is sent to a live daemon of this build, and the
//     answer must hold every key the release answered with, of the same JSON
//     type, or the same error code. A verb the release did not have may
//     answer now. The daemon's machine load is pinned to known numbers, so
//     an answer holds the keys a machine leaves out when it reads nothing,
//     such as mem_pct on macOS, on every machine.
//
// A payload type renamed after a release keeps its old name in
// wireFixturePayloads. A field removed on purpose goes in wireRetiredFields,
// as "Type.Field" with the reason.
//
// TestRecordWireFixtures writes a release's file. Run it through
// scripts/wire-fixtures.sh VERSION at release time (just wire-fixtures VERSION).
func TestWireFixturesOfEveryRelease(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(wireFixtureDir, "v*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatalf("vacuous: no wire fixtures in %s", wireFixtureDir)
	}
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var file wireFixtureFile
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&file); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		t.Run(file.Version, func(t *testing.T) {
			if file.Protocol < MinProtocolVersion {
				t.Skipf("%s speaks wire protocol %d, below the %d this build serves", file.Version, file.Protocol, MinProtocolVersion)
			}
			if len(file.Messages) == 0 || len(file.Verbs) == 0 {
				t.Fatalf("vacuous: %s holds %d messages and %d verb calls", path, len(file.Messages), len(file.Verbs))
			}
			for _, m := range file.Messages {
				t.Run(fmt.Sprintf("%s/%s", m.Name, m.Payload), func(t *testing.T) { replayWireMessage(t, m, file.Types) })
			}
			for _, b := range file.Binary {
				t.Run(b.Name+"/binary", func(t *testing.T) { replayWireBinary(t, b) })
			}
			t.Run("verbs", func(t *testing.T) {
				d, sp := startTestDaemon(t)
				runWireScenarioBase(t, d)
				runWireVerbs(t, sp, file.Verbs)
			})
		})
	}
}

// TestNewestReleaseHasWireFixtures holds the release step: the commit that
// adds a release's notes also adds its wire fixtures.
func TestNewestReleaseHasWireFixtures(t *testing.T) {
	notes, err := filepath.Glob(filepath.Join("..", "..", "docs", "release-notes", "v*.md"))
	if err != nil || len(notes) == 0 {
		t.Fatalf("vacuous: no release notes found (%v)", err)
	}
	newest := ""
	for _, n := range notes {
		v := strings.TrimSuffix(filepath.Base(n), ".md")
		if newest == "" || releaseLess(newest, v) {
			newest = v
		}
	}
	if _, err := os.Stat(filepath.Join(wireFixtureDir, newest+".json")); err != nil {
		t.Fatalf("release %s has notes and no wire fixtures. Run: just wire-fixtures %s", newest, newest)
	}
}

func releaseLess(a, b string) bool {
	pa := strings.Split(strings.TrimPrefix(a, "v"), ".")
	pb := strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := range min(len(pa), len(pb)) {
		var x, y int
		_, _ = fmt.Sscan(pa[i], &x)
		_, _ = fmt.Sscan(pb[i], &y)
		if x != y {
			return x < y
		}
	}
	return len(pa) < len(pb)
}

func replayWireMessage(t *testing.T, m wireFixtureMessage, types map[string]any) {
	msg, err := ReadMessage(bytes.NewReader(m.Frame))
	if err != nil {
		t.Fatalf("this build cannot read the frame: %v", err)
	}
	if msg.Type != m.Type {
		t.Fatalf("frame type %d, recorded %d", msg.Type, m.Type)
	}
	if got := MessageTypeName(m.Type); got != m.Name {
		t.Fatalf("message type %d was %s and is now %s. Append new types at the end of the list", m.Type, m.Name, got)
	}
	if m.Payload == "" {
		return
	}
	rt, ok := wireFixtureType(m.Payload)
	if !ok {
		t.Fatalf("payload type %s is not in wireFixturePayloads. Map its old name to the type that replaced it", m.Payload)
	}
	got := reflect.New(rt)
	if err := msg.ParsePayload(got.Interface()); err != nil {
		t.Fatalf("this build cannot decode the %s payload: %v", m.Payload, err)
	}
	if problems := wireValueProblems("payload", wireNormal(t, m.Value), wireNormal(t, wireView(got.Elem()))); len(problems) > 0 {
		t.Errorf("this build lost values of the %s payload:\n%s", m.Payload, strings.Join(problems, "\n"))
	}
	old, _ := wireNormal(t, map[string]any{"root": m.Schema, "types": types}).(map[string]any)
	cur, _ := wireNormal(t, wireSchema(rt, map[string]any{})).(map[string]any)
	if problems := wireSchemaProblems(old, cur); len(problems) > 0 {
		t.Errorf("a %s payload this build sends no longer decodes as the release reads it:\n%s", m.Payload, strings.Join(problems, "\n"))
	}
}

func replayWireBinary(t *testing.T, b wireFixtureBinary) {
	msg, err := ReadMessage(bytes.NewReader(b.Frame))
	if err != nil {
		t.Fatalf("this build cannot read the frame: %v", err)
	}
	if msg.Type != b.Type || MessageTypeName(msg.Type) != b.Name {
		t.Fatalf("frame type %d (%s), recorded %d (%s)", msg.Type, MessageTypeName(msg.Type), b.Type, b.Name)
	}
	id, data, err := ParseBinaryPTYMessage(msg.Payload)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if id != b.PTY || !bytes.Equal(data, b.Data) {
		t.Fatalf("parsed pane %q and %q, recorded %q and %q", id, data, b.PTY, b.Data)
	}
}

const wireSession = "wire"

func runWireScenarioBase(t *testing.T, d *Daemon) *Session {
	t.Helper()
	repo := testutil.GitRepo(t)
	sess, err := d.manager.CreateSession(wireSession, &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if _, err := sess.AddDaemonWindowWith(NewWindowOptions{Title: "Window", Cwd: repo, Focus: true}, nil); err != nil {
		t.Fatalf("AddDaemonWindow: %v", err)
	}
	waitFor(t, "the session to report the branch and worktree of its folder", func() bool {
		info := sess.Info()
		return info.Branch == "main" && info.Worktree != nil
	})
	return sess
}

var wireVerbCalls = []string{
	fmt.Sprintf(`{"id":1,"verb":"hello","params":{"client":"wire-fixtures","version":"fixture","protocol":%d}}`, VerbProtocolVersion),
	`{"id":2,"verb":"list-sessions"}`,
	`{"id":3,"verb":"session-info","params":{"session":"wire"}}`,
	`{"id":4,"verb":"list-windows","params":{"session":"wire"}}`,
	`{"id":5,"verb":"get-window","params":{"session":"wire"}}`,
	`{"id":6,"verb":"list-workspaces","params":{"session":"wire"}}`,
	`{"id":7,"verb":"capture-pane","params":{"session":"wire"}}`,
	`{"id":8,"verb":"send-keys","params":{"session":"wire","keys":"true","literal":true}}`,
	`{"id":9,"verb":"set-agent-state","params":{"session":"wire","state":"working","harness":"fixture"}}`,
	`{"id":10,"verb":"get-agent-state","params":{"session":"wire"}}`,
	`{"id":11,"verb":"list-agents","params":{"session":"wire"}}`,
	`{"id":12,"verb":"read-agent-messages","params":{"session":"wire"}}`,
	`{"id":13,"verb":"get-note","params":{"session":"wire"}}`,
	`{"id":14,"verb":"list-clients"}`,
	`{"id":15,"verb":"list-verbs","params":{"verb":"hello"}}`,
	`{"id":16,"verb":"list-sessions","params":{"no_such_param":1}}`,
	`{"id":17,"verb":"no-such-verb"}`,
}

func runWireVerbs(t *testing.T, sp string, old []wireFixtureVerb) []wireFixtureVerb {
	t.Helper()
	pinWireMachineLoad(t)
	calls := wireVerbCalls
	if old != nil {
		calls = make([]string, len(old))
		for i, v := range old {
			calls[i] = v.Request
		}
	}
	c := dialVerb(t, sp)
	var out []wireFixtureVerb
	for i, line := range calls {
		resp := wireNormal(t, c.call(t, line)).(map[string]any)
		got := wireFixtureVerb{Request: line}
		if e, ok := resp["error"].(map[string]any); ok {
			got.Error, _ = e["code"].(string)
		} else {
			got.Result = wireShape(resp["result"])
		}
		out = append(out, got)
		if old == nil {
			continue
		}
		want := old[i]
		switch {
		case want.Error == ErrVerbUnknownVerb && got.Error == "":
			continue
		case want.Error != got.Error:
			t.Errorf("%s: the release answered error %q, this build %q", line, want.Error, got.Error)
		case want.Error == "":
			if problems := wireShapeProblems("result", wireNormal(t, want.Result), wireNormal(t, got.Result)); len(problems) > 0 {
				t.Errorf("%s: this build's answer lacks what the release answered:\n%s", line, strings.Join(problems, "\n"))
			}
		}
	}
	return out
}

func pinWireMachineLoad(t *testing.T) {
	c := &machineLoadCache
	c.Lock()
	at, load1, memPct, loadOK := c.at, c.load1, c.memPct, c.loadOK
	c.at, c.load1, c.memPct, c.loadOK = time.Now().Add(time.Hour), 1.5, 42, true
	c.Unlock()
	t.Cleanup(func() {
		c.Lock()
		c.at, c.load1, c.memPct, c.loadOK = at, load1, memPct, loadOK
		c.Unlock()
	})
}

func runWireScenario(t *testing.T, d *Daemon, sp string) {
	t.Helper()
	if sess := d.manager.GetSession(wireSession); sess != nil {
		if _, err := sess.AddDaemonWindow("Other", nil); err != nil {
			t.Logf("second window: %v", err)
		}
	}
	step := func(name string, fn func() error) {
		done := make(chan error, 1)
		go func() { done <- fn() }()
		select {
		case err := <-done:
			if err != nil {
				t.Logf("scenario step %s: %v", name, err)
			}
		case <-time.After(5 * time.Second):
			t.Logf("scenario step %s: no answer in 5s", name)
		}
	}

	a := NewTUIClient()
	t.Cleanup(func() { _ = a.Close() })
	step("connect", func() error { return a.Connect("fixture", 100, 30) })
	step("attach", func() error { _, err := a.AttachSession(wireSession, false, 100, 30); return err })
	a.OnRemoteCommand(func(p *RemoteCommandPayload) error {
		return a.SendCommandResult(p.RequestID, true, "done")
	})
	a.StartReadLoop()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("wire\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var pty string
	step("list", func() error { _, err := a.RefreshSessionList(); return err })
	step("create pty", func() (err error) { pty, err = a.CreatePTY("shell", "", 80, 24); return err })
	step("subscribe", func() error { return a.SubscribePTY(pty, 0, true, func([]byte) {}) })
	step("write", func() error { return a.WritePTY(pty, []byte("echo wire\r")) })
	step("resize pty", func() error { return a.ResizePTY(pty, 90, 25) })
	step("terminal state", func() error { _, err := a.GetTerminalState(pty, 100, 0); return err })
	step("history", func() error { _, err := a.ReadHistory(pty, 0, 10); return err })
	step("size", func() error { return a.NotifyTerminalSize(110, 32) })
	step("focus", func() error { return a.ReportHostFocus(true) })
	step("activity", func() error { a.ReportActivity(time.Now()); a.ReportUsed(time.Now()); return nil })
	step("graphics", func() error { return a.ReportGraphics(false, true, true) })
	step("theme", func() error { return a.ReportTheme(ClientThemePayload{Theme: "none"}) })
	step("read dir", func() error { _, err := a.ReadDir("", dir, 10, true); return err })
	step("watch dir", func() error { return a.WatchDir("", dir) })
	step("master layout", func() error { return a.SendMasterLayout(0, MasterLayoutState{Position: "left", Count: 1}, false) })
	step("sidebar", func() error { return a.SendSidebarVisibility(true, false, false) })
	step("scroll columns", func() error { return a.SendScrollColumns(0, nil) })
	step("lag", func() error {
		a.ReportPTYLag(pty)
		a.ReportPTYFrameDrawn(pty, 1)
		return a.ReportPTYGraphicsTaken(pty, 1)
	})
	step("cd at prompt", func() error { _, err := a.CdAtPrompt(pty, dir, false); return err })
	step("intent", func() error { return a.SendIntent("ToggleSidebar") })

	b := NewTUIClient()
	t.Cleanup(func() { _ = b.Close() })
	step("second connect", func() error { return b.Connect("fixture", 80, 24) })
	var state *SessionState
	step("second attach", func() (err error) { state, err = b.AttachSession(wireSession, false, 80, 24); return err })
	b.StartReadLoop()
	step("update state", func() error {
		if state == nil {
			return fmt.Errorf("no state from the attach")
		}
		return b.UpdateState(state)
	})
	step("layout tree", func() error {
		return b.SendLayoutTree(0, &SerializedBSPTree{}, map[int]string{}, 0)
	})
	step("second detach", func() error { return b.Detach() })
	_ = b.Close()

	c := NewTUIClient()
	t.Cleanup(func() { _ = c.Close() })
	step("other session", func() error { return a.CreateDetachedSession("other", 80, 24) })
	step("other connect", func() error { return c.Connect("fixture", 80, 24) })
	step("other attach", func() error { _, err := c.AttachSession("other", false, 80, 24); return err })
	c.StartReadLoop()
	step("kill other", func() error { return a.KillSessionByName("other") })

	v := dialVerb(t, sp)
	step("agent mail", func() error {
		return wireVerbError(callVerb(t, v, "send-agent-message", map[string]any{"session": wireSession, "to": "Other", "from": "Window", "text": "hello"}))
	})
	step("ask human", func() error {
		return wireVerbError(callVerb(t, v, "ask-human", map[string]any{"session": wireSession, "question": "Go on?", "options": []string{"yes", "no"}, "wait": false}))
	})

	step("unsubscribe", func() error { a.UnsubscribePTY(pty); return nil })
	step("close pty", func() error { return a.ClosePTY(pty) })
	time.Sleep(300 * time.Millisecond)
	d.Stop()
	time.Sleep(200 * time.Millisecond)
}

func wireVerbError(resp map[string]any) error {
	if e, ok := resp["error"]; ok && e != nil {
		return fmt.Errorf("%v", e)
	}
	return nil
}

func encodeWireFixtures(f wireFixtureFile) ([]byte, error) {
	var b bytes.Buffer
	field := func(name string, v any, last bool) error {
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "\t%q: %s", name, raw)
		if !last {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
		return nil
	}
	list := func(name string, n int, item func(int) any, last bool) error {
		fmt.Fprintf(&b, "\t%q: [", name)
		for i := range n {
			raw, err := json.Marshal(item(i))
			if err != nil {
				return err
			}
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString("\n\t\t")
			b.Write(raw)
		}
		b.WriteString("\n\t]")
		if !last {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
		return nil
	}
	b.WriteString("{\n")
	for _, err := range []error{
		field("version", f.Version, false),
		field("protocol", f.Protocol, false),
		field("verb_protocol", f.VerbProtocol, false),
		list("messages", len(f.Messages), func(i int) any { return f.Messages[i] }, false),
		list("binary", len(f.Binary), func(i int) any { return f.Binary[i] }, false),
		list("verbs", len(f.Verbs), func(i int) any { return f.Verbs[i] }, false),
	} {
		if err != nil {
			return nil, err
		}
	}
	names := make([]string, 0, len(f.Types))
	for n := range f.Types {
		names = append(names, n)
	}
	sort.Strings(names)
	b.WriteString("\t\"types\": {")
	for i, n := range names {
		raw, err := json.Marshal(f.Types[n])
		if err != nil {
			return nil, err
		}
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "\n\t\t%q: %s", n, raw)
	}
	b.WriteString("\n\t}\n}\n")
	return b.Bytes(), nil
}
