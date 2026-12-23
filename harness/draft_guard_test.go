package harness

import "testing"

func TestCodexKeepsDraftAboveFaintMarker(t *testing.T) {
	r := testRegistry(t)

	tail := []string{
		"› rm -rf /tmp/user-draft-not-ready",
		"  still editing this command",
		"› faint hint line in footer",
	}

	shown := []string{
		"› rm -rf /tmp/user-draft-not-ready",
		"  still editing this command",
		"›",
	}
	draft, known := r.BoxDraft("codex", tail, shown)
	if !known || !draft {
		t.Errorf("BoxDraft(codex) reported draft=%v known=%v for a screen containing a live user draft above a faint '›' line (expected draft=true, known=true)", draft, known)
	}
}

func TestDialogBehindHigherPriorityState(t *testing.T) {
	m, err := parseManifest("demo-agent.toml", []byte(`schema_version = 1
id = "demo-agent"
[detect]
comm = ["demo-agent"]
[screen]
enabled = true
[[screen.rule]]
state = "working"
priority = 20
all = ["Running"]
[[screen.rule]]
state = "needs_input"
priority = 10
all = ["Allow once"]
[prompt_box]
region = "tail"
marker = "^›"
empty = ['›$']
`))
	if err != nil {
		t.Fatal(err)
	}
	r := &Registry{manifests: []*Manifest{m}}
	tail := []string{"Running", "Allow once", "›"}
	if state, _, _ := r.Classify(m.ID, tail); state != "working" {
		t.Fatalf("state = %q, want working", state)
	}
	if got := r.ReadBox(m.ID, tail, nil, 0); !got.Form || got.Known {
		t.Errorf("ReadBox missed the permission rule: %+v", got)
	}
	if got := r.ReadMailBox(m.ID, tail, nil, 0); !got.Form || got.Known {
		t.Errorf("ReadMailBox missed the permission rule above the marker: %+v", got)
	}
}
