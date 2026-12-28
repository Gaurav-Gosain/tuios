package transcriptview

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/transcript"
)

// ImageMax bounds the data of one image, decoded.
const ImageMax = 10 << 20

// ErrNoImage reports that the ID names no image this package can read.
var ErrNoImage = errors.New("transcriptview: no image with that id")

func imageType(t string) bool {
	switch t {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	}
	return false
}

// ReadImage reads the image of the entry with the given ID: its media type
// and its data.
func ReadImage(path, format, id string) (string, []byte, error) {
	return ReadImageWithOptions(path, id, Options{Format: format})
}

// ReadImageWithOptions keeps the same session and Pi branch as the conversation.
// Only embedded image data can be read. A URL or file name is never followed.
func ReadImageWithOptions(path, id string, opts Options) (string, []byte, error) {
	if opts.Format != "" && opts.Format != FormatClaude {
		if id == "" || len(id) > toolIDMax || !Known(opts.Format) {
			return "", nil, ErrNoImage
		}
		opts.After, opts.Before, opts.imageID = "", "", id
		opts.Limit = tailMax
		opts.Enough = func(entries []Entry) bool {
			for i := range entries {
				if entries[i].ID == id {
					return true
				}
			}
			return false
		}
		page, err := Read(path, opts)
		if err != nil {
			return "", nil, err
		}
		for i := range page.Entries {
			e := &page.Entries[i]
			if e.ID == id && e.Image != nil && e.raw != nil {
				return decodeImage(e.Image.MediaType, e.raw.encoded)
			}
		}
		return "", nil, ErrNoImage
	}
	offs, idxs, ok := strings.Cut(id, "-")
	if !ok {
		return "", nil, ErrNoImage
	}
	off, err := strconv.ParseInt(offs, 36, 64)
	if err != nil || off < 0 {
		return "", nil, ErrNoImage
	}
	idxs, subs, nested := strings.Cut(idxs, ".")
	idx, err := strconv.Atoi(idxs)
	if err != nil || idx < 0 {
		return "", nil, ErrNoImage
	}
	sub := -1
	if nested {
		if sub, err = strconv.Atoi(subs); err != nil || sub < 0 {
			return "", nil, ErrNoImage
		}
	}
	f, err := transcript.OpenRegular(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil, ErrNoFile
		}
		return "", nil, err
	}
	defer func() { _ = f.Close() }()
	if off > 0 {
		var nl [1]byte
		if _, err := f.ReadAt(nl[:], off-1); err != nil || nl[0] != '\n' {
			return "", nil, ErrNoImage
		}
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return "", nil, ErrNoImage
	}
	line, err := bufio.NewReaderSize(io.LimitReader(f, lineMax+1), 64<<10).ReadBytes('\n')
	defer clear(line)
	if len(line) > lineMax || err != nil && !errors.Is(err, io.EOF) {
		return "", nil, ErrNoImage
	}
	var rec struct {
		Type        string `json:"type"`
		IsSidechain bool   `json:"isSidechain"`
		IsMeta      bool   `json:"isMeta"`
		Message     struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if jsonx.Unmarshal(bytes.TrimSpace(line), &rec) != nil || rec.IsSidechain || rec.IsMeta ||
		rec.Type != "user" && rec.Type != "assistant" || len(rec.Message.Content) == 0 || rec.Message.Content[0] != '[' {
		return "", nil, ErrNoImage
	}
	var blocks []struct {
		imageBlock
		Content json.RawMessage `json:"content"`
	}
	if jsonx.Unmarshal(rec.Message.Content, &blocks) != nil || idx >= len(blocks) {
		return "", nil, ErrNoImage
	}
	b := blocks[idx].imageBlock
	if nested {
		inner := blocks[idx].Content
		if blocks[idx].Type != "tool_result" || len(inner) == 0 || inner[0] != '[' {
			return "", nil, ErrNoImage
		}
		var parts []imageBlock
		if jsonx.Unmarshal(inner, &parts) != nil || sub >= len(parts) {
			return "", nil, ErrNoImage
		}
		b = parts[sub]
	}
	if b.Type != "image" || b.Source.Type != "base64" {
		return "", nil, ErrNoImage
	}
	return decodeImage(b.Source.MediaType, b.Source.Data)
}

func decodeImage(media, encoded string) (string, []byte, error) {
	if !imageType(media) || encoded == "" || base64.StdEncoding.DecodedLen(len(encoded)) > ImageMax+2 {
		return "", nil, ErrNoImage
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) > ImageMax {
		return "", nil, ErrNoImage
	}
	return media, data, nil
}

type imageBlock struct {
	Type   string `json:"type"`
	Source struct {
		Type      string `json:"type"`
		MediaType string `json:"media_type"`
		Data      string `json:"data"`
	} `json:"source"`
}

func picture(role, toolID string, b jobj) Entry {
	e := Entry{Role: role, Kind: KindText, Text: "[image]", ToolID: cleanToolID(toolID)}
	if in := b.obj("inlineData"); in != nil {
		b = in
	}
	if src := b.obj("source"); src.str("type") == "base64" {
		b = src
	}
	media, data := b.str("mimeType", "media_type", "mime"), b.str("data")
	if uri, ok := strings.CutPrefix(b.str("image_url", "url"), "data:"); ok {
		media, data, _ = strings.Cut(uri, ";base64,")
	}
	if imageType(media) && data != "" && base64.StdEncoding.DecodedLen(len(data)) <= ImageMax+2 {
		e.Image = &Image{MediaType: media}
		e.raw = rawText(e.Text)
		e.raw.encoded = data
	}
	return e
}

func appendPictures(out []Entry, id string, parts []any) []Entry {
	n := 0
	for _, part := range parts {
		b := asObj(part)
		if b.str("type") != "input_image" && b.str("type") != "image" && b["inlineData"] == nil {
			continue
		}
		if e := picture(RoleTool, id, b); e.Image != nil {
			out = append(out, e)
			n++
			if n == resultImagesMax {
				break
			}
		}
	}
	return out
}
