//go:build leakcheck

package e2e_test

import (
	"bufio"
	"bytes"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// TestRemoteWords_AreKeptNowhere carries words, a file's name and a
// login value from a phone to a PC through `serve api`, opens them there,
// and then searches the database, the process's log and its memory for
// each. The server is handed only what the phone sealed, so none may be
// found. It reads the memory of its own child from /proc, so it runs on
// Linux alone, by `make -C platform leakcheck-remote`.
func TestRemoteWords_AreKeptNowhere(t *testing.T) {
	ctx := t.Context()
	databaseURL := migrated(t)
	pool, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	mark := hex.EncodeToString(randomBytes(t, 8))
	secrets := map[string]string{
		"words":       "점검하는 말 " + mark,
		"file name":   "급여명세-" + mark + ".xlsx",
		"login value": "leak-password-" + mark,
	}

	// Controls: what the server is handed in the clear, which the same
	// searches must find, or they would pass by looking nowhere. Their mark
	// is another, so that the secrets' mark is looked for by itself, which
	// finds a secret that was kept in part or with its other letters
	// written as escapes.
	control := hex.EncodeToString(randomBytes(t, 8))
	deviceName := "control-device-" + control
	header := "control-header-" + control

	ada := grn.New(grn.RootOwner, user.ServiceType, "leak-"+control)
	require.NoError(t, userpg.New(pool).Create(ctx, user.New(ada, "leak-"+control)))

	bin := buildGaram(t)
	addr, opsAddr := freeAddr(t), freeAddr(t)
	var logs bytes.Buffer
	cmd := exec.Command(bin, "serve", "api")
	_, _, _, rootFile := machineKeyMaterialFiles(t)
	cmd.Env = append([]string{
		"GARAM_DATABASE_URL=" + databaseURL,
		"GARAM_HTTP_ADDR=" + addr,
		"GARAM_METRICS_ADDR=" + opsAddr,
		"GARAM_REMOTE_DEVICES=true",
		spaceKeysEnv(t),
	}, policyEnv(t, rootFile)...)
	cmd.Stdout = &logs
	cmd.Stderr = &logs
	require.NoError(t, cmd.Start())
	stopped := false
	stop := func() {
		if !stopped {
			stopped = true
			_ = cmd.Process.Signal(syscall.SIGTERM)
			_ = cmd.Wait()
		}
	}
	t.Cleanup(stop)
	waitForProbe(t, "http://"+opsAddr+livePath, &logs)

	base := "http://" + addr
	pc := newLeakDevice(t, ada, remote.KindPC, remote.RoleBoth, deviceName)
	phone := newLeakDevice(t, ada, remote.KindPhone, remote.RoleViewer, deviceName)
	atPC, pcSession := appSession(t, pool, base, ada, header)
	atPhone, phoneSession := appSession(t, pool, base, ada, header)

	list, err := remote.Begin(ada.String(), time.Now().UnixMilli(), pc.object, pc.approval)
	require.NoError(t, err)
	first := list.Entries()[0]
	atPC.do(t, http.StatusCreated, "POST", "/v1/me/remote/lists", apigen.RemoteListBegin{Entry: signed(first)})
	adds := pc.adds(t, list, phone)
	atPC.do(t, http.StatusCreated, "POST", "/v1/me/remote/lists/"+list.ID().String()+"/entries", signed(adds))
	require.NoError(t, list.Take(adds))
	atPC.claim(t, pc, pcSession)
	atPhone.claim(t, phone, phoneSession)

	stream := atPC.follow(t, pc)
	word, err := remote.NewWord(remote.SayChatWrite, nil, remote.ChatWriteData{Chat: "leak-chat",
		Text:      secrets["words"] + " / " + secrets["file name"] + " / " + secrets["login value"],
		WrittenAt: time.Now().UnixMilli(),
	})
	require.NoError(t, err)
	body, err := word.Bytes()
	require.NoError(t, err)
	now := time.Now().UnixMilli()
	last, _ := list.Newest()
	envelope, err := remote.Seal(remote.Head{
		Account: ada.String(), At: now, Class: remote.ClassKept, From: phone.object.ID(), Key: 1, List: last,
		Number: 1, Suite: remote.SuiteChaCha, To: pc.object.ID(), Until: now + time.Minute.Milliseconds(),
	}, body, pc.receiving.PublicKey().Bytes(), phone.identity)
	require.NoError(t, err)
	sent := apigen.RemoteEnvelopeSend{Envelope: apigen.RemoteEnvelope{Head: b64(envelope.Head),
		Signature: b64(envelope.Signature), Ciphertext: b64(envelope.Ciphertext)}}
	atPhone.do(t, http.StatusCreated, "POST", "/v1/me/remote/envelopes", sent)
	// A second sending of the number, which the server refuses or passes
	// over, takes the paths that report.
	atPhone.send(t, "POST", "/v1/me/remote/envelopes", sent)

	// The words came through: the PC opens what its stream gave it.
	got := stream.envelope(t)
	taken, err := remote.Recipient{
		Account: ada.String(), Self: pc.object.ID(), List: list,
		Key:     func(int64, int64) *ecdh.PrivateKey { return pc.receiving },
		Numbers: func(remote.Hash) *remote.Numbers { return nil },
	}.Open(got, time.Now().UnixMilli())
	require.NoError(t, err)
	opened, err := taken.Word()
	require.NoError(t, err)
	for name, secret := range secrets {
		require.Contains(t, string(opened.Data), secret, "the %s did not come through", name)
	}

	// The mark is looked for with the secrets from here on.
	secrets["mark of the secrets"] = mark

	// The memory is read while the process runs and the stream is open.
	needles := map[string]string{"control header": header}
	for name, secret := range secrets {
		needles[name] = secret
	}
	inMemory := searchMemory(t, cmd.Process.Pid, needles)
	assert.NotZero(t, inMemory["control header"], "the search of the memory finds nothing")
	for name := range secrets {
		assert.Zero(t, inMemory[name], "the %s is in the server's memory", name)
	}

	assert.NotZero(t, searchRows(t, pool, deviceName), "the search of the database finds nothing")
	for name, secret := range secrets {
		assert.Zero(t, searchRows(t, pool, secret), "the %s is in the database", name)
	}

	stop()
	written := logs.String()
	require.NotEmpty(t, written, "the process wrote no log")
	unlogged := map[string]string{"device name": deviceName, "envelope head": b64(envelope.Head),
		"envelope body": b64(envelope.Ciphertext)[:64]}
	for name, secret := range secrets {
		unlogged[name] = secret
	}
	for name, secret := range unlogged {
		for _, form := range forms(secret) {
			assert.NotContains(t, written, form, "the %s is in the log", name)
		}
	}
}

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	_, err := rand.Read(b)
	require.NoError(t, err)
	return b
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func signed(s remote.Signed) apigen.RemoteSignedDocument {
	return apigen.RemoteSignedDocument{Document: b64(s.Document), Signature: b64(s.Signature)}
}

// forms is secret as it is and as the usual encodings write it. Base64
// writes it in one of three ways by where in a longer text it starts, so
// each is here, without the characters its neighbours decide.
func forms(secret string) []string {
	out := []string{secret, hex.EncodeToString([]byte(secret))}
	for before := range 3 {
		bytesOf := append(make([]byte, before), secret...)
		for _, alphabet := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
			written := alphabet.EncodeToString(bytesOf)
			// The characters that hold a bit of what came before, and
			// the last where it holds room for what comes after.
			written = written[(before*8+5)/6:]
			if len(bytesOf)%3 != 0 {
				written = written[:len(written)-1]
			}
			out = append(out, written)
		}
	}
	return out
}

