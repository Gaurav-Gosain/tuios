package session

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func previewGone(ctx context.Context, path string) (map[string]any, bool) {
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return nil, false
	}
	dir := filepath.Dir(path)
	for {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			break
		}
		up := filepath.Dir(dir)
		if up == dir {
			return nil, false
		}
		dir = up
	}
	if _, _, root, ok := gitstate.Locate(dir); !ok || root == "" {
		return nil, false
	}
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return nil, false
	}
	rel = filepath.ToSlash(rel)
	safe := []string{"--literal-pathspecs", "-c", "core.fsmonitor=false", "-c", "core.quotePath=false"}
	kind, err := review.Git(ctx, dir, nil, append(safe, "cat-file", "-t", "HEAD:./"+rel)...)
	if err != nil || strings.TrimSpace(kind) != "blob" {
		return nil, false
	}
	diff, err := review.GitHead(ctx, dir, nil, previewDiffMax, append(safe, "diff", "--no-color", "--no-ext-diff", "--no-textconv", "HEAD", "--", rel)...)
	if err != nil {
		return nil, false
	}
	return map[string]any{"path": path, "name": filepath.Base(path), "kind": "text", "details": true, "git": "removed", "diff": strings.ToValidUTF8(diff, "")}, true
}
