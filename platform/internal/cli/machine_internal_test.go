package cli

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/health"
	"github.com/garamsh/garam-server/platform/internal/machineapi"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

func machineGRN(org, id string) grn.GRN {
	return grn.New(org, "bot", id)
}

func orgGRN(org string) grn.GRN {
	return grn.New(grn.RootOwner, "org", org)
}

// writeKeyEncryptionKey writes a key-encryption key the way ADR-0015
// has one reach a process: a file its owner alone can read.
func writeKeyEncryptionKey(t *testing.T, dir string) string {
	t.Helper()
	key := make([]byte, ca.KeySize)
	_, err := rand.Read(key)
	require.NoError(t, err)
	path := filepath.Join(dir, "ca.key")
	require.NoError(t, os.WriteFile(path, []byte(hex.EncodeToString(key)), 0o600))
	return path
}

// selfSigned returns a certificate and its key in PEM form. What either
// carries is not what the assemblies below check, so one shape answers
// wherever they need a certificate.
func selfSigned(t *testing.T, commonName string) (certPEM, keyPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: commonName},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		DNSNames:              []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
}

// writeServerRoot writes the garam server root a machine identity pins
// garam by (ADR-0040). It is a certificate of its own rather than the
// listener's, because the two are what this change separates.
//
// Owner-only like the key material beside it, though the reader of this
// file reads its contents and not its mode: the umask subtracts from
// os.WriteFile's mode argument, so a mode reaching past the owner is one
// the environment decides rather than this helper.
func writeServerRoot(t *testing.T, dir string) string {
	t.Helper()
	certPEM, _ := selfSigned(t, "garam server root")
	path := filepath.Join(dir, "server-root.pem")
	require.NoError(t, os.WriteFile(path, certPEM, 0o600))
	return path
}

// writeTLSKeyPair writes the certificate the listener terminates TLS
// with, as key material arrives: the key readable by its owner alone.
func writeTLSKeyPair(t *testing.T, dir string) (string, string) {
	t.Helper()
	certPEM, keyPEM := selfSigned(t, "garam machine listener")
	certFile := filepath.Join(dir, "tls.crt")
	keyFile := filepath.Join(dir, "tls.key")
	require.NoError(t, os.WriteFile(certFile, certPEM, 0o600))
	require.NoError(t, os.WriteFile(keyFile, keyPEM, 0o600))
	return certFile, keyFile
}

// TestMachineServer_AnswersAPanicOutsideTheSurfacesOwnMiddleware is
// `serve machine`'s wiring. The generated middleware slice reaches the
// spec operations alone, so a panic raised outside them — the identity
// check machine.NewServer puts around the handler it is given, or a
// handler reached any other way — meets the recovery machineServer puts
// outermost or none at all.
//
// Without it the connection is dropped rather than answered and the Get
// below fails outright. The plain-text body is what says this recovery
// answered: the surface's own writes the specification's Error as JSON.
// The line names no route, for the reason apiHandler's test gives.
func TestMachineServer_AnswersAPanicOutsideTheSurfacesOwnMiddleware(t *testing.T) {
	// Internal: NewMachineServer takes no handler that could panic.
	subject := machineGRN("acme", "bot-1")

	var served lines
	answering, client := machineListenerAround(t, recordingObservability(&served), subject,
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	resp, err := client.Get(answering + "/identity")
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	// The control: the same listener carries a request to a handler that
	// does not panic, so what the 500 below reports is the panic rather
	// than the token or the identity check refusing.
	require.Equal(t, http.StatusNoContent, resp.StatusCode)

	var out lines
	url, client := machineListenerAround(t, recordingObservability(&out), subject,
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("machine listener defect") }))

	resp, err = client.Get(url + "/identity")
	require.NoError(t, err, "the client read no answer at all")
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	require.Equal(t, http.StatusInternalServerError, resp.StatusCode)
	assert.Equal(t, "internal error\n", string(body), "no internals reach the body")

	line := decodeLine(t, &out)
	assert.Equal(t, "http panic", line["msg"])
	assert.Equal(t, float64(http.StatusInternalServerError), line["status"])
	assert.Contains(t, line["error"], "panic: machine listener defect",
		"the line is the only record this panic leaves")
}

