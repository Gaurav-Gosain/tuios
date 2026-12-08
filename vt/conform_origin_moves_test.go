package vt_test

import "testing"

// In origin mode a row or a column in a cursor address counts from the margin
// and stops at the opposite margin. HVP, CHA, HPA, HPR, VPA and VPR follow the
// same rule as CUP, and a movement on one axis keeps the other.
func TestConform_OriginModeAbsoluteMoves(t *testing.T) {
	const (
		rows = "\x1b[2;3r\x1b[?6h"
		cols = "\x1b[?69h\x1b[3;5s\x1b[?6h"
	)
	runConform(t, []conformCase{
		{
			name:   "CUP counts from the top margin",
			in:     rows + "\x1b[2;3H",
			cursor: "2,2",
		},
		{
			name:   "HVP counts from the top margin",
			in:     rows + "\x1b[2;3f",
			cursor: "2,2",
		},
		{
			name:   "HVP stops at the bottom margin",
			in:     rows + "\x1b[9;9f",
			cursor: "5,2",
		},
		{
			name:   "HVP counts from the left margin",
			in:     cols + "\x1b[2;2f",
			cursor: "3,1",
		},
		{
			name:   "HVP with zero parameters goes home",
			in:     rows + "\x1b[2;3H\x1b[0;0f",
			cursor: "0,1",
		},
		{
			name:   "HPA keeps the row",
			in:     rows + "\x1b[4`",
			cursor: "3,1",
		},
		{
			name:   "HPR keeps the row",
			in:     rows + "\x1b[2a",
			cursor: "2,1",
		},
		{
			name:   "CHA keeps the row",
			in:     rows + "\x1b[4G",
			cursor: "3,1",
		},
		{
			name:   "CHA counts from the left margin",
			in:     cols + "\x1b[2G",
			cursor: "3,0",
		},
		{
			name:   "HPA counts from the left margin and stops at the right one",
			in:     cols + "\x1b[9`",
			cursor: "4,0",
		},
		{
			name:   "HPR stops at the right margin",
			in:     cols + "\x1b[9a",
			cursor: "4,0",
		},
		{
			name:   "VPA keeps the column",
			in:     cols + "\x1b[2d",
			cursor: "2,1",
		},
		{
			name:   "VPR keeps the column",
			in:     cols + "\x1b[e",
			cursor: "2,1",
		},
		{
			name:   "VPA counts from the top margin and stops at the bottom one",
			in:     rows + "\x1b[9d",
			cursor: "0,2",
		},
		{
			name:   "VPR stops at the bottom margin",
			in:     rows + "\x1b[9e",
			cursor: "0,2",
		},
		{
			name:   "without origin mode HVP counts from the first row",
			in:     "\x1b[2;3r\x1b[4;3f",
			cursor: "2,3",
		},
		{
			name:   "without origin mode HPA keeps a row outside the region",
			in:     "\x1b[2;3r\x1b[4;1H\x1b[3`",
			cursor: "2,3",
		},
		{
			name:   "without origin mode VPA goes outside the region",
			in:     "\x1b[2;3r\x1b[4d",
			cursor: "0,3",
		},
		{
			name:   "without origin mode CHA ignores the left margin",
			in:     "\x1b[?69h\x1b[3;5s\x1b[2G",
			cursor: "1,0",
		},
	})
}
