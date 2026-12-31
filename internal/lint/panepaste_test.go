package lint

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var paneWriterDirs = []string{"internal/app", "internal/input", "internal/session", "cmd/guios", "cmd/guios2"}

var paneWriters = []string{"Paste", "PasteIntoWindow", "SendInput", "SendToWindow", "TMLPaste", "WriteSidebarSession", "herdrSend", "typeCommandLine", "writeAtPrompt", "writeExpecting"}

var pathQuoters = []string{"quoteFor", "quotePaths", "quoteRunArgs", "CdLine", "cdLine", "pathPickerText", "CommandLine"}

var writesNoPath = map[string]string{
	"internal/app/cockpit_artifacts.go:CockpitArtifactPaste":           "text the person pasted",
	"internal/app/cockpit_kanban.go:CockpitNewCardPaste":               "text the person pasted",
	"internal/app/cockpit_spawn.go:CockpitSpawnPaste":                  "text the person pasted",
	"internal/app/inbox_approvals_ext.go:InboxReasonPaste":             "text the person pasted",
	"internal/app/inbox_peek.go:InboxPeekPaste":                        "text the person pasted",
	"internal/app/inbox_select.go:InboxSelectType":                     "text the person pasted",
	"internal/app/paste_buffers.go:PasteIntoFocused":                   "text the person pasted",
	"internal/app/paste_buffers.go:PasteIntoWindow":                    "text the person pasted",
	"internal/app/session.go:SendInputToDaemon":                        "input that a caller already wrote",
	"internal/app/sidebar_session.go:PasteSidebarSession":              "text the person pasted",
	"internal/app/tml.go:TMLPaste":                                     "text the person pasted",
	"internal/app/tml_pane_view.go:paste":                              "text the person pasted",
	"internal/app/transfers_dialog.go:pasteDropText":                   "text the person pasted, or paths that quotePaths wrote",
	"cmd/guios/multifocus.go:mirrorPaste":                              "text the person pasted",
	"cmd/guios2/term/multifocus.go:mirrorPaste":                        "text the person pasted",
	"internal/app/inbox_reply_image.go:composerPasteCmd":               "text of the reply box, which no pane reads yet",
	"internal/app/inbox_reply_image.go:applyReplyImage":                "text of the reply box, which no pane reads yet",
	"internal/app/paste_buffers.go:handlePasteBufferFetched":           "a paste buffer",
	"internal/session/verb_buffers.go:verbPasteBuffer":                 "a paste buffer",
	"internal/app/daemon_wiring.go:reportPaneFocus":                    "a focus report",
	"internal/session/client_focus.go:reportHostFocus":                 "a focus report",
	"internal/session/viewer_focus.go:setViewerFocusLocked":            "a focus report",
	"internal/app/dnd.go:dndSend":                                      "a drag and drop report",
	"internal/app/dnd.go:dndSendData":                                  "a drag and drop report",
	"internal/app/hints.go:runHint":                                    "text the person picked on the screen, as a copy of it",
	"cmd/guios2/term/copy.go:copyEffect":                               "text the person picked on the screen, as a copy of it",
	"internal/app/os_tape_executor.go:SendToWindow":                    "keys of a tape or a script",
	"internal/app/os_tape_executor.go:startRemoteSendKeys":             "keys of a tape or a script",
	"cmd/guios/tapes.go:tapeStep":                                      "keys of a tape or a script",
	"internal/app/run_anything.go:typeCommandLine":                     "a line that typeProgramLine quoted",
	"internal/app/run_anything.go:seedAdoptedWindows":                  "a line that typeProgramLine quoted",
	"internal/app/sidebar_session.go:WriteSidebarSession":              "keys or a mouse report",
	"internal/input/key_release.go:forwardKeyReleaseToFocused":         "keys or a mouse report",
	"internal/input/keyboard_terminal.go:typeIntoPane":                 "keys or a mouse report",
	"internal/input/keyboard_terminal.go:typeIntoRailPane":             "keys or a mouse report",
	"internal/input/mouse.go:sendMouseToWindow":                        "keys or a mouse report",
	"internal/input/pointer_capture.go:sendCaptured":                   "keys or a mouse report",
	"internal/input/prefix_routing.go:forwardKeyToFocusedWindow":       "keys or a mouse report",
	"internal/input/prefix_tree_actions.go:registerPrefixTreeHandlers": "keys or a mouse report",
	"cmd/guios/multifocus.go:mirrorText":                               "keys or a mouse report",
	"cmd/guios2/term/multifocus.go:mirrorText":                         "keys or a mouse report",
	"internal/input/scrollback_browser.go:HandleScrollbackBrowserKey":  "a command line that ran in the pane before",
	"cmd/guios/scrollback.go:scrollbackKey":                            "a command line that ran in the pane before",
	"cmd/guios2/term/scrollback.go:scrollbackDialog":                   "a command line that ran in the pane before",
	"internal/session/agent_resume.go:typeResumeAs":                    "a line of plain words, or one that names a script file",
	"internal/session/program_resume_restore.go:typeProgramResume":     "a line of plain words, or one that names a script file",
	"internal/session/herdr_api.go:herdrPaneSend":                      "text or keys that a caller sends as they are",
	"internal/session/herdr_api.go:herdrAgentSendKeys":                 "text or keys that a caller sends as they are",
	"internal/session/verb_handlers.go:verbSendText":                   "text or keys that a caller sends as they are",
	"internal/session/daemon_native.go:writeKeysToWindow":              "text or keys that a caller sends as they are",
	"internal/session/verb_layout_template.go:loadLayoutTemplate":      "the command line of a layout file, as the person wrote it",
}