// TestMachineProbeHandler_AnswersAPanicOnTheListenerBesideTheTLSOne is
// `serve machine`'s wiring for the port a probe reaches without a
// certificate. Nothing on that port is a spec operation, so the
// recovery this assembly puts outermost is the only one a panic here
// meets.
func TestMachineProbeHandler_AnswersAPanicOnTheListenerBesideTheTLSOne(t *testing.T) {
	// Internal: serve machine mounts no probe a test can make panic.
	var served lines
	status, _ := readiness(t, recordingObservability(&served).machineProbeHandler(presentProbe{}))
	require.Equal(t, http.StatusOK, status, "the probe this handler mounts is reachable")

	var out lines
	status, body := readiness(t, recordingObservability(&out).machineProbeHandler(panickingProbe{}))

	require.Equal(t, http.StatusInternalServerError, status)
	assert.Equal(t, "internal error\n", body, "no internals reach the body")

	line := decodeLine(t, &out)
	assert.Equal(t, "http panic", line["msg"])
	assert.Equal(t, "GET "+health.ReadyPath, line["operation"])
	assert.Contains(t, line["error"], "panic: readiness defect",
		"the line is the only record this panic leaves")
}

// submission is a message post carrying a body of n bytes.
func submission(recipient grn.GRN, n int) string {
	return `{"recipient":"` + recipient.String() + `","idempotencyKey":"key-1","body":"` +
		strings.Repeat("x", n) + `"}`
}

// postSubmission sends one message post and returns the status and the
// body that came back.
func postSubmission(t *testing.T, client *http.Client, url, body string) (int, string) {
	t.Helper()
	resp, err := client.Post(url+"/messages", "application/json", strings.NewReader(body))
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	got, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(got)
}

// TestMachineServer_RefusesARequestBodyPastTheBound holds the machine
// listener's bound on what one request may weigh. The submission schema
// bounds a body at 65536 characters (ADR-0034) and nothing enforces
// that before the whole string is in memory, so the refusal here is the
// listener's rather than the schema's.
//
// The control is the same submission inside the bound, which the engine
// refuses: without it a refusal would hold as readily for a listener
// that admits no post at all.
func TestMachineServer_RefusesARequestBodyPastTheBound(t *testing.T) {
	// Internal: NewMachineServer authenticates against Postgres first.
	sender := machineGRN("acme", "bot-1")
	recipient := machineGRN("acme", "bot-2")
	url, client := machineListenerServing(t, recordingObservability(&lines{}), sender,
		sendServer(refusalRecord{}, deniedService{}))

	status, body := postSubmission(t, client, url, submission(recipient, 1024))
	require.Equal(t, http.StatusForbidden, status, "the control: refused for whom it names")
	require.JSONEq(t, `{"kind":"permission_denied","message":"sender may not send to this recipient"}`, body)

	status, body = postSubmission(t, client, url, submission(recipient, maxRequestBody))

	assert.Equal(t, http.StatusBadRequest, status, "past the bound the body is not read at all")
	assert.JSONEq(t, `{"kind":"invalid_argument","message":"the request is not in the required form"}`, body)
}

// TestTransitCustodian_TakesTheProviderWholeOrNotAtAll holds ADR-0104's
// configuration rule: nothing set keeps every key sealed under the
// key-encryption key, everything set turns the provider on, and any
// part set alone refuses the start rather than running on a provider
// the deployment believes is there. The complete setting is the
// control each partial one is read against.
func TestTransitCustodian_TakesTheProviderWholeOrNotAtAll(t *testing.T) {
	// Internal: which custodian a start chose is not observable.
	dir := t.TempDir()
	root := writeServerRoot(t, dir)
	complete := map[envName]string{
		envTransitAddr:       "https://openbao.example:8200",
		envTransitCAFile:     root,
		envTransitTokenFile:  filepath.Join(dir, "token"),
		envTransitSigningKey: "garam-message-signing",
	}
	set := func(t *testing.T, values map[envName]string) {
		t.Helper()
		for _, name := range []envName{envTransitAddr, envTransitCAFile, envTransitTokenFile, envTransitSigningKey, envTransitCoworkKey, envTransitMount} {
			t.Setenv(string(name), values[name])
		}
	}

	set(t, nil)
	custodian, err := transitCustodian()
	require.NoError(t, err, "nothing set")
	assert.Nil(t, custodian, "nothing set keeps the keys sealed under the key-encryption key")

	set(t, complete)
	custodian, err = transitCustodian()
	require.NoError(t, err, "everything set")
	assert.NotNil(t, custodian, "everything set turns the provider on")

	without := func(name envName) map[envName]string {
		values := map[envName]string{}
		for k, v := range complete {
			if k != name {
				values[k] = v
			}
		}
		return values
	}
	spaceKeysAlone := without(envTransitSigningKey)
	spaceKeysAlone[envTransitCoworkKey] = "cowork-root"
	set(t, spaceKeysAlone)
	custodian, err = transitCustodian()
	require.NoError(t, err, "a key for the space keys alone")
	assert.Nil(t, custodian, "leaves the signing keys under the key-encryption key")

	refused := map[string]map[envName]string{
		"no address":          without(envTransitAddr),
		"no CA file":          without(envTransitCAFile),
		"no token file":       without(envTransitTokenFile),
		"no key":              without(envTransitSigningKey),
		"a mount alone":       {envTransitMount: "transit"},
		"a plain http URL":    {envTransitAddr: "http://openbao.example:8200", envTransitCAFile: root, envTransitTokenFile: complete[envTransitTokenFile], envTransitSigningKey: "k"},
		"a CA file not there": {envTransitAddr: complete[envTransitAddr], envTransitCAFile: filepath.Join(dir, "token"), envTransitTokenFile: complete[envTransitTokenFile], envTransitSigningKey: "k"},
	}
	for name, values := range refused {
		t.Run(name, func(t *testing.T) {
			set(t, values)
			_, err := transitCustodian()
			require.Error(t, err)
			assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), err.Error())
		})
	}
}

