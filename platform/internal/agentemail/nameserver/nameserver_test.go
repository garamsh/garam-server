package nameserver_test

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/dns/dnsmessage"

	"github.com/garamsh/garam-server/platform/internal/agentemail/nameserver"
)

// how a server answers the CNAME question. Every other question is
// answered that there is no such record, as of a name that has no
// address.
type how struct {
	rcode     dnsmessage.RCode
	target    string
	silent    bool
	truncated bool
}

func answer(query []byte, h how, overTCP bool) []byte {
	var m dnsmessage.Message
	if err := m.Unpack(query); err != nil {
		return nil
	}
	q := m.Questions[0]
	m.Response = true
	if q.Type == dnsmessage.TypeCNAME {
		if h.silent {
			return nil
		}
		m.RCode = h.rcode
		m.Truncated = h.truncated && !overTCP
		if h.target != "" && !m.Truncated {
			m.Answers = []dnsmessage.Resource{{
				Header: dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: q.Class},
				Body:   &dnsmessage.CNAMEResource{CNAME: dnsmessage.MustNewName(h.target)},
			}}
		}
	}
	packed, _ := m.Pack()
	return packed
}

// listen takes one port for both: one free for UDP may be taken for
// TCP, and then another is tried.
func listen(t *testing.T) (net.PacketConn, net.Listener) {
	t.Helper()
	for range 100 {
		udp, err := net.ListenPacket("udp", "127.0.0.1:0")
		require.NoError(t, err)
		tcp, err := net.Listen("tcp", udp.LocalAddr().String())
		if err != nil {
			_ = udp.Close()
			continue
		}
		t.Cleanup(func() { _, _ = udp.Close(), tcp.Close() })
		return udp, tcp
	}
	require.FailNow(t, "no port is free for both")
	return nil, nil
}

// serve runs a name server on this host and answers its address.
func serve(t *testing.T, h how) string {
	t.Helper()
	udp, tcp := listen(t)
	go func() {
		data := make([]byte, 512)
		for {
			n, from, err := udp.ReadFrom(data)
			if err != nil {
				return
			}
			if out := answer(data[:n], h, false); out != nil {
				_, _ = udp.WriteTo(out, from)
			}
		}
	}()
	go func() {
		for {
			conn, err := tcp.Accept()
			if err != nil {
				return
			}
			var size [2]byte
			if _, err := io.ReadFull(conn, size[:]); err == nil {
				data := make([]byte, binary.BigEndian.Uint16(size[:]))
				if _, err := io.ReadFull(conn, data); err == nil {
					out := answer(data, h, true)
					_, _ = conn.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(out))), out...))
				}
			}
			_ = conn.Close()
		}
	}()
	return udp.LocalAddr().String()
}

func TestResolver_ReadsTheCNAMEQuestionsAnswerAlone(t *testing.T) {
	const name = "key._domainkey.acme.example."
	for what, c := range map[string]struct {
		how      how
		target   string
		notFound bool
	}{
		"a record":              {how: how{target: "key.mail.test."}, target: "key.mail.test."},
		"one too long for UDP":  {how: how{target: "key.mail.test.", truncated: true}, target: "key.mail.test."},
		"no record":             {how: how{}, notFound: true},
		"no name":               {how: how{rcode: dnsmessage.RCodeNameError}, notFound: true},
		"the question failed":   {how: how{rcode: dnsmessage.RCodeServerFailure}},
		"the question refused":  {how: how{rcode: dnsmessage.RCodeRefused}},
		"the question not read": {how: how{silent: true}},
	} {
		t.Run(what, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second/2)
			defer cancel()

			target, err := nameserver.New([]string{serve(t, c.how)}).LookupCNAME(ctx, name)

			assert.Equal(t, c.target, target)
			if c.target != "" {
				require.NoError(t, err)
				return
			}
			var dns *net.DNSError
			require.True(t, errors.As(err, &dns), "%v", err)
			assert.Equal(t, c.notFound, dns.IsNotFound)
		})
	}
}

func TestResolver_AsksTheNextServerWhereOneDoesNotAnswer(t *testing.T) {
	servers := []string{
		serve(t, how{rcode: dnsmessage.RCodeServerFailure}), serve(t, how{target: "key.mail.test."}),
	}

	target, err := nameserver.New(servers).LookupCNAME(t.Context(), "key.acme.example.")

	require.NoError(t, err)
	assert.Equal(t, "key.mail.test.", target)
}

func TestSystem_ReadsTheNameServersOfTheHost(t *testing.T) {
	path := filepath.Join(t.TempDir(), "resolv.conf")
	require.NoError(t, os.WriteFile(path, []byte("search a.example\nnameserver 192.0.2.1\n"), 0o400))

	_, read := nameserver.System(path)
	_, none := nameserver.System(filepath.Join(t.TempDir(), "absent"))

	assert.NoError(t, read)
	assert.NoError(t, none)
}
