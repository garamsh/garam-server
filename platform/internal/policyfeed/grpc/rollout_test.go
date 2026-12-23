package grpc

import (
	"context"
	"crypto/tls"
	"net"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
	"golang.org/x/net/dns/dnsmessage"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
)

// endpointLag is how long after a pod turns ready, or starts to terminate,
// the headless Service's DNS answers say so.
const endpointLag = 3 * time.Second

// chartPreStop is how long the chart has a pod go on serving once it starts
// to terminate and leaves its Service's endpoints.
func chartPreStop(t *testing.T) time.Duration {
	t.Helper()
	raw, err := os.ReadFile("../../../../deploy/charts/garam/values.yaml")
	require.NoError(t, err)
	var values struct {
		PreStopSeconds int `yaml:"preStopSeconds"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &values))
	return time.Duration(values.PreStopSeconds) * time.Second
}

// zone answers A queries for the name "policy" with the addresses published,
// as a headless Service's name does.
type zone struct {
	conn net.PacketConn
	mu   sync.Mutex
	ips  []string
}

func newZone(t *testing.T, ips ...string) *zone {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	z := &zone{conn: conn, ips: ips}
	t.Cleanup(func() { _ = conn.Close() })
	go z.serve()
	return z
}

func (z *zone) serve() {
	buf := make([]byte, 1500)
	for {
		n, from, err := z.conn.ReadFrom(buf)
		if err != nil {
			return
		}
		var query dnsmessage.Message
		if query.Unpack(buf[:n]) != nil || len(query.Questions) != 1 {
			continue
		}
		question := query.Questions[0]
		reply := dnsmessage.Message{
			Header:    dnsmessage.Header{ID: query.ID, Response: true, Authoritative: true},
			Questions: query.Questions,
		}
		switch {
		case !strings.HasPrefix(question.Name.String(), "policy."):
			reply.RCode = dnsmessage.RCodeNameError
		case question.Type == dnsmessage.TypeA:
			z.mu.Lock()
			for _, ip := range z.ips {
				reply.Answers = append(reply.Answers, dnsmessage.Resource{
					Header: dnsmessage.ResourceHeader{Name: question.Name, Class: dnsmessage.ClassINET},
					Body:   &dnsmessage.AResource{A: [4]byte(net.ParseIP(ip).To4())},
				})
			}
			z.mu.Unlock()
		}
		if packed, err := reply.Pack(); err == nil {
			_, _ = z.conn.WriteTo(packed, from)
		}
	}
}

func (z *zone) publish(ip string) {
	z.mu.Lock()
	defer z.mu.Unlock()
	z.ips = append(z.ips, ip)
}

func (z *zone) withdraw(ip string) {
	z.mu.Lock()
	defer z.mu.Unlock()
	z.ips = slices.DeleteFunc(z.ips, func(have string) bool { return have == ip })
}

// pod is one policy pod: a server at its own loopback address on the one port.
func pod(t *testing.T, cert tls.Certificate, ip, port string) *grpc.Server {
	t.Helper()
	lis, err := net.Listen("tcp", net.JoinHostPort(ip, port))
	require.NoError(t, err)
	srv := grpc.NewServer(grpc.Creds(credentials.NewServerTLSFromCert(&cert)))
	policyv1.RegisterPolicyServiceServer(srv, &counting{})
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	return srv
}

func freePort(t *testing.T) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { require.NoError(t, lis.Close()) }()
	return strconv.Itoa(lis.Addr().(*net.TCPAddr).Port)
}

// requireLoopbacks skips where the host answers on 127.0.0.1 alone of the
// loopback block, as macOS does, so two pods cannot have an address each on
// one port. Linux answers on all of it, and there a failure to listen is the
// test's failure.
func requireLoopbacks(t *testing.T) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.2:0")
	if err != nil && runtime.GOOS != "linux" {
		t.Skipf("no listener on 127.0.0.2, which %s answers only once it is added as an alias: %v", runtime.GOOS, err)
	}
	require.NoError(t, err)
	require.NoError(t, lis.Close())
}

// Both pods of a two-replica policy service are replaced one after the other,
// as a rollout with maxSurge 1 and maxUnavailable 0 does, under a client that
// has only just resolved the name, as an api pod new in the same upgrade has.
// No decision call fails. It runs in real time: the client's resolution limit
// and the chart's preStop are what is under test.
func TestDial_NoDecisionFailsWhileThePolicyPodsAreReplaced(t *testing.T) {
	requireLoopbacks(t)
	cert, caFile := testCert(t)
	port := freePort(t)
	preStop := chartPreStop(t)
	first, second := pod(t, cert, "127.0.0.2", port), pod(t, cert, "127.0.0.3", port)
	names := newZone(t, "127.0.0.2", "127.0.0.3")
	conn, err := Dial("dns://"+names.conn.LocalAddr().String()+"/policy:"+port,
		caFile, "https://platform.test", testKey(t))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	client := policyv1.NewPolicyServiceClient(conn)

	var mu sync.Mutex
	var calls int
	var failures []string
	evaluate := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, err := client.Evaluate(ctx, &policyv1.EvaluateRequest{})
		mu.Lock()
		defer mu.Unlock()
		calls++
		if err != nil {
			failures = append(failures, err.Error())
		}
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Millisecond):
				evaluate()
			}
		}
	}()

	var closing sync.WaitGroup
	replace := func(old *grpc.Server, oldIP, newIP string) {
		pod(t, cert, newIP, port)
		time.Sleep(time.Second) // the new pod turns ready
		time.AfterFunc(endpointLag, func() { names.publish(newIP) })
		// The old pod is deleted once the new one is ready: it leaves the
		// endpoints, and SIGTERM reaches it when its preStop is over.
		time.AfterFunc(endpointLag, func() { names.withdraw(oldIP) })
		closing.Add(1)
		time.AfterFunc(preStop, func() {
			defer closing.Done()
			old.GracefulStop()
		})
	}
	time.Sleep(time.Second)
	replace(first, "127.0.0.2", "127.0.0.4")
	replace(second, "127.0.0.3", "127.0.0.5")
	closing.Wait()
	time.Sleep(endpointLag + 2*time.Second)
	close(stop)
	<-done

	mu.Lock()
	defer mu.Unlock()
	require.Positive(t, calls)
	assert.Empty(t, failures, "%d of %d decision calls failed", len(failures), calls)
}
