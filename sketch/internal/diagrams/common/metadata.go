package common

import (
	"tuios.dev/sketch/internal/js"
	"tuios.dev/sketch/internal/svg"
)

// Metadata holds a diagram title and its accessibility text.
type Metadata struct {
	Title string
	svg.Accessible
}

// Read consumes one metadata token if the next token matches a kind from this grammar.
func (m *Metadata) Read(r *Reader, title, accTitle, accDescr int) bool {
	switch r.Kind() {
	case title:
		m.Title = TitleValue(r.Take())
	case accTitle:
		m.AccTitle = AccTitleValue(r.Take())
	case accDescr:
		m.AccDescr = AccDescrValue(r.Take())
	default:
		return false
	}
	return true
}

// Resolve applies the fallback title and normalizes accessibility text for rendering.
func (m Metadata) Resolve(fallback string) Metadata {
	if m.Title == "" {
		m.Title = fallback
	}
	m.AccTitle = js.TrimStart(m.AccTitle)
	m.AccDescr = DedentDescription(m.AccDescr)
	return m
}
