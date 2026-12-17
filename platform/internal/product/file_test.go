package product_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/product"
)

func TestUpload_Valid(t *testing.T) {
	ok := func(name string, n int) product.Upload {
		return product.Upload{Name: name, Data: []byte(strings.Repeat("x", n))}
	}
	got, err := ok("  brief.PDF ", 3).Valid()
	assert.NoError(t, err)
	assert.Equal(t, "brief.PDF", got.Name)
	assert.Equal(t, "application/pdf", got.MediaType, "the type is the extension's, whatever its case")
	got, err = ok("sheet.xlsx", 1).Valid()
	assert.NoError(t, err)
	assert.Equal(t, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", got.MediaType)
	got, err = (product.Upload{Name: "a.txt", MediaType: "text/html", Data: []byte("x")}).Valid()
	assert.NoError(t, err)
	assert.Equal(t, "text/plain", got.MediaType, "a type the sender claims is not the one kept")

	for name, c := range map[string]struct {
		u    product.Upload
		want error
	}{
		"empty name":      {ok("  ", 1), product.ErrFileName},
		"path":            {ok("a/b.txt", 1), product.ErrFileName},
		"backslash":       {ok(`a\b.txt`, 1), product.ErrFileName},
		"control":         {ok("a\x00b.txt", 1), product.ErrFileName},
		"long name":       {ok(strings.Repeat("n", 201)+".txt", 1), product.ErrFileName},
		"empty bytes":     {ok("a.txt", 0), product.ErrFileEmpty},
		"over 8 MiB":      {ok("a.txt", product.MaxFileBytes+1), product.ErrFileSize},
		"no extension":    {ok("a", 1), product.ErrFileType},
		"a program":       {ok("run.exe", 1), product.ErrFileType},
		"a page":          {ok("page.html", 1), product.ErrFileType},
		"a script":        {ok("run.sh", 1), product.ErrFileType},
		"only a dot name": {ok(".txt.exe", 1), product.ErrFileType},
	} {
		_, err := c.u.Valid()
		assert.ErrorIs(t, err, c.want, name)
	}
	_, err = ok("a.txt", product.MaxFileBytes).Valid()
	assert.NoError(t, err, "8 MiB exactly")
}

func TestPromotion_ValidKindAndDuration(t *testing.T) {
	p := product.Promotion{Title: "T", Summary: "S"}
	got, err := p.Valid()
	assert.NoError(t, err)
	assert.Equal(t, product.KindOther, got.Kind, "no kind is other")

	p.Kind, p.DurationHours = product.KindOps, product.MaxDurationHours
	_, err = p.Valid()
	assert.NoError(t, err)
	p.Kind = "food"
	_, err = p.Valid()
	assert.ErrorIs(t, err, product.ErrKind)
	p.Kind, p.DurationHours = product.KindOps, product.MaxDurationHours+1
	_, err = p.Valid()
	assert.ErrorIs(t, err, product.ErrDuration)
	p.DurationHours = -1
	_, err = p.Valid()
	assert.ErrorIs(t, err, product.ErrDuration)
}
