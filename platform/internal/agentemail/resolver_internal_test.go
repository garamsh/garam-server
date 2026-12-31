package agentemail

import (
	"context"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
)

// asked is a resolver that keeps the names it was asked for.
type asked struct{ names []string }

func (a *asked) LookupTXT(_ context.Context, name string) ([]string, error) {
	a.names = append(a.names, name)
	return nil, nil
}

func (a *asked) LookupCNAME(_ context.Context, name string) (string, error) {
	a.names = append(a.names, name)
	return "", nil
}

func (a *asked) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	a.names = append(a.names, name)
	return nil, nil
}

func TestLook_AsksForFullyQualifiedNames(t *testing.T) {
	d := Domain{Name: "acme.example", Receives: true, Records: Records{
		Signing:   []Record{{Type: RecordCNAME, Name: "key._domainkey.acme.example"}},
		Receiving: []Record{{Type: RecordMX, Name: "acme.example."}},
	}}
	var r asked

	look(t.Context(), &r, d, nil)

	assert.Equal(t, []string{"_garam.acme.example.", "key._domainkey.acme.example.", "acme.example."}, r.names)
}
