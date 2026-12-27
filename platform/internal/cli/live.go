package cli

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/livechannel"
	livechannelpg "github.com/garamsh/garam-server/platform/internal/livechannel/postgres"
	"github.com/garamsh/garam-server/platform/internal/preview"
	previewpg "github.com/garamsh/garam-server/platform/internal/preview/postgres"
	"github.com/garamsh/garam-server/platform/internal/spiffe"
	"github.com/garamsh/garam/lib/errorx"
)

// relayTLS answers the mutual TLS `serve api` and `serve machine` speak
// on the live channel's relay (ADR-0347, ADR-0337): this process's SVID
// and the trust bundle from the GARAM_SPIFFE_ files, and the other
// process's whole SPIFFE ID from GARAM_LIVE_RELAY_PEER. With
// GARAM_LIVE_RELAY_PEER unset it answers nil, false: the relay is off.
func relayTLS(server bool) (*tls.Config, bool, error) {
	peer := envOr(envLiveRelayPeer, "")
	if peer == "" {
		return nil, false, nil
	}
	trustDomain := envOr(envSPIFFETrustDomain, "")
	if err := spiffe.ValidID(trustDomain, peer); err != nil {
		return nil, false, errorx.Wrap(err, string(envLiveRelayPeer))
	}
	source, err := spiffe.NewSource(trustDomain, envOr(envSPIFFECertFile, ""), envOr(envSPIFFEKeyFile, ""),
		envOr(envSPIFFEBundleFile, ""))
	if err != nil {
		return nil, false, errorx.Wrap(err, string(envLiveRelayPeer)+" is set and the GARAM_SPIFFE_ files do not serve it")
	}
	if server {
		return source.ServerConfig(peer), true, nil
	}
	return source.ClientConfig(peer), true, nil
}

// liveChannel is what `serve machine` holds the live channels with:
// the hub the channel route serves into, and the relay listener that
// serves `serve api`'s calls to them (ADR-0347). With
// GARAM_LIVE_RELAY_ADDR unset there is neither, and the channel route
// is not served. The relay's address `serve api` reaches is this pod's
// GARAM_POD_IP at the relay's port.
type liveChannel struct {
	hub   *livechannel.Hub
	relay *http.Server
}

func newLiveChannel(pool *pgxpool.Pool, log *slog.Logger) (*liveChannel, error) {
	addr := envOr(envLiveRelayAddr, "")
	if addr == "" {
		return nil, nil
	}
	tlsConfig, ok, err := relayTLS(true)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errorx.New(errorx.KindInvalidArgument, string(envLiveRelayAddr)+" is set without "+string(envLiveRelayPeer))
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, errorx.Wrap(err, string(envLiveRelayAddr), errorx.KindInvalidArgument)
	}
	ip := net.ParseIP(envOr(envPodIP, ""))
	if ip == nil {
		return nil, errorx.New(errorx.KindInvalidArgument, string(envLiveRelayAddr)+" is set without an address in "+string(envPodIP))
	}
	hub := livechannel.NewHub(livechannelpg.New(pool), "https://"+net.JoinHostPort(ip.String(), port), log)
	protocols := new(http.Protocols)
	protocols.SetHTTP2(true)
	relay := &http.Server{
		Addr: addr, Handler: hub.Relay(), Protocols: protocols, TLSConfig: tlsConfig,
		ReadHeaderTimeout: requestReadTimeout,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	return &liveChannel{hub: hub, relay: relay}, nil
}

// serve runs the relay until ctx ends, then ends every channel held
// here.
func (l *liveChannel) serve(ctx context.Context, log *slog.Logger) {
	go func() {
		<-ctx.Done()
		l.hub.Close()
		_ = l.relay.Close()
	}()
	log.Info("serving live channel relay", slog.String("addr", l.relay.Addr))
	if err := l.relay.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("live channel relay stopped", slog.String("error", err.Error()))
	}
}

// livePreview is what `serve api` sends workspace calls and serves
// previews with (garam root ADR-0343): the calls through the relays,
// where GARAM_LIVE_RELAY_PEER is set, and the preview host, where
// GARAM_PREVIEW_HOST is set too.
type livePreview struct {
	calls    *livechannel.Calls
	host     string
	sessions *preview.Sessions
	// console is the console's origin, which a bot's screen is opened
	// from.
	console string
}

func newLivePreview(pool *pgxpool.Pool) (livePreview, error) {
	tlsConfig, ok, err := relayTLS(false)
	if err != nil {
		return livePreview{}, err
	}
	host := envOr(envPreviewHost, "")
	if !ok {
		if host != "" {
			return livePreview{}, errorx.New(errorx.KindInvalidArgument, string(envPreviewHost)+" is set without "+string(envLiveRelayPeer))
		}
		return livePreview{}, nil
	}
	if err := preview.ValidHost(host); err != nil {
		return livePreview{}, errorx.Wrap(err, string(envPreviewHost))
	}
	out := livePreview{calls: livechannel.NewCalls(livechannelpg.New(pool), tlsConfig)}
	if host != "" {
		out.host = host
		out.sessions = preview.NewSessions(previewpg.New(pool))
		if out.console, err = consoleOrigin(); err != nil {
			return livePreview{}, err
		}
	}
	return out, nil
}

// wire gives srv the calls and the preview, and answers next with the
// preview hosts served before it. The preview host is served outside
// the API's middleware, which neither bounds its bodies nor hides the
// connection a WebSocket takes over.
func (l livePreview) wire(srv *api.Server, next http.Handler, o *observability) http.Handler {
	if l.calls == nil {
		return next
	}
	srv.WithLiveCalls(l.calls)
	if l.host == "" {
		return next
	}
	srv.WithPreview(l.host, l.sessions)
	host := preview.NewHost(l.host, l.console, l.sessions, srv.PreviewCheck, l.calls, o.logger)
	previews := o.recoverPanics(host)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if host.Serves(r) {
			previews.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}
