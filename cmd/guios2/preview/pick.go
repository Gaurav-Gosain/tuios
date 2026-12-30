package preview

import (
	"encoding/json"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/webpreview"
)

// PickCode returns the JavaScript call that finds the element at normalized
// viewport fractions x and y (0 to 1), shared with internal/webpreview.
func PickCode(x, y float64) string {
	return webpreview.PickCode(x, y)
}

// ParsePickResult decodes the value returned by browser.Page.Eval(PickCode).
func ParsePickResult(raw any) (PageElement, bool) {
	if raw == nil {
		return PageElement{}, false
	}
	var b []byte
	switch v := raw.(type) {
	case string:
		v = strings.TrimSpace(v)
		if v == "" || v == "null" || v == "undefined" {
			return PageElement{}, false
		}
		b = []byte(v)
	case []byte:
		b = v
	default:
		var err error
		b, err = json.Marshal(v)
		if err != nil {
			return PageElement{}, false
		}
	}
	var got struct {
		Role     string     `json:"role"`
		Words    string     `json:"words"`
		Selector string     `json:"selector"`
		Path     string     `json:"path"`
		Width    int        `json:"width"`
		Height   int        `json:"height"`
		Box      [4]float64 `json:"box"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		return PageElement{}, false
	}
	if got.Selector == "" && got.Words == "" && got.Role == "" {
		return PageElement{}, false
	}
	if got.Path == "" {
		got.Path = "/"
	}
	return PageElement{
		ID:       got.Selector,
		Role:     got.Role,
		Words:    got.Words,
		Selector: got.Selector,
		Path:     got.Path,
		Width:    got.Width,
		Height:   got.Height,
		Box:      got.Box,
	}, true
}
