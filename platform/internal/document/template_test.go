package document_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/cowork"
)

// Test_Template_RefusesAPageGaramKeepsAndATrashedTemplate holds the two
// refusals of ADR-0436 that a page's own state settles.
func Test_Template_RefusesAPageGaramKeepsAndATrashedTemplate(t *testing.T) {
	_, err := document.SaveAsTemplate(document.Node{Kind: document.NodePage, Reserved: document.ReservedMemory})
	assert.ErrorIs(t, err, cowork.ErrTemplate)

	gone := time.Now()
	_, err = document.SaveAsTemplate(document.Node{Kind: document.NodePage, TrashedAt: &gone})
	assert.ErrorIs(t, err, cowork.ErrTemplate, "a page in the trash")

	sheet := cowork.NewSheet()
	sheet.AsTemplate = true
	trashed := time.Now()
	_, err = document.StartFrom(document.Node{Kind: document.NodePage, Sheet: &sheet, TrashedAt: &trashed}, "", "")
	assert.ErrorIs(t, err, cowork.ErrTemplate)
}
