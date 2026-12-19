package livechannel

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/url"
)

// Calls sends a workspace call on the channel of the record a bot is
// placed on, through the relay of the replica of `serve machine` that
// holds it. It is `serve api`'s side of the relay.
type Calls struct {
	holders Holders
	client  *http.Client
}

// NewCalls sends calls through the relays holders names, over HTTP/2
// on tls, the mutual TLS that proves this process and takes only the
// relay's SVID (ADR-0337).
func NewCalls(holders Holders, tlsConfig *tls.Config) *Calls {
	protocols := new(http.Protocols)
	protocols.SetHTTP2(true)
	transport := &http.Transport{Protocols: protocols, Proxy: nil, ForceAttemptHTTP2: true,
		TLSClientConfig: tlsConfig}
	return &Calls{holders: holders, client: &http.Client{Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Send sends req, built from a v1alpha2 Workspace's URL, on record's
// channel and answers the connector's answer, its body streamed. It
// answers ErrNotConnected where no replica holds the channel, or the
// one recorded no longer does.
func (c *Calls) Send(ctx context.Context, record string, req *http.Request) (*http.Response, error) {
	relay, ok, err := c.holders.Holder(ctx, record)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotConnected
	}
	target, err := url.Parse(relay)
	if err != nil {
		return nil, ErrNotConnected
	}
	out := req.Clone(ctx)
	out.URL.Scheme = target.Scheme
	out.URL.Host = target.Host
	out.Host = ""
	out.RequestURI = ""
	out.Header.Set(headerRecord, record)
	resp, err := c.client.Do(out)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, errors.Join(ErrNotConnected, err)
	}
	if resp.StatusCode == http.StatusMisdirectedRequest && resp.Header.Get(headerRecord) != "" {
		_ = resp.Body.Close()
		return nil, ErrNotConnected
	}
	return resp, nil
}
