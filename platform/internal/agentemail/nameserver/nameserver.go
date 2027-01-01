// Package nameserver is agentemail.Resolver over the name servers the
// deployment is set to ask. No name server that a domain names is
// dialled.
//
// A CNAME is asked as one question of that type. net.Resolver asks it
// beside the address records and answers that there is none where the
// address records are none and the CNAME question failed.
package nameserver

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
)

// wait is how long one server is given to answer.
const wait = 3 * time.Second

// Resolver asks TXT and MX as net.Resolver does, and CNAME itself.
type Resolver struct {
	*net.Resolver
	servers []string
}

var _ agentemail.Resolver = Resolver{}

// New answers a Resolver that asks a CNAME of servers, each a host and a
// port.
func New(servers []string) Resolver {
	return Resolver{Resolver: net.DefaultResolver, servers: servers}
}

// System answers a Resolver of the name servers the file at path names,
// as resolv.conf does, or of this host where it names none.
func System(path string) (Resolver, error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Resolver{}, err
	}
	var servers []string
	for line := range strings.Lines(string(data)) {
		if fields := strings.Fields(line); len(fields) > 1 && fields[0] == "nameserver" {
			servers = append(servers, net.JoinHostPort(fields[1], "53"))
		}
	}
	if len(servers) == 0 {
		servers = []string{"127.0.0.1:53"}
	}
	return New(servers), nil
}

// LookupCNAME answers what name is an alias of. A name that has no CNAME
// record, or is not there, is a *net.DNSError that IsNotFound; any other
// failure is no answer.
func (r Resolver) LookupCNAME(ctx context.Context, name string) (string, error) {
	asked, err := dnsmessage.NewName(name)
	if err != nil {
		return "", &net.DNSError{Err: err.Error(), Name: name}
	}
	question := dnsmessage.Question{Name: asked, Type: dnsmessage.TypeCNAME, Class: dnsmessage.ClassINET}
	failed := errors.New("no name server")
	for _, server := range r.servers {
		target, err := ask(ctx, server, question)
		var answer *net.DNSError
		if err == nil || errors.As(err, &answer) {
			return target, err
		}
		failed = err
	}
	return "", &net.DNSError{Err: failed.Error(), Name: name, IsTemporary: true}
}

// ask puts one question to one server, over TCP where the answer does not
// fit a datagram. It answers a *net.DNSError where the server answered
// that there is nothing.
func ask(ctx context.Context, server string, question dnsmessage.Question) (string, error) {
	var id [2]byte
	rand.Read(id[:])
	query := dnsmessage.Message{
		Header:    dnsmessage.Header{ID: binary.BigEndian.Uint16(id[:]), RecursionDesired: true},
		Questions: []dnsmessage.Question{question},
	}
	packed, err := query.Pack()
	if err != nil {
		return "", err
	}
	answer, err := exchange(ctx, "udp", server, query.ID, packed)
	if err == nil && answer.Truncated {
		answer, err = exchange(ctx, "tcp", server, query.ID, packed)
	}
	if err != nil {
		return "", err
	}
	nothing := &net.DNSError{Err: "no such record", Name: question.Name.String(), IsNotFound: true}
	switch answer.RCode {
	case dnsmessage.RCodeNameError:
		return "", nothing
	case dnsmessage.RCodeSuccess:
	default:
		return "", errors.New("the name server answered " + answer.RCode.String())
	}
	for _, record := range answer.Answers {
		cname, is := record.Body.(*dnsmessage.CNAMEResource)
		if is && strings.EqualFold(record.Header.Name.String(), question.Name.String()) {
			return cname.CNAME.String(), nil
		}
	}
	return "", nothing
}

// exchange sends a packed query and reads the answer to it.
func exchange(
	ctx context.Context, network, server string, id uint16, query []byte,
) (dnsmessage.Message, error) {
	var answer dnsmessage.Message
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	conn, err := new(net.Dialer).DialContext(ctx, network, server)
	if err != nil {
		return answer, err
	}
	defer func() { _ = conn.Close() }()
	until, _ := ctx.Deadline()
	if err := conn.SetDeadline(until); err != nil {
		return answer, err
	}
	// Over TCP each message follows its length.
	if network == "tcp" {
		query = append(binary.BigEndian.AppendUint16(nil, uint16(len(query))), query...)
	}
	if _, err := conn.Write(query); err != nil {
		return answer, err
	}
	data := make([]byte, 1<<16)
	for {
		var n int
		if network == "tcp" {
			var size [2]byte
			if _, err := io.ReadFull(conn, size[:]); err != nil {
				return answer, err
			}
			n = int(binary.BigEndian.Uint16(size[:]))
			_, err = io.ReadFull(conn, data[:n])
		} else {
			n, err = conn.Read(data)
		}
		if err != nil {
			return answer, err
		}
		// A datagram that answers something else is not the answer.
		if err := answer.Unpack(data[:n]); err == nil && answer.Response && answer.ID == id {
			return answer, nil
		}
		if network == "tcp" {
			return answer, errors.New("the name server answered something else")
		}
	}
}