// TestAPathReachesAPaneThroughPastequote: a file name can hold quotes, a ;
// or a $, and each shell reads them in its own way. A function that writes to a
// pane calls pastequote, or one of the helpers that do. One that writes no path
// of its own is in writesNoPath with what it writes.
func TestAPathReachesAPaneThroughPastequote(t *testing.T) {
	root := repoRoot(t)
	seen := map[string]bool{}
	for _, dir := range paneWriterDirs {
		eachGoFile(t, filepath.Join(root, dir), func(path string, file *ast.File) {
			rel, _ := filepath.Rel(root, path)
			for _, key := range paneWritesWithoutQuoting(filepath.ToSlash(rel), file) {
				seen[key] = true
				if writesNoPath[key] == "" {
					t.Errorf("%s writes to a pane without pastequote. Quote a path or a word with "+
						"pastequote.Path or pastequote.Word. If it writes neither, add it to writesNoPath with what it writes", key)
				}
			}
		})
	}
	for key := range writesNoPath {
		if !seen[key] {
			t.Errorf("%s is in writesNoPath and writes to no pane now. Remove it", key)
		}
	}
}

// TestOnlyOnePlaceQuotesForAShell: a second quoting function is right for one
// shell and wrong for the next one.
func TestOnlyOnePlaceQuotesForAShell(t *testing.T) {
	root := repoRoot(t)
	for _, dir := range append([]string{"pkg/applist"}, paneWriterDirs...) {
		eachGoFile(t, filepath.Join(root, dir), func(path string, file *ast.File) {
			ast.Inspect(file, func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if s, err := strconv.Unquote(lit.Value); err == nil && s == `'\''` {
						t.Errorf("%s quotes for a shell by itself. Use pastequote for a pane and shquote for sh", path)
					}
				}
				return true
			})
		})
	}
}

func TestPaneWriteLintCatchesARawPath(t *testing.T) {
	for src, want := range map[string]int{
		`func (a *App) drop(p string) { a.term.Paste(p) }`:                                      1,
		`func (a *App) drop(p string) { go func() { a.term.Send([]byte(p + " ")) }() }`:         1,
		`func (d *Daemon) drop(pty *PTY, p string) { _, _ = pty.Write([]byte(p)) }`:             1,
		`func (a *App) drop(p string) { text, _ := pastequote.Path(d, p); a.term.Paste(text) }`: 0,
		`func (a *App) drop(p string) { a.prog.Send(dropMsg{p}) }`:                              0,
	} {
		file, err := parser.ParseFile(token.NewFileSet(), "x.go", "package x\n"+src, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(paneWritesWithoutQuoting("x.go", file)); got != want {
			t.Errorf("%d functions found in %s, want %d", got, src, want)
		}
	}
}

func eachGoFile(t *testing.T, dir string, visit func(path string, file *ast.File)) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		visit(path, file)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func paneWritesWithoutQuoting(rel string, file *ast.File) (found []string) {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		writes, quotes := false, false
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			name, on := calledName(call)
			switch {
			case on == "pastequote" || slices.Contains(pathQuoters, name):
				quotes = true
			case slices.Contains(paneWriters, name) && on != "fileops":
				writes = true
			case (name == "Send" || name == "Write" && on == "pty") && len(call.Args) == 1 && isByteSlice(call.Args[0]):
				writes = true
			}
			return true
		})
		if writes && !quotes {
			found = append(found, rel+":"+fn.Name.Name)
		}
	}
	return found
}

func calledName(call *ast.CallExpr) (name, on string) {
	switch f := call.Fun.(type) {
	case *ast.Ident:
		return f.Name, ""
	case *ast.SelectorExpr:
		switch x := f.X.(type) {
		case *ast.Ident:
			on = x.Name
		case *ast.SelectorExpr:
			on = x.Sel.Name
		}
		return f.Sel.Name, on
	}
	return "", ""
}

func isByteSlice(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	at, ok := call.Fun.(*ast.ArrayType)
	if !ok {
		return false
	}
	id, ok := at.Elt.(*ast.Ident)
	return ok && id.Name == "byte"
}
