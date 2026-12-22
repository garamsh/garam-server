package api

import (
	"encoding/base64"
	"encoding/binary"
	"hash/fnv"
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
type places map[uint32]listfilter.Cursor

func partOf(part string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(part))
	return h.Sum32()
}

// after is where part ended, zero at its start.
func (p places) after(part string) listfilter.Cursor { return p[partOf(part)] }

func (p places) set(part string, c listfilter.Cursor) { p[partOf(part)] = c }

// placesVersion begins a token of places. No token of one list begins
// with it, which are JSON.
const placesVersion = 1

// What a key and an identifier are written as: the text they are, or
// the shorter value that writes back to exactly that text.
const (
	keyText     = iota
	keyTime     // a time of whole microseconds
	keyStage    // a stage under 256 and such a time
	keyNumber   // a count
	idUUID      = 0x80
	keyKindMask = idUUID - 1
	timeBytes   = 7
)

// token answers p as the string a caller sends back.
func (p places) token() string {
	out := []byte{placesVersion}
	for _, part := range slices.Sorted(maps.Keys(p)) {
		c := p[part]
		kind, key := packKey(c.Key)
		id := appendText(nil, c.ID)
		if u, err := uuid.Parse(c.ID); err == nil && u.String() == c.ID {
			kind, id = kind|idUUID, u[:]
		}
		out = binary.BigEndian.AppendUint32(out, part)
		out = append(append(append(out, kind), key...), id...)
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

func (r *tokenReader) place() (uint32, listfilter.Cursor) {
	var part uint32
	if b := r.take(4); !r.bad {
		part = binary.BigEndian.Uint32(b)
	}
	var kind byte
	if b := r.take(1); !r.bad {
		kind = b[0]
	}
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
	return part, c
}

// placesOf reads the token a caller sent, nil or empty at the start.
func placesOf(token *string) (places, error) {
	out := places{}
	if token == nil || *token == "" {
		return out, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(*token)
	if err != nil || len(raw) < 2 || raw[0] != placesVersion {
		return nil, listfilter.ErrToken
	}
	r := &tokenReader{rest: raw[1:]}
	for len(r.rest) > 0 {
		part, c := r.place()
		if r.bad {
			return nil, listfilter.ErrToken
		}
		out[part] = c
	}
	return out, nil
}
