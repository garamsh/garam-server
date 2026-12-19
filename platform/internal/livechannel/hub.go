package livechannel

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"strings"
	"sync"
	"time"

	v1alpha2 "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha2"
)

// shutdownGrace bounds how long a replaced channel's calls in flight
// may run on before it is closed (v1alpha2 CH-3).
const shutdownGrace = time.Hour

// Hub keeps the channels this replica holds, one per record, and
// relays a call to the channel of the record it names.
type Hub struct {
	holders Holders
	relay   string
	log     *slog.Logger

	mu    sync.Mutex
	peers map[string]*v1alpha2.Peer
}

// NewHub keeps channels and records them in holders as held at relay,
// the address this replica's relay is reached on.
func NewHub(holders Holders, relay string, log *slog.Logger) *Hub {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Hub{holders: holders, relay: relay, log: log, peers: map[string]*v1alpha2.Peer{}}
}

// Serve holds peer as record's channel until it ends, replacing the
// one this replica held for record before, which takes no new call and
// ends once its calls in flight have (v1alpha2 CH-3). The channel is
// recorded as held here while it is open.
func (h *Hub) Serve(ctx context.Context, record string, peer *v1alpha2.Peer) {
	h.mu.Lock()
	previous := h.peers[record]
	h.peers[record] = peer
	h.mu.Unlock()
	if previous != nil {
		go h.retire(previous)
	}
	if err := h.holders.Hold(ctx, record, h.relay); err != nil {
		h.log.Error("the live channel's holder could not be recorded", "record", record, "error", err)
	}
	h.log.Info("a live channel is open", "record", record)
	select {
	case <-peer.Done():
	case <-ctx.Done():
	}
	h.mu.Lock()
	current := h.peers[record] == peer
	if current {
		delete(h.peers, record)
	}
	h.mu.Unlock()
	if !current {
		return
	}
	release, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := h.holders.Release(release, record, h.relay); err != nil {
		h.log.Warn("the live channel's holder could not be forgotten", "record", record, "error", err)
	}
	h.log.Info("a live channel ended", "record", record)
}

func (h *Hub) retire(peer *v1alpha2.Peer) {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	defer cancel()
	_ = peer.Shutdown(ctx)
}

// peer answers record's channel on this replica, nil where it holds
// none.
func (h *Hub) peer(record string) *v1alpha2.Peer {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.peers[record]
}

// Relay serves `serve api`'s calls, on a listener whose mutual TLS took
// only `serve api`'s SVID (ADR-0337): a request that names a record
// whose channel this replica holds is sent on that channel at its own
// path and query, its body and its answer streamed both ways; any other
// record is answered 421 naming the record, so the caller reads it as
// not connected. The relay's header does not travel on.
func (h *Hub) Relay() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/v1alpha2/") {
			http.NotFound(w, r)
			return
		}
		record := r.Header.Get(headerRecord)
		peer := h.peer(record)
		if peer == nil {
			notHeld(w, record)
			return
		}
		proxy := &httputil.ReverseProxy{
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.Out.URL.Scheme = "https"
				pr.Out.URL.Host = v1alpha2.Host
				pr.Out.Host = v1alpha2.Host
				pr.Out.Header.Del(headerRecord)
			},
			Transport:     peer,
			FlushInterval: -1,
			ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
				if r.Context().Err() != nil {
					return
				}
				h.log.Warn("a call on the live channel failed", "record", record, "error", err)
				notHeld(w, record)
			},
		}
		proxy.ServeHTTP(w, r)
	})
}

// notHeld answers a call for record that this replica's channel does
// not carry: none is held here, or it ended under the call.
func notHeld(w http.ResponseWriter, record string) {
	w.Header().Set(headerRecord, record)
	http.Error(w, "this replica holds no channel of the record", http.StatusMisdirectedRequest)
}

// Close ends every channel this replica holds, so each is forgotten as
// held here and its connector opens it again on another replica
// (v1alpha2 CH-5).
func (h *Hub) Close() {
	h.mu.Lock()
	peers := make([]*v1alpha2.Peer, 0, len(h.peers))
	for _, p := range h.peers {
		peers = append(peers, p)
	}
	h.mu.Unlock()
	for _, p := range peers {
		_ = p.Close()
	}
}
