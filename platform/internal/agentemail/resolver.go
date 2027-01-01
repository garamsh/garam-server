package agentemail

import (
	"context"
	"errors"
	"net"
	"slices"
	"strings"
)

// Resolver is the DNS the deployment has, as *net.Resolver answers it.
// No name server that a domain names is dialled.
type Resolver interface {
	LookupTXT(ctx context.Context, name string) ([]string, error)
	LookupCNAME(ctx context.Context, name string) (string, error)
	LookupMX(ctx context.Context, name string) ([]*net.MX, error)
}

// answered reports whether err is the DNS saying that there is no such
// name or record, which is an answer.
func answered(err error) bool {
	var dns *net.DNSError
	return errors.As(err, &dns) && dns.IsNotFound
}

// host is a name as two records that mean the same one are compared.
func host(name string) string { return strings.ToLower(strings.TrimSuffix(name, ".")) }

// absolute is a name with the dot that ends a fully qualified one, so
// that the resolver tries no search domain of the host it runs on, which
// would give another name's answer.
func absolute(name string) string { return strings.TrimSuffix(name, ".") + "." }

// values answers what stands at a record's name, of its type.
func values(ctx context.Context, r Resolver, record Record) ([]string, Answer) {
	var found []string
	var err error
	switch record.Type {
	case RecordTXT:
		found, err = r.LookupTXT(ctx, absolute(record.Name))
	case RecordCNAME:
		var target string
		target, err = r.LookupCNAME(ctx, absolute(record.Name))
		found = []string{host(target)}
	case RecordMX:
		var mx []*net.MX
		mx, err = r.LookupMX(ctx, absolute(record.Name))
		for _, m := range mx {
			found = append(found, host(m.Host))
		}
	}
	switch {
	case err == nil:
		return found, Present
	case answered(err):
		return nil, Absent
	default:
		return nil, Unanswered
	}
}

// wanted is a record's value as what is found is compared with it.
func wanted(r Record) string {
	if r.Type == RecordTXT {
		return r.Value
	}
	return host(r.Value)
}

// mostStood is the most values kept of one name.
const mostStood = 10

// kept adds to f what was found at a record's name.
func (f *Finding) kept(record Record, found []string) {
	if len(found) > mostStood {
		// The record's own stays, so that it reads as right.
		want := wanted(record)
		right := slices.Contains(found, want)
		found = slices.Clone(found[:mostStood])
		if right && !slices.Contains(found, want) {
			found[0] = want
		}
	}
	f.Stood = append(f.Stood, Stood{Type: record.Type, Name: record.Name, Values: found})
}

// standing answers whether each of the records is there, and adds to f
// what was found of each.
func standing(ctx context.Context, r Resolver, records []Record, f *Finding) Answer {
	worst := Present
	for _, record := range records {
		found, answer := values(ctx, r, record)
		if answer != Unanswered {
			f.kept(record, found)
		}
		if answer == Present && !slices.Contains(found, wanted(record)) {
			answer = Absent
		}
		switch {
		case answer == Absent:
			worst = Absent
		case answer == Unanswered && worst == Present:
			worst = Unanswered
		}
	}
	return worst
}

// look asks the DNS what stands of a domain's records, and whose of the
// rivals' values stands where its own does.
func look(ctx context.Context, r Resolver, d Domain, rivals []Domain) Finding {
	found, answer := values(ctx, r, d.ProofRecord())
	f := Finding{Value: answer}
	if answer != Unanswered {
		f.kept(d.ProofRecord(), found)
	}
	f.Signing = standing(ctx, r, d.Records.Signing, &f)
	if answer == Present && !slices.Contains(found, d.ProofRecord().Value) {
		f.Value = Absent
	}
	for _, rival := range rivals {
		if slices.Contains(found, rival.ProofRecord().Value) {
			f.Rival = rival.ID
			break
		}
	}
	if d.Receives {
		f.Receiving = standing(ctx, r, d.Records.Receiving, &f)
	}
	return f
}
