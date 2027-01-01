package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"iter"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// A file is read by range, a piece at a time (ADR-0385 decision 3).

const (
	// openedPieces is how many pieces opened lately a process keeps,
	// 64 MiB of them: a reader of a PDF asks for one piece many times.
	openedPieces = 16
	// openedLasts is how long one is kept.
	openedLasts = time.Minute
)

// File implements document.FileStore.
func (s *Store) File(ctx context.Context, org grn.GRN, id, reach string, version int) (document.File, error) {
	var f document.File
	var err error
	// A file that went between the reads of the page and of its file, to
	// a purge or a replacement, is read again.
	for range txTries {
		var n document.Node
		if n, err = s.node(ctx, org, id, reach); err != nil {
			return document.File{}, err
		}
		if f, err = s.fileAt(ctx, org, n, version); !errors.Is(err, document.ErrNoFile) {
			f.Outside = n.Outside
			return f, err
		}
	}
	return document.File{}, err
}

// fileAt answers the file n had at version, 0 or its own for the one it
// has, ErrNoFile where there is none or none was recorded.
func (s *Store) fileAt(ctx context.Context, org grn.GRN, n document.Node, version int) (document.File, error) {
	if n.Kind != document.NodeFile {
		return document.File{}, document.ErrNotFile
	}
	q := s.reads()
	if version != 0 && version != n.Version {
		if version < 1 || version > n.Version {
			return document.File{}, document.ErrVersion
		}
		of, err := q.VersionFile(ctx, db.VersionFileParams{NodeID: mustID(n.ID), Version: int32(version)})
		if err != nil {
			return document.File{}, pgxerr.Classify(err, "read a version's file", document.ErrNoFile, nil)
		}
		if !of.Valid {
			return document.File{}, document.ErrNoFile
		}
		return s.storedFile(ctx, q, org, of, n.Title)
	}
	switch {
	case n.File == nil:
		return document.File{}, document.ErrNoFile
	case n.File.ID == "":
		return databaseFile(ctx, q, org, n)
	}
	return s.storedFile(ctx, q, org, mustID(n.File.ID), n.Title)
}

// databaseFile is the file of a page the database keeps whole, as an
// earlier server wrote it. Its type is read from its bytes, and its tag
// too, since it has no ID another write would change.
func databaseFile(ctx context.Context, q *queries, org grn.GRN, n document.Node) (document.File, error) {
	data, err := q.fileData(ctx, org, mustID(n.ID))
	if err != nil {
		return document.File{}, err
	}
	sum := sha256.Sum256(data)
	return document.File{
		Name: n.Title, MediaType: string(cowork.FileType(n.Title, data[:min(len(data), cowork.PieceSize)])),
		Size: int64(len(data)), Tag: hex.EncodeToString(sum[:]),
		Read: func(_ context.Context, from, to int64) iter.Seq2[[]byte, error] {
			return func(yield func([]byte, error) bool) {
				if from >= 0 && from < int64(len(data)) && from <= to {
					yield(data[from:min(to+1, int64(len(data)))], nil)
				}
			}
		},
	}, nil
}

// storedFile is the finished file id of the store, named title where it
// was sent without a name.
func (s *Store) storedFile(ctx context.Context, q *queries, org grn.GRN, id pgtype.UUID, title string) (document.File, error) {
	if s.files.Store == nil {
		return document.File{}, document.ErrFilesUnavailable
	}
	b, err := q.GetBlob(ctx, db.GetBlobParams{OrgGrn: org.String(), ID: id})
	if err != nil {
		return document.File{}, pgxerr.Classify(err, "read a file", document.ErrNoFile, nil)
	}
	info, err := q.openBlobInfo(ctx, org, b)
	if err != nil {
		return document.File{}, err
	}
	key, err := q.blobKey(ctx, org, b)
	if err != nil {
		return document.File{}, err
	}
	pieces, err := q.ListPieces(ctx, b.ID)
	if err != nil {
		return document.File{}, pgxerr.Classify(err, "read a file's pieces", nil, nil)
	}
	if len(pieces) != cowork.PieceCount(b.Size) {
		return document.File{}, document.ErrNoFile
	}
	if info.Name != "" {
		title = info.Name
	}
	return document.File{
		Name: title, MediaType: info.MediaType, Size: b.Size, Tag: info.ID,
		Read: func(ctx context.Context, from, to int64) iter.Seq2[[]byte, error] {
			return func(yield func([]byte, error) bool) {
				first, last, ok := cowork.PiecesOf(b.Size, from, to)
				if !ok {
					return
				}
				for i := first; i <= last; i++ {
					data, err := s.openedPiece(ctx, key, b, pieces[i])
					if err != nil {
						yield(nil, err)
						return
					}
					start := int64(i) * cowork.PieceSize
					if !yield(data[max(0, from-start):min(int64(len(data)), to-start+1)], nil) {
						return
					}
				}
			}
		},
	}, nil
}

// openedPiece is readPiece that keeps what it opened for a while. The
// caller does not change what it gets.
func (s *Store) openedPiece(ctx context.Context, key cowork.FileKey, b db.CoworkBlob, p db.ListPiecesRow) ([]byte, error) {
	at := cowork.Piece{File: uuidString(b.ID), Size: b.Size, Number: int(p.Number), Object: uuidString(p.ObjectID)}
	if data, ok := s.opened.get(at); ok {
		return data, nil
	}
	data, err := s.readPiece(ctx, key, b, p)
	if err != nil {
		return nil, err
	}
	s.opened.put(at, data)
	return data, nil
}

// pieceCache holds the pieces opened last, by the place each is sealed
// to, the latest used last.
type pieceCache struct {
	mu   sync.Mutex
	held []openPiece
}

type openPiece struct {
	at    cowork.Piece
	data  []byte
	until time.Time
}

func (c *pieceCache) get(at cowork.Piece) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lapse()
	i := slices.IndexFunc(c.held, func(p openPiece) bool { return p.at == at })
	if i < 0 {
		return nil, false
	}
	p := c.held[i]
	c.held = append(slices.Delete(c.held, i, i+1), p)
	return p.data, true
}

func (c *pieceCache) put(at cowork.Piece, data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lapse()
	c.held = slices.DeleteFunc(c.held, func(p openPiece) bool { return p.at == at })
	c.held = append(c.held, openPiece{at, data, time.Now().Add(openedLasts)})
	if over := len(c.held) - openedPieces; over > 0 {
		c.held = slices.Delete(c.held, 0, over)
	}
}

// lapse drops what was opened longer than openedLasts ago.
func (c *pieceCache) lapse() {
	now := time.Now()
	c.held = slices.DeleteFunc(c.held, func(p openPiece) bool { return now.After(p.until) })
}
