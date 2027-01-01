// Package memory is a mail service's names held in memory, for tests.
package memory

import (
	"context"
	"strconv"
	"sync"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam/lib/errorx"
)

// ReceivingHost is where this service takes email.
const ReceivingHost = "inbound.mail.test"

// Domains implements agentemail.Domains.
type Domains struct {
	mu    sync.Mutex
	names map[string]identity
	made  int // how many names were put here, which tells their keys apart
}

type identity struct {
	ours  bool
	keys  int
	sight agentemail.Sight
}

var _ agentemail.Domains = (*Domains)(nil)

// New answers a service told of no name.
func New() *Domains { return &Domains{names: map[string]identity{}} }

// Add implements agentemail.Domains.
func (d *Domains) Add(_ context.Context, name string) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	there, is := d.names[name]
	if !is {
		d.put(name, true)
		return true, nil
	}
	return there.ours, nil
}

func (d *Domains) put(name string, ours bool) {
	d.made++
	d.names[name] = identity{ours: ours, keys: d.made, sight: agentemail.SightPending}
}

func (d *Domains) get(name string) (identity, error) {
	there, is := d.names[name]
	if !is {
		return identity{}, errorx.New(errorx.KindNotFound, "the service was not told of this name")
	}
	return there, nil
}

// Records implements agentemail.Domains.
func (d *Domains) Records(_ context.Context, name string) (agentemail.Records, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	there, err := d.get(name)
	if err != nil {
		return agentemail.Records{}, err
	}
	key := "sign" + strconv.Itoa(there.keys)
	return agentemail.Records{
		Signing: []agentemail.Record{{
			Type: agentemail.RecordCNAME, Name: key + "._domainkey." + name, Value: key + ".mail.test",
		}},
		Receiving: []agentemail.Record{{Type: agentemail.RecordMX, Name: name, Value: ReceivingHost, Priority: 10}},
	}, nil
}

// Seen implements agentemail.Domains.
func (d *Domains) Seen(_ context.Context, name string) (agentemail.Sight, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	there, err := d.get(name)
	return there.sight, err
}

// Remove implements agentemail.Domains.
func (d *Domains) Remove(_ context.Context, name string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.names[name].ours {
		delete(d.names, name)
	}
	return nil
}

// Say makes the service say of a name it was told of what is given.
func (d *Domains) Say(name string, sight agentemail.Sight) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if there, is := d.names[name]; is {
		there.sight = sight
		d.names[name] = there
	}
}

// See makes the service see the records of a name it was told of.
func (d *Domains) See(name string) { d.Say(name, agentemail.SightSeen) }

// Put has somebody else put a name at the service.
func (d *Domains) Put(name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.put(name, false)
}

// Has reports whether the service was told of the name.
func (d *Domains) Has(name string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, there := d.names[name]
	return there
}
