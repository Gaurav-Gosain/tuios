package main

import "testing"

func TestShipCommitStagedFlag(t *testing.T) {
	cmd := newShipCommitCommand()
	if staged, err := cmd.Flags().GetBool("staged"); err != nil || staged {
		t.Fatal(staged, err)
	}
	if err := cmd.ParseFlags([]string{"--staged"}); err != nil {
		t.Fatal(err)
	}
	if staged, err := cmd.Flags().GetBool("staged"); err != nil || !staged {
		t.Fatal(staged, err)
	}
}