// A deployment may name Transit for the root key of the bots' work
// alone, its signing keys staying under the key file. The same setting
// without that name is refused above as "no key".
func TestTransitCustodian_TheCoworkKeyAloneSignsUnderNoTransitKey(t *testing.T) {
	// Internal: which custodian a start chose is not observable.
	dir := t.TempDir()
	for _, name := range []envName{envTransitSigningKey, envTransitMount, envTransitIdentityFile, envTransitAuthMount,
		envTransitAuthRole, envTransitNamespace} {
		t.Setenv(string(name), "")
	}
	t.Setenv(string(envTransitAddr), "https://openbao.example:8200")
	t.Setenv(string(envTransitCAFile), writeServerRoot(t, dir))
	t.Setenv(string(envTransitTokenFile), filepath.Join(dir, "token"))
	t.Setenv(string(envTransitCoworkKey), "cowork-root")

	custodian, err := transitCustodian()

	require.NoError(t, err)
	assert.Nil(t, custodian)
}

// TestTransitCustodian_HoldsTheTokenOneWayOrTheOther holds ADR-0152's
// rule: the token is a file the deployment keeps
// (GARAM_TRANSIT_TOKEN_FILE) or one garam logs in for
// (GARAM_TRANSIT_IDENTITY_FILE), never both, and the auth mount and
// role belong to the login alone. The complete
// login setting is the control each refused one is read against.
func TestTransitCustodian_HoldsTheTokenOneWayOrTheOther(t *testing.T) {
	// Internal: which custodian a start chose is not observable.
	dir := t.TempDir()
	root := writeServerRoot(t, dir)
	identity := filepath.Join(dir, "identity")
	require.NoError(t, os.WriteFile(identity, []byte("not read at start"), 0o600))
	token := filepath.Join(dir, "token")
	base := map[envName]string{
		envTransitAddr:       "https://openbao.example:8200",
		envTransitCAFile:     root,
		envTransitSigningKey: "garam-message-signing",
	}
	with := func(extra map[envName]string) map[envName]string {
		values := map[envName]string{}
		for k, v := range base {
			values[k] = v
		}
		for k, v := range extra {
			values[k] = v
		}
		return values
	}
	set := func(t *testing.T, values map[envName]string) {
		t.Helper()
		for _, name := range []envName{
			envTransitAddr, envTransitCAFile, envTransitTokenFile, envTransitSigningKey, envTransitMount,
			envTransitIdentityFile, envTransitAuthMount, envTransitAuthRole, envTransitNamespace,
		} {
			t.Setenv(string(name), values[name])
		}
	}

	for name, values := range map[string]map[envName]string{
		"the login":                   with(map[envName]string{envTransitIdentityFile: identity, envTransitAuthRole: "garam"}),
		"the login on a named mount":  with(map[envName]string{envTransitIdentityFile: identity, envTransitAuthRole: "garam", envTransitAuthMount: "workload/jwt"}),
		"the login in a namespace":    with(map[envName]string{envTransitIdentityFile: identity, envTransitAuthRole: "garam", envTransitNamespace: "garam"}),
		"the token file, the control": with(map[envName]string{envTransitTokenFile: token}),
	} {
		t.Run(name, func(t *testing.T) {
			set(t, values)
			custodian, err := transitCustodian()
			require.NoError(t, err)
			assert.NotNil(t, custodian)
		})
	}

	refused := map[string]map[envName]string{
		"both forms":                  with(map[envName]string{envTransitIdentityFile: identity, envTransitAuthRole: "garam", envTransitTokenFile: token}),
		"neither form":                with(nil),
		"the identity without role":   with(map[envName]string{envTransitIdentityFile: identity}),
		"a role with the token file":  with(map[envName]string{envTransitTokenFile: token, envTransitAuthRole: "garam"}),
		"a mount with the token file": with(map[envName]string{envTransitTokenFile: token, envTransitAuthMount: "jwt"}),
		"a namespace that climbs":     with(map[envName]string{envTransitIdentityFile: identity, envTransitAuthRole: "garam", envTransitNamespace: "../sys"}),
		"a namespace alone":           {envTransitNamespace: "garam"},
		"a mount alone":               {envTransitAuthMount: "jwt"},
		"an identity alone":           {envTransitIdentityFile: identity},
		"an identity not there":       with(map[envName]string{envTransitIdentityFile: filepath.Join(dir, "absent"), envTransitAuthRole: "garam"}),
		"a mount that climbs":         with(map[envName]string{envTransitIdentityFile: identity, envTransitAuthRole: "garam", envTransitAuthMount: "../sys"}),
	}
	for name, values := range refused {
		t.Run(name, func(t *testing.T) {
			set(t, values)
			_, err := transitCustodian()
			require.Error(t, err)
			assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), err.Error())
		})
	}

	t.Run("both forms are refused by the names the deployment set", func(t *testing.T) {
		set(t, refused["both forms"])
		_, err := transitCustodian()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "GARAM_TRANSIT_TOKEN_FILE")
		assert.Contains(t, err.Error(), "GARAM_TRANSIT_IDENTITY_FILE")
	})

	t.Run("an identity others can read", func(t *testing.T) {
		open := filepath.Join(dir, "open-identity")
		require.NoError(t, os.WriteFile(open, []byte("x"), 0o600))
		require.NoError(t, os.Chmod(open, 0o644))
		set(t, with(map[envName]string{envTransitIdentityFile: open, envTransitAuthRole: "garam"}))
		_, err := transitCustodian()
		require.Error(t, err)
		assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), err.Error())
	})
}

