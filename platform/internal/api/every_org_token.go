package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"hash/fnv"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
)

// The next-page token of a list of every organization holds a place for
// each part that has answered something, and is sent in a URL: it is
// binary, so that of 100 organizations stays under 4 KB.

// places is where the page before ended in each part of a list of every
// organization, by a hash of the part, so one that was not read is
// neither skipped nor told twice when it is read again.
type places struct {
	// held is by the hash as a token writes it, short or long.
	held map[string]listfilter.Cursor
	// shared marks the parts of the reader whose short hash another of
	// their parts has too.
	shared map[string]bool
}

func newPlaces() places {
	return places{held: map[string]listfilter.Cursor{}, shared: map[string]bool{}}
}

// A part is written by the short hash, unless another of the reader's
// parts has the same: an organization's identifier is chosen by whoever
// makes it, and one must not take another's place.
const (
	shortHash = 4
	longHash  = 16
)

func shortOf(part string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(part))
	return string(h.Sum(nil))
}

func longOf(part string) string {
	sum := sha256.Sum256([]byte(part))
	return string(sum[:longHash])
}

// apart keeps the parts of one reader from sharing a place. Those that
// would are written by the long hash, and one whose place was written
// before they met is read from its start, which repeats lines and drops
// none.
func (p places) apart(ctx context.Context, parts []string) {
	first := map[string]string{}
	for _, part := range parts {
		short := shortOf(part)
		other, met := first[short]
		if !met {
			first[short] = part
			continue
		}
		p.shared[part], p.shared[other] = true, true
		delete(p.held, short)
		slog.WarnContext(ctx, "two parts of a list share a short hash",
			slog.String("part", part), slog.String("other", other))
	}
}

// after is where part ended, zero at its start.
func (p places) after(part string) listfilter.Cursor {
	if c, ok := p.held[longOf(part)]; ok || p.shared[part] {
		return c
	}
	return p.held[shortOf(part)]
}

func (p places) set(part string, c listfilter.Cursor) {
	long := longOf(part)
	if _, ok := p.held[long]; ok || p.shared[part] {
		p.held[long] = c
		return
	}
	p.held[shortOf(part)] = c
}

// placesVersion begins a token of places. No token of one list begins
// with it, which are JSON.
const placesVersion = 1

// What begins a place: how its key and its identifier are written, as
// the text they are or the shorter value that writes back to exactly
// that text, and which hash of its part follows.
const (
	keyText     = iota
	keyTime     // a time of whole microseconds
	keyStage    // a stage under 256 and such a time
	keyNumber   // a count
	idUUID      = 0x80
	hashLong    = 0x40
	keyKindMask = hashLong - 1
	timeBytes   = 7
)

// token answers p as the string a caller sends back.
func (p places) token() string {
	out := []byte{placesVersion}
	for _, hash := range slices.Sorted(maps.Keys(p.held)) {
		c := p.held[hash]
		kind, key := packKey(c.Key)
		id := appendText(nil, c.ID)
		if u, err := uuid.Parse(c.ID); err == nil && u.String() == c.ID {
			kind, id = kind|idUUID, u[:]
		}
		if len(hash) == longHash {
			kind |= hashLong
		}
		out = append(append(append(append(out, kind), hash...), key...), id...)
	}
	return base64.RawURLEncoding.EncodeToString(out)
}

func appendText(b []byte, s string) []byte {
	return append(binary.AppendUvarint(b, uint64(len(s))), s...)
}

func packTime(s string) ([]byte, bool) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || t.UnixMicro() < 0 || time.UnixMicro(t.UnixMicro()).UTC().Format(time.RFC3339Nano) != s {
		return nil, false
	}
	return binary.BigEndian.AppendUint64(nil, uint64(t.UnixMicro()))[8-timeBytes:], true
}

func packKey(s string) (byte, []byte) {
	if b, ok := packTime(s); ok {
		return keyTime, b
	}
	if stage, at, found := strings.Cut(s, " "); found {
		n, err := strconv.ParseUint(stage, 10, 8)
		if b, ok := packTime(at); ok && err == nil && strconv.FormatUint(n, 10) == stage {
			return keyStage, append([]byte{byte(n)}, b...)
		}
	}
	if n, err := strconv.ParseUint(s, 10, 64); err == nil && strconv.FormatUint(n, 10) == s {
		return keyNumber, binary.AppendUvarint(nil, n)
	}
	return keyText, appendText(nil, s)
}

// tokenReader reads a token from its start and keeps that it ran short
// or held what none writes.
type tokenReader struct {
	rest []byte
	bad  bool
}

func (r *tokenReader) take(n uint64) []byte {
	if n > uint64(len(r.rest)) {
		r.bad, r.rest = true, nil
		return nil
	}
	out := r.rest[:n]
	r.rest = r.rest[n:]
	return out
}

func (r *tokenReader) number() uint64 {
	n, size := binary.Uvarint(r.rest)
	if size <= 0 {
		r.bad, r.rest = true, nil
		return 0
	}
	r.rest = r.rest[size:]
	return n
}

func (r *tokenReader) time() string {
	var whole [8]byte
	copy(whole[8-timeBytes:], r.take(timeBytes))
	return time.UnixMicro(int64(binary.BigEndian.Uint64(whole[:]))).UTC().Format(time.RFC3339Nano)
}

func (r *tokenReader) place() (string, listfilter.Cursor) {
	var kind byte
	if b := r.take(1); !r.bad {
		kind = b[0]
	}
	size := uint64(shortHash)
	if kind&hashLong != 0 {
		size = longHash
	}
	hash := string(r.take(size))
	var c listfilter.Cursor
	switch kind & keyKindMask {
	case keyText:
		c.Key = string(r.take(r.number()))
	case keyTime:
		c.Key = r.time()
	case keyStage:
		if b := r.take(1); !r.bad {
			c.Key = strconv.Itoa(int(b[0])) + " " + r.time()
		}
	case keyNumber:
		c.Key = strconv.FormatUint(r.number(), 10)
	default:
		r.bad = true
	}
	if kind&idUUID == 0 {
		c.ID = string(r.take(r.number()))
	} else if u, err := uuid.FromBytes(r.take(16)); err == nil {
		c.ID = u.String()
	}
	return hash, c
}

// placesOf reads the token a caller sent, nil or empty at the start.
func placesOf(token *string) (places, error) {
	out := newPlaces()
	if token == nil || *token == "" {
		return out, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(*token)
	if err != nil || len(raw) < 2 || raw[0] != placesVersion {
		return places{}, listfilter.ErrToken
	}
	r := &tokenReader{rest: raw[1:]}
	for len(r.rest) > 0 {
		hash, c := r.place()
		if r.bad {
			return places{}, listfilter.ErrToken
		}
		out.held[hash] = c
	}
	return out, nil
}
