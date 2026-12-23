// Internal test package: serveHTTP is unexported wiring.
package cli

import (
	"context"
	"net"
	"net/http"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

// routeLag is how long after a pod turns ready, or starts to terminate, the
// route or Service in front sends by it.
const routeLag = 3 * time.Second

// route is what stands in front of a workload's pods.
type route struct {
	mu   sync.Mutex
	pods []string
	next int
}

func (r *route) pick() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.next++
	return r.pods[r.next%len(r.pods)]
}

func (r *route) set(change func([]string) []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pods = change(r.pods)
}

// Both pods of a two-replica HTTP workload are replaced one after the other
// behind a route that learns of it late, each old pod told to stop when the
// chart's preStop is over. No request fails. serve api and serve machine
// stop through serveHTTP (ADR-0408).
func TestServeHTTP_NoRequestFailsWhileThePodsAreReplaced(t *testing.T) {
	raw, err := os.ReadFile("../../../deploy/charts/garam/values.yaml")
	require.NoError(t, err)
	var values struct {
		PreStopSeconds int `yaml:"preStopSeconds"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &values))
	preStop := time.Duration(values.PreStopSeconds) * time.Second

	var out lines
	obs := recordingObservability(&out)
	var stopping sync.WaitGroup
	pod := func() (string, context.CancelFunc) {
		lis, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})}
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		stopping.Add(1)
		go func() {
			defer stopping.Done()
			assert.NoError(t, obs.serveHTTP(ctx, testShutdownGrace, srv, func() error { return srv.Serve(lis) }))
		}()
		return lis.Addr().String(), cancel
	}
	first, stopFirst := pod()
	second, stopSecond := pod()
	front := &route{pods: []string{first, second}}

	// A connection for each request, as the api's listener has its callers make.
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 2 * time.Second}
	var calls int
	var failures []string
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Millisecond):
			}
			calls++
			resp, err := client.Get("http://" + front.pick())
			if err != nil {
				failures = append(failures, err.Error())
				continue
			}
			_ = resp.Body.Close()
		}
	}()

	replace := func(old string, stopOld context.CancelFunc) context.CancelFunc {
		added, stopAdded := pod()
		time.Sleep(time.Second) // the new pod turns ready
		time.AfterFunc(routeLag, func() {
			front.set(func(pods []string) []string {
				return append(slices.DeleteFunc(pods, func(have string) bool { return have == old }), added)
			})
		})
		time.AfterFunc(preStop, stopOld)
		return stopAdded
	}
	stopThird := replace(first, stopFirst)
	stopFourth := replace(second, stopSecond)
	time.Sleep(max(preStop, routeLag) + time.Second)
	close(stop)
	<-done
	stopThird()
	stopFourth()
	stopping.Wait()

	require.Positive(t, calls)
	assert.Empty(t, failures, "%d of %d requests failed", len(failures), calls)
}