func TestRemoteWords_AreFoundInsideALongerBase64(t *testing.T) {
	secret := "점검하는 말 " + hex.EncodeToString(randomBytes(t, 8))
	for before := range 7 {
		for after := range 4 {
			longer := append(append(randomBytes(t, before), secret...), randomBytes(t, after)...)
			for _, alphabet := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding} {
				written := alphabet.EncodeToString(longer)
				assert.True(t, slices.ContainsFunc(forms(secret), func(form string) bool {
					return strings.Contains(written, form)
				}), "with %d bytes before and %d after", before, after)
			}
		}
	}
}

// searchRows counts the rows, of every table, that hold secret.
func searchRows(t *testing.T, pool *pgxpool.Pool, secret string) int {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT tablename FROM pg_tables WHERE schemaname = 'public'`)
	require.NoError(t, err)
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	found := 0
	for _, table := range tables {
		for _, form := range forms(secret) {
			var n int
			require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM `+
				pgx.Identifier{table}.Sanitize()+` t WHERE strpos(t::text, $1) > 0`, form).Scan(&n))
			found += n
		}
	}
	return found
}

// searchMemory counts, for each needle, the places of pid's readable
// memory that hold it in one of its forms.
func searchMemory(t *testing.T, pid int, needles map[string]string) map[string]int {
	t.Helper()
	maps, err := os.Open(fmt.Sprintf("/proc/%d/maps", pid))
	require.NoError(t, err)
	defer func() { _ = maps.Close() }()
	memory, err := os.Open(fmt.Sprintf("/proc/%d/mem", pid))
	require.NoError(t, err)
	defer func() { _ = memory.Close() }()

	const chunk, overlap = 1 << 20, 4096
	buffer := make([]byte, chunk+overlap)
	found := map[string]int{}
	read := 0
	lines := bufio.NewScanner(maps)
	for lines.Scan() {
		var from, to uint64
		var access string
		_, err := fmt.Sscanf(lines.Text(), "%x-%x %s", &from, &to, &access)
		require.NoError(t, err)
		if !strings.HasPrefix(access, "r") || strings.Contains(lines.Text(), "[v") {
			continue
		}
		for at := from; at < to; at += chunk {
			n, err := memory.ReadAt(buffer[:min(uint64(len(buffer)), to-at)], int64(at))
			// A page that was given back reads as an error.
			if err != nil && !errors.Is(err, io.EOF) && n == 0 {
				continue
			}
			read += n
			for name, needle := range needles {
				for _, form := range forms(needle) {
					found[name] += bytes.Count(buffer[:n], []byte(form))
				}
			}
		}
	}
	require.NoError(t, lines.Err())
	require.NotZero(t, read, "none of the memory was read")
	return found
}

