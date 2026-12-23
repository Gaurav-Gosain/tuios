package session

import (
	"errors"
	"os"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// Only the access writer moves the old snapshot. An older daemon reads just
// access.json, so a side file alone cannot protect a downgrade after a failed
// removal. Renaming needs no new file data even when the disk is full.
func protectRevocations(path string, data []byte, marker string) {
	var current, old []*accessRecord
	previous, err := os.ReadFile(path)
	if err != nil || jsonx.Unmarshal(previous, &old) != nil || jsonx.Unmarshal(data, &current) != nil {
		return
	}
	live := make(map[string]bool)
	for _, r := range current {
		if r != nil && r.State == AccessAllowed {
			live[r.ID] = true
		}
	}
	denied := make(map[string]bool)
	for _, r := range old {
		if r != nil && r.State == AccessAllowed && !live[r.ID] {
			denied[r.ID] = true
		}
	}
	if len(denied) == 0 {
		return
	}
	if err := os.Rename(path, path+".revoked"); err == nil {
		LogError("TUIOS moved the old access list to %s.revoked. Check the disk before restarting.", path)
		return
	}
	if marker != "" && atomicfile.WritePrivate(marker, mustJSON(denied), true) == nil {
		LogError("TUIOS recorded revoked access in %s. Repair the state directory before downgrading or rebooting.", marker)
		return
	}
	LogError("TUIOS cannot save revoked access. Repair the disk before restarting.")
}

// The socket directory can remain writable when the state volume is read-only.
// The marker only denies exact grant IDs. A fresh grant always has a new ID.
func readRevocations(marker string) (map[string]bool, error) {
	if marker == "" {
		return nil, nil
	}
	data, err := os.ReadFile(marker)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var denied map[string]bool
	err = jsonx.Unmarshal(data, &denied)
	return denied, err
}
