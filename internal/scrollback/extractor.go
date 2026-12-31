package scrollback

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
)

// JSONBlock represents a JSON object or array found in command output.
type JSONBlock struct {
	Name   string // description (e.g., "object" or "array")
	Pretty string // pretty-printed JSON
	Raw    string // raw JSON string
}

// PathBlock represents a file path or URL found in command output.
type PathBlock struct {
	Raw   string
	Path  string
	Line  int // extracted line number, 0 if none
	Col   int // extracted column number, 0 if none
	IsURL bool
}

// ExtractJSON finds valid JSON objects and arrays in the output text using bracket matching.
func ExtractJSON(output string) []JSONBlock {
	var blocks []JSONBlock
	if !utf8.ValidString(output) {
		output = string([]rune(output))
	}
	for i := 0; i < len(output); i++ {
		open := strings.IndexAny(output[i:], "{[")
		if open < 0 {
			break
		}
		i += open
		if !mayOpenJSON(output[i:]) {
			continue
		}
		var value json.RawMessage
		if json.NewDecoder(strings.NewReader(output[i:])).Decode(&value) != nil {
			continue
		}
		raw := string(value)
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, value, "", "  "); err != nil {
			continue
		}

		name := "object"
		if raw[0] == '[' {
			name = "array"
		}

		blocks = append(blocks, JSONBlock{
			Name:   name,
			Pretty: pretty.String(),
			Raw:    raw,
		})

		i += len(raw) - 1
	}

	return blocks
}

func mayOpenJSON(s string) bool {
	next := strings.TrimLeft(s[1:], " \t\r\n")
	if next == "" {
		return false
	}
	if s[0] == '{' {
		return next[0] == '"' || next[0] == '}'
	}
	return strings.IndexByte("[{\"-0123456789tfn]", next[0]) >= 0
}

var pathRegex = lazyre.New(
	`(?:` +
		`https?://[^\s"'<>]+|` +
		`/[^\s"'<>:]+(?::\d+(?::\d+)?)?|` +
		`\.{1,2}/[^\s"'<>:]+(?::\d+(?::\d+)?)?` +
		`)`,
)

var lineColRegex = lazyre.New(`:(\d+)(?::(\d+))?$`)

// ExtractPaths finds file paths and URLs in the output text.
func ExtractPaths(output string) []PathBlock {
	matches := pathsIn(output)
	if len(matches) == 0 {
		return nil
	}

	seen := make(map[string]bool)
	var blocks []PathBlock

	for _, raw := range matches {
		if seen[raw] {
			continue
		}
		seen[raw] = true

		isURL := strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://")

		path := raw
		line, col := 0, 0

		if !isURL {
			if loc := lineColRegex().FindStringSubmatchIndex(raw); loc != nil {
				path = raw[:loc[0]]
				if loc[2] >= 0 {
					line = parseInt(raw[loc[2]:loc[3]])
				}
				if loc[4] >= 0 {
					col = parseInt(raw[loc[4]:loc[5]])
				}
			}
		}

		blocks = append(blocks, PathBlock{
			Raw:   raw,
			Path:  path,
			Line:  line,
			Col:   col,
			IsURL: isURL,
		})
	}

	return blocks
}

func pathsIn(output string) []string {
	const ends = " \t\n\f\r\"'<>"
	var matches []string
	for {
		slash := strings.IndexByte(output, '/')
		if slash < 0 {
			return matches
		}
		word := output[strings.LastIndexAny(output[:slash], ends)+1:]
		if end := strings.IndexAny(word, ends); end >= 0 {
			word, output = word[:end], word[end:]
		} else {
			output = ""
		}
		matches = append(matches, pathRegex().FindAllString(word, -1)...)
	}
}

func parseInt(s string) int {
	n := 0
	for _, b := range s {
		if b >= '0' && b <= '9' {
			n = n*10 + int(b-'0')
		}
	}
	return n
}