type leakDevice struct {
	owner              grn.GRN
	identity, approval *ecdsa.PrivateKey
	receiving          *ecdh.PrivateKey
	receivingAES       *ecdh.PrivateKey
	object             remote.Device
}

func newLeakDevice(t *testing.T, owner grn.GRN, kind remote.Kind, role remote.Role, name string) leakDevice {
	t.Helper()
	d := leakDevice{owner: owner}
	var err error
	d.identity, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	d.approval, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	d.receiving, err = ecdh.X25519().GenerateKey(rand.Reader)
	require.NoError(t, err)
	d.receivingAES, err = ecdh.P256().GenerateKey(rand.Reader)
	require.NoError(t, err)
	identity, err := d.identity.PublicKey.Bytes()
	require.NoError(t, err)
	approval, err := d.approval.PublicKey.Bytes()
	require.NoError(t, err)
	d.object = remote.Device{
		ApprovalKey: &remote.ApprovalKey{Alg: remote.AlgorithmP256, Key: approval},
		IdentityKey: identity, Kind: kind, Name: name, Role: role,
		Suites: []int64{remote.SuiteChaCha, remote.SuiteAES},
	}
	d.object.KeyDocument, err = remote.KeyDocument{
		Account: owner.String(), At: time.Now().UnixMilli(), Device: d.object.ID(), Sequence: 1,
		// A key has one curve, so each suite has a key of its own.
		Keys: []remote.ReceivingKey{
			{Key: d.receiving.PublicKey().Bytes(), Number: 1, Suites: []int64{remote.SuiteChaCha}},
			{Key: d.receivingAES.PublicKey().Bytes(), Number: 2, Suites: []int64{remote.SuiteAES}},
		},
	}.Sign(d.identity)
	require.NoError(t, err)
	return d
}

// adds is the entry by which d adds other to list, after the two went
// through an approval by a code that d shows.
func (d leakDevice) adds(t *testing.T, list *remote.List, other leakDevice) remote.Signed {
	t.Helper()
	now := time.Now()
	sponsor := remote.AsListed{List: list, Device: d.object, Identity: d.identity, Adds: other.object.Kind}
	newcomer := remote.AsNew{Account: d.owner.String(), Device: other.object, Identity: other.identity}
	offered, showing, err := sponsor.ShowCode(now)
	require.NoError(t, err)
	scan, err := newcomer.Scan(showing.Code(), now)
	require.NoError(t, err)
	own, proof, _, err := scan.Offer(offered, now)
	require.NoError(t, err)
	checked, err := showing.Offer(own, proof, now)
	require.NoError(t, err)
	entry, err := list.SignAdd(checked, now, d.approval)
	require.NoError(t, err)
	return entry
}

