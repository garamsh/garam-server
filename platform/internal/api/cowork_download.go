package api

import (
	"errors"
	"iter"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
)

// slowestTaken is the bytes a second an answer is taken at least, past
// its first minute: a download keeps its place no longer, and one cut
// off is taken up by a range.
const slowestTaken = 256 << 10

// A file is read whole or by one range (garam's ADR-0387 decision 3).
// Who asks is decided on every request, a range's too, so access taken
// away ends with the next one.

// GetCoworkFile downloads the file of a file page, a registered bot
// too. It is only ever saved, never rendered.
func (s *Server) GetCoworkFile(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID, params apigen.GetCoworkFileParams) {
	// Every answer has these, a refusal too.
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, no-store")

	c, in, err := s.coworkPastOn(r, orgSlug, org.ActionDocumentRead, id, s.actor, false)
	if err != nil {
		writeError(w, err)
		return
	}
	version := 0
	if params.Version != nil {
		if version = *params.Version; version < 1 {
			writeError(w, document.ErrVersion)
			return
		}
	}
	release, err := s.holdPiece(r, c, document.Receiving)
	if err != nil {
		writeError(w, err)
		return
	}
	defer release()
	f, err := s.cowork.File(r.Context(), c.org, id, in.home, version)
	if err == nil {
		err = s.givenOne(r, f.Outside)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	tag := `"` + f.Tag + `"`
	asked := byteRange{to: f.Size - 1}
	// A HEAD asks what the whole would be, and a range is a GET's (RFC
	// 9110 section 14.2).
	head := r.Method == http.MethodHead
	if !head && params.Range != nil && (params.IfRange == nil || *params.IfRange == tag) {
		var satisfiable bool
		if asked, satisfiable = rangeOf(*params.Range, f.Size); !satisfiable {
			h.Set("Accept-Ranges", "bytes")
			h.Set("ETag", tag)
			h.Set("Content-Range", "bytes */"+strconv.FormatInt(f.Size, 10))
			rangeNotSatisfiable(w)
			return
		}
	}

	begin := func() {
		h.Set("Content-Type", servedType(f.MediaType))
		h.Set("Content-Length", strconv.FormatInt(asked.to-asked.from+1, 10))
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
		h.Set("Accept-Ranges", "bytes")
		h.Set("ETag", tag)
		if !asked.partial {
			w.WriteHeader(http.StatusOK)
			return
		}
		h.Set("Content-Range", "bytes "+strconv.FormatInt(asked.from, 10)+"-"+strconv.FormatInt(asked.to, 10)+
			"/"+strconv.FormatInt(f.Size, 10))
		w.WriteHeader(http.StatusPartialContent)
	}
	if head {
		begin()
		return
	}
	sendPieces(w, asked.to-asked.from+1, begin, f.Read(r.Context(), asked.from, asked.to))
}

// sendPieces answers size bytes, a piece at a time, after begin writes
// the headers.
func sendPieces(w http.ResponseWriter, size int64, begin func(), pieces iter.Seq2[[]byte, error]) {
	// The headers wait for the first piece, so a file that is not read
	// at all is refused.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	defer func() { _ = rc.SetWriteDeadline(time.Time{}) }()
	begun := false
	end := time.Now().Add(pieceTime + time.Duration(size/slowestTaken)*time.Second)
	for data, err := range pieces {
		if err != nil {
			if !begun {
				writeError(w, err)
				return
			}
			// The connection is dropped, so that no reader takes what it
			// has for the whole of what the headers named.
			panic(http.ErrAbortHandler)
		}
		if !begun {
			begin()
			begun = true
		}
		by := time.Now().Add(pieceTime)
		if end.Before(by) {
			by = end
		}
		_ = rc.SetWriteDeadline(by)
		if _, err := w.Write(data); err != nil {
			return
		}
		// The next piece is read once this one has left.
		if err := rc.Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return
		}
	}
	if !begun {
		begin()
	}
}

// rangeNotSatisfiable refuses a range that holds none of the file, whose
// headers say how long it is.
func rangeNotSatisfiable(w http.ResponseWriter) {
	const status = http.StatusRequestedRangeNotSatisfiable
	body := problemOf(w, errorx.New(errorx.KindInvalidArgument, "the range holds no byte of the file"))
	body.Status, body.Title = status, http.StatusText(status)
	writeProblem(w, status, body)
}

// servedType is the Content-Type of a file of the checked type: a
// picture, a PDF, a sound and a video are what they are, and anything
// else is opaque bytes.
func servedType(media string) string {
	switch cowork.MediaType(media) {
	case cowork.MediaPNG, cowork.MediaJPEG, cowork.MediaGIF, cowork.MediaWebP, cowork.MediaPDF,
		cowork.MediaMP4, cowork.MediaWebM, cowork.MediaMP3, cowork.MediaOgg, cowork.MediaWAV:
		return media
	}
	return string(cowork.MediaBinary)
}

// byteRange is the bytes from from to to of a file, both counted in.
type byteRange struct {
	from, to int64
	// partial is set where a range was asked for.
	partial bool
}

// rangeOf reads a Range header against a file of size bytes (RFC 9110
// section 14). What is not one range of bytes is ignored, and the whole
// file answered; false is a range that holds none of the file.
func rangeOf(header string, size int64) (byteRange, bool) {
	whole := byteRange{to: size - 1}
	unit, spec, ok := strings.Cut(header, "=")
	if !ok || !strings.EqualFold(unit, "bytes") {
		return whole, true
	}
	first, last, ok := strings.Cut(strings.TrimSpace(spec), "-")
	if !ok {
		return whole, true
	}
	if first == "" {
		n, ok := position(last)
		if !ok {
			return whole, true
		}
		if n == 0 || size == 0 {
			return byteRange{}, false
		}
		return byteRange{from: max(0, size-n), to: size - 1, partial: true}, true
	}
	from, ok := position(first)
	if !ok {
		return whole, true
	}
	to := size - 1
	if last != "" {
		n, ok := position(last)
		if !ok || n < from {
			return whole, true
		}
		to = min(to, n)
	}
	if from >= size {
		return byteRange{}, false
	}
	return byteRange{from: from, to: to, partial: true}, true
}

// position reads the digits of a range; one past what a number holds is
// past every file.
func position(digits string) (int64, bool) {
	if digits == "" || strings.Trim(digits, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return math.MaxInt64, true
	}
	return n, true
}
