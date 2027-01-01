// Package memory is a mail service's names held in memory, for tests.
package memory

import (
	"context"
	"sync"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam/lib/errorx"
)

// ReceivingHost is where this service takes email.
const ReceivingHost = "inbound.mail.test"

// Domains implements agentemail.Domains.
type Domains struct {
	mu    sync.Mutex
	names map[string]bool // whether the service sees its records
}

var _ agentemail.Domains = (*Domains)(nil)

// New answers a service told of no name.
func New() *Domains { return &Domains{names: map[string]bool{}} }

// Add implements agentemail.Domains.
func (d *Domains) Add(_ context.Context, name string) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, there := d.names[name]
	if !there {
		d.names[name] = false
	}
	return !there, nil
}

// Records implements agentemail.Domains.
func (d *Domains) Records(_ context.Context, name string) (agentemail.Records, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, there := d.names[name]; !there {
		return agentemail.Records{}, errorx.New(errorx.KindNotFound, "the service was not told of this name")
	}
	return agentemail.Records{
		Signing: []agentemail.Record{{
			Type: agentemail.RecordCNAME, Name: "sign._domainkey." + name, Value: "sign.mail.test",
		}},
		Receiving: []agentemail.Record{{Type: agentemail.RecordMX, Name: name, Value: ReceivingHost, Priority: 10}},
	}, nil
}

// Seen implements agentemail.Domains.
func (d *Domains) Seen(_ context.Context, name string) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.names[name], nil
}

// Remove implements agentemail.Domains.
func (d *Domains) Remove(_ context.Context, name string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.names, name)
	return nil
}

// See makes the service see the records of a name it was told of.
func (d *Domains) See(name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, there := d.names[name]; there {
		d.names[name] = true
	}
}

// Has reports whether the service was told of the name.
func (d *Domains) Has(name string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, there := d.names[name]
	return there
}
