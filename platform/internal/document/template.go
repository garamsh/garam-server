package document

import (
	"cmp"
	"slices"

	"github.com/garamsh/garam/lib/cowork"
)

// IsTemplate says the page is a template (garam ADR-0436): one that no
// list of pages holds, that holds no pages and that tells nobody.
func (n Node) IsTemplate() bool { return n.Sheet != nil && n.Sheet.AsTemplate }

// SaveAsTemplate drafts the template saved from src: a top page with
// its kind, title, body and property definitions and nothing else. A
// file, a page garam keeps and one in the trash are not saved.
func SaveAsTemplate(src Node) (NodeDraft, error) {
	if src.Kind == NodeFile || src.Reserved != "" || src.TrashedAt != nil {
		return NodeDraft{}, cowork.ErrTemplate
	}
	sheet := definitionsOf(src.Sheet)
	sheet.AsTemplate = true
	return NodeDraft{Kind: src.Kind, Title: src.Title, Body: &src.Body, Sheet: &sheet, Quiet: true, Outside: src.Outside}, nil
}

// StartFrom drafts the page started from the template tpl, under parent
// after after: its title, body and definitions, without the mark.
func StartFrom(tpl Node, parent, after string) (NodeDraft, error) {
	if !tpl.IsTemplate() || tpl.TrashedAt != nil {
		return NodeDraft{}, cowork.ErrTemplate
	}
	d := NodeDraft{Parent: parent, After: after, Kind: tpl.Kind, Title: tpl.Title, Body: &tpl.Body, Quiet: true, Outside: tpl.Outside}
	if len(tpl.Sheet.Properties) > 0 || len(tpl.Sheet.Own) > 0 {
		sheet := definitionsOf(tpl.Sheet)
		d.Sheet = &sheet
	}
	return d, nil
}

// definitionsOf is a new sheet with from's property definitions, those
// of its children and its own.
func definitionsOf(from *cowork.Sheet) cowork.Sheet {
	sheet := cowork.NewSheet()
	if from != nil {
		sheet.Properties = append(sheet.Properties, from.Properties...)
		sheet.Own = slices.Clone(from.Own)
	}
	return sheet
}

// SortTemplates orders templates as their list does, by title and then
// by ID.
func SortTemplates(templates []Node) {
	slices.SortFunc(templates, func(a, b Node) int {
		return cmp.Or(cmp.Compare(a.Title, b.Title), cmp.Compare(a.ID, b.ID))
	})
}