// leakClient is one app session against the running process.
type leakClient struct {
	base, token, header string
}

// appSession signs owner in as an app by the rows a sign-in leaves, and
// answers who presents it and its session's ID.
func appSession(t *testing.T, pool *pgxpool.Pool, base string, owner grn.GRN, header string) (leakClient, string) {
	t.Helper()
	token := "leak-" + hex.EncodeToString(randomBytes(t, 24))
	var id string
	require.NoError(t, pool.QueryRow(t.Context(), `INSERT INTO sessions (token_hash, user_grn, created_at,
			expires_at, kind, name, refresh_hash, refresh_expires_at, cnf_jkt, last_used_at, authenticated_at)
		VALUES (encode(sha256($1::bytea), 'hex'), $2, now(), now() + interval '1 day', 'cli', 'desktop',
			encode(sha256(('refresh ' || $1)::bytea), 'hex'), now() + interval '1 day', repeat('k', 43), now(), now())
		RETURNING id::text`, token, owner.String()).Scan(&id))
	return leakClient{base: base, token: token, header: header}, id
}

func (c leakClient) request(t *testing.T, method, path string, body any) *http.Request {
	t.Helper()
	var sent []byte
	if body != nil {
		var err error
		sent, err = json.Marshal(body)
		require.NoError(t, err)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, c.base+path, bytes.NewReader(sent))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Leak-Control", c.header)
	return req
}

func (c leakClient) send(t *testing.T, method, path string, body any) (int, string) {
	t.Helper()
	resp, err := http.DefaultClient.Do(c.request(t, method, path, body))
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	got, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(got)
}

func (c leakClient) do(t *testing.T, want int, method, path string, body any) {
	t.Helper()
	status, got := c.send(t, method, path, body)
	require.Equal(t, want, status, "%s %s: %s", method, path, got)
}

func (c leakClient) claim(t *testing.T, d leakDevice, session string) {
	t.Helper()
	claim, err := remote.Claim{Account: d.owner.String(), At: time.Now().UnixMilli(), Device: d.object.ID(),
		Session: session}.Sign(d.identity)
	require.NoError(t, err)
	c.do(t, http.StatusNoContent, "PUT", "/v1/me/remote/devices/"+d.object.ID().String()+"/session", signed(claim))
}

type leakStream struct{ lines *bufio.Scanner }

// follow opens d's stream, which ends with the process.
func (c leakClient) follow(t *testing.T, d leakDevice) leakStream {
	t.Helper()
	resp, err := http.DefaultClient.Do(c.request(t, "GET", "/v1/me/remote/devices/"+d.object.ID().String()+"/stream", nil))
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	t.Cleanup(func() { _ = resp.Body.Close() })
	lines := bufio.NewScanner(resp.Body)
	lines.Buffer(nil, 1<<20)
	return leakStream{lines: lines}
}

// envelope reads the stream up to its first envelope.
func (s leakStream) envelope(t *testing.T) remote.Envelope {
	t.Helper()
	name := ""
	for s.lines.Scan() {
		line := s.lines.Text()
		if said, ok := strings.CutPrefix(line, "event: "); ok {
			name = said
			continue
		}
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok || name != "envelope" {
			continue
		}
		var wire apigen.RemoteEnvelope
		require.NoError(t, json.Unmarshal([]byte(data), &wire))
		var out remote.Envelope
		for text, into := range map[string]*[]byte{wire.Head: (*[]byte)(&out.Head),
			wire.Signature: (*[]byte)(&out.Signature), wire.Ciphertext: (*[]byte)(&out.Ciphertext)} {
			decoded, err := base64.RawURLEncoding.DecodeString(text)
			require.NoError(t, err)
			*into = decoded
		}
		return out
	}
	t.Fatalf("the stream ended with no envelope: %v", s.lines.Err())
	return remote.Envelope{}
}
