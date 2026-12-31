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

// standing answers whether each of the records is there.
func standing(ctx context.Context, r Resolver, records []Record) Answer {
	worst := Present
	for _, record := range records {
		found, answer := values(ctx, r, record)
		want := record.Value
		if record.Type != RecordTXT {
			want = host(want)
		}
		if answer == Present && !slices.Contains(found, want) {
			answer = Absent
		}
		switch answer {
		case Absent:
			return Absent
		case Unanswered:
			worst = Unanswered
		}
	}
	return worst
}

// look asks the DNS what stands of a domain's records, and whose of the
// rivals' values stands where its own does.
func look(ctx context.Context, r Resolver, d Domain, rivals []Domain) Finding {
	found, answer := values(ctx, r, d.ProofRecord())
	f := Finding{Value: answer, Signing: standing(ctx, r, d.Records.Signing)}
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
		f.Receiving = standing(ctx, r, d.Records.Receiving)
	}
	return f
}
