package modelkey

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/garamsh/mvmd/lib/machineapi"

	"github.com/garamsh/garam/lib/errorx"
)

// Gateway is one cluster's Machine API as garam's caller: what a model
// key is sealed to and put in.
type Gateway interface {
	// Caller is the common name of garam's caller certificate, which a
	// seal binds.
	Caller() string
	// GatewayKeys answers the gateway keys the Machine API lists.
	GatewayKeys(ctx context.Context) ([]machineapi.GatewayKey, error)
	// PutSecret sets the caller's secret name to r, an llm secret
	// (mvmd ADR 0111).
	PutSecret(ctx context.Context, name string, r machineapi.SecretRequest) error
	// DeleteSecret removes the caller's secret name; one the Machine
	// API does not hold is no error.
	DeleteSecret(ctx context.Context, name string) error
}

// maxAnswer bounds an answer of the Machine API this client reads.
const maxAnswer = 1 << 20

// machineAPI is the Gateway of a Machine API reached over mutual TLS
// with garam's caller certificate.
type machineAPI struct {
	base   *url.URL
	http   *http.Client
	caller string
}

var _ Gateway = (*machineAPI)(nil)

// ClusterConfig is one garam-run cluster in the clusters file: where
// its Machine API answers, the files of garam's caller certificate and
// of the CA the Machine API's certificate chains to, and the ID of the
// one gateway key garam seals to for it.
type ClusterConfig struct {
	Name         string `json:"name"`
	MachineAPI   string `json:"machineApi"`
	CAFile       string `json:"caFile"`
	CertFile     string `json:"certFile"`
	KeyFile      string `json:"keyFile"`
	GatewayKeyID string `json:"gatewayKeyId"`
}

// Cluster is a garam-run cluster as the service seals for it.
type Cluster struct {
	Name         string
	GatewayKeyID string
	Gateway      Gateway
}

// LoadClusters reads the clusters file at path, JSON of the form
// {"clusters": [ClusterConfig, ...]}, and dials nothing: each Machine
// API is reached when a key is written.
func LoadClusters(path string) ([]Cluster, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, errorx.Wrap(err, "read the model key clusters file", errorx.KindInvalidArgument)
	}
	var file struct {
		Clusters []ClusterConfig `json:"clusters"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return nil, errorx.Wrap(err, "read the model key clusters file", errorx.KindInvalidArgument)
	}
	clusters := make([]Cluster, 0, len(file.Clusters))
	seen := map[string]bool{}
	for _, c := range file.Clusters {
		if c.Name == "" || seen[c.Name] {
			return nil, errorx.New(errorx.KindInvalidArgument,
				"each cluster of the model key clusters file has a name of its own")
		}
		seen[c.Name] = true
		if c.GatewayKeyID == "" {
			return nil, errorx.New(errorx.KindInvalidArgument,
				"the cluster "+c.Name+" names no gatewayKeyId garam trusts")
		}
		g, err := newMachineAPI(c)
		if err != nil {
			return nil, err
		}
		clusters = append(clusters, Cluster{Name: c.Name, GatewayKeyID: c.GatewayKeyID, Gateway: g})
	}
	return clusters, nil
}

// newMachineAPI is the Gateway of c's Machine API.
func newMachineAPI(c ClusterConfig) (*machineAPI, error) {
	refuse := func(err error, what string) error {
		return errorx.Wrap(err, "the cluster "+c.Name+": "+what, errorx.KindInvalidArgument)
	}
	base, err := url.Parse(c.MachineAPI)
	if err != nil || base.Scheme != "https" || base.Host == "" {
		return nil, errorx.New(errorx.KindInvalidArgument,
			"the cluster "+c.Name+": machineApi is not an https URL")
	}
	pair, err := tls.LoadX509KeyPair(c.CertFile, c.KeyFile)
	if err != nil {
		return nil, refuse(err, "read the caller certificate")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, refuse(err, "read the caller certificate")
	}
	if leaf.Subject.CommonName == "" {
		return nil, errorx.New(errorx.KindInvalidArgument,
			"the cluster "+c.Name+": the caller certificate names no caller")
	}
	ca, err := os.ReadFile(c.CAFile)
	if err != nil {
		return nil, refuse(err, "read the Machine API's CA")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		return nil, errorx.New(errorx.KindInvalidArgument,
			"the cluster "+c.Name+": the Machine API's CA file holds no certificate")
	}
	hc := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots,
			Certificates: []tls.Certificate{pair}},
	}}
	return &machineAPI{base: base, http: hc, caller: leaf.Subject.CommonName}, nil
}

// Caller implements Gateway.
func (m *machineAPI) Caller() string { return m.caller }

// GatewayKeys implements Gateway.
func (m *machineAPI) GatewayKeys(ctx context.Context) ([]machineapi.GatewayKey, error) {
	var l machineapi.GatewayKeyList
	if _, err := m.call(ctx, http.MethodGet, "gateway-keys", nil, &l); err != nil {
		return nil, err
	}
	return l.Keys, nil
}

// PutSecret implements Gateway.
func (m *machineAPI) PutSecret(ctx context.Context, name string, r machineapi.SecretRequest) error {
	_, err := m.call(ctx, http.MethodPut, "secrets/"+url.PathEscape(name), r, nil)
	return err
}

// DeleteSecret implements Gateway.
func (m *machineAPI) DeleteSecret(ctx context.Context, name string) error {
	status, err := m.call(ctx, http.MethodDelete, "secrets/"+url.PathEscape(name), nil, nil)
	if status == http.StatusNotFound {
		return nil
	}
	return err
}

// call sends in as JSON where it is not nil and decodes the answer
// into out where it is not nil. A refusal below 500 is ErrRefused with
// what the Machine API said, which never quotes a value; anything else
// that fails is ErrUnreachable.
func (m *machineAPI) call(ctx context.Context, method, path string, in, out any) (int, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return 0, err
		}
		body = bytes.NewReader(b)
	}
	u := m.base.JoinPath(machineapi.PathPrefix, path)
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return 0, errorx.Wrap(ErrUnreachable, err.Error())
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := m.http.Do(req)
	if err != nil {
		return 0, errorx.Wrap(ErrUnreachable, err.Error())
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return resp.StatusCode, errorx.Wrap(ErrUnreachable, err.Error())
	}
	if resp.StatusCode >= http.StatusBadRequest {
		var eb machineapi.ErrorBody
		message := strings.TrimSpace(string(data))
		if json.Unmarshal(data, &eb) == nil && eb.Error != "" {
			message = eb.Error
		}
		if resp.StatusCode < http.StatusInternalServerError {
			return resp.StatusCode, errorx.Wrap(ErrRefused, message)
		}
		return resp.StatusCode, errorx.Wrap(ErrUnreachable, message)
	}
	if out == nil {
		return resp.StatusCode, nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return resp.StatusCode, errorx.Wrap(ErrUnreachable, err.Error())
	}
	return resp.StatusCode, nil
}