// TestInstanceRegistrationLimit_TakesAPositiveBoundAndNoOther holds
// that GARAM_INSTANCE_REGISTRATION_LIMIT sets the bound REG-8 names and
// cannot turn it off: unset takes the service's default, a positive
// number is the bound, and zero, a negative number and a word refuse
// the start.
func TestInstanceRegistrationLimit_TakesAPositiveBoundAndNoOther(t *testing.T) {
	t.Setenv(string(envInstanceRegistrationLimit), "")
	limit, err := instanceRegistrationLimit()
	require.NoError(t, err)
	assert.Zero(t, limit, "unset takes the app service's default")

	t.Setenv(string(envInstanceRegistrationLimit), "1000")
	limit, err = instanceRegistrationLimit()
	require.NoError(t, err)
	assert.Equal(t, 1000, limit)

	for _, raw := range []string{"0", "-1", "ten", "1.5"} {
		t.Setenv(string(envInstanceRegistrationLimit), raw)
		_, err := instanceRegistrationLimit()
		assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), raw)
	}
}

// A deployment's bound on a bot's calls of a connection is a positive
// number; nothing turns the bound off.
func TestConnectionCallLimit_TakesAPositiveBoundAndNoOther(t *testing.T) {
	t.Setenv(string(envConnectionCallLimit), "")
	limit, err := connectionCallLimit()
	require.NoError(t, err)
	assert.Zero(t, limit, "unset takes the connection service's default")

	t.Setenv(string(envConnectionCallLimit), "30")
	limit, err = connectionCallLimit()
	require.NoError(t, err)
	assert.Equal(t, 30, limit)

	for _, raw := range []string{"0", "-1", "ten"} {
		t.Setenv(string(envConnectionCallLimit), raw)
		_, err := connectionCallLimit()
		assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), raw)
	}
}

// TestBoundedBodies_AReportIsReadPastTheListenersBound holds that an
// instance's report is bounded at REP-6's 4 MiB, which its route
// answers 413 past, and every other body at maxRequestBody.
func TestBoundedBodies_AReportIsReadPastTheListenersBound(t *testing.T) {
	read := boundedBodies(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		}
	}))
	send := func(path string, size int) int {
		rec := httptest.NewRecorder()
		read.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(strings.Repeat("x", size))))
		return rec.Code
	}
	assert.Equal(t, http.StatusOK, send(machineapi.ReportPath, 2*maxRequestBody), "a report past the listener's bound")
	assert.Equal(t, http.StatusRequestEntityTooLarge, send(machineapi.ReportPath, bot.ReportMaxBytes+1), "a report past REP-6's")
	assert.Equal(t, http.StatusRequestEntityTooLarge, send("/cluster-connection/v1alpha1/clusters/self/keys", 2*maxRequestBody),
		"the control: any other body past the listener's bound")
}

// The probe port answers no /metrics, and the metrics port does.
func TestMachineHandlers_AnswerMetricsOnTheirOwnPortAlone(t *testing.T) {
	// Internal: the two handlers are the composition root's.
	var out lines
	obs := recordingObservability(&out)
	status := func(h http.Handler) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		return rec.Code
	}
	assert.Equal(t, http.StatusNotFound, status(obs.machineProbeHandler()))
	assert.Equal(t, http.StatusOK, status(obs.machineMetricsHandler()))
}
