package transcriptview

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestToolPictures(t *testing.T) {
	for _, tc := range []struct{ format, record string }{
		{FormatCodex, `{"type":"response_item","payload":{"type":"function_call_output","call_id":"p","output":[{"type":"input_image","image_url":"data:image/png;base64,Ymx1ZQ=="}]}}`},
		{FormatCursor, `{"role":"user","message":{"content":[{"type":"tool_result","tool_use_id":"p","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"Ymx1ZQ=="}}]}]}}`},
		{FormatPi, piTestHeader + `{"type":"message","id":"x","message":{"role":"toolResult","toolCallId":"p","content":[{"type":"image","mimeType":"image/png","data":"Ymx1ZQ=="}]}}`},
		{FormatGemini, `{"type":"gemini","id":"g","toolCalls":[{"name":"read_file","id":"p","status":"success","result":[{"inlineData":{"mimeType":"image/png","data":"Ymx1ZQ=="}}]}]}`},
		{FormatQwen, `{"type":"tool_result","message":{"parts":[{"functionResponse":{"id":"p","parts":[{"inlineData":{"mimeType":"image/png","data":"Ymx1ZQ=="}}]}}]}}`},
	} {
		t.Run(tc.format, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "sample.jsonl")
			if err := os.WriteFile(path, []byte(tc.record+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			p, err := Read(path, Options{Format: tc.format})
			if err != nil || len(p.Entries) < 2 {
				t.Fatalf("page %+v, %v", p, err)
			}
			e := p.Entries[len(p.Entries)-1]
			if e.Image == nil || e.ToolID != "p" || e.Role != RoleTool {
				t.Fatal(e)
			}
			if wire, err := json.Marshal(p); err != nil || bytes.Contains(wire, []byte("Ymx1ZQ==")) {
				t.Fatal("image bytes in page")
			}
			media, data, err := ReadImage(path, tc.format, e.ID)
			if err != nil || string(data) != "blue" || media != "image/png" {
				t.Fatal(media, string(data), err)
			}
			if _, _, err := ReadImage(path, tc.format, p.Entries[0].ID); err != ErrNoImage {
				t.Fatal(err)
			}
		})
	}
}
