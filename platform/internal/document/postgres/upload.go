package postgres

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/blob"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The states of a piece, as its row keeps them.
const (
	pieceWriting = "writing"
	pieceKept    = "kept"
)

// blobFinished is the state of a file whose upload finished.
const blobFinished = "finished"

const (
	// pieceHold is how long after a send of a piece begins its object
	// may still arrive: the call's own limit, and as long again for a
	// store that goes on with a call given up.
	pieceHold = 2 * blob.CallLimit
	// clearBatch is how many rows one statement of the clearing takes,
	// which is what one call to a store deletes.
	clearBatch = 1000
)

// errResent is a first piece sent again while its type was read.
var errResent = errorx.New(errorx.KindAborted, "the first part was sent again meanwhile")

// Files is where a Store keeps files and how much of them.
type Files struct {
	// Store is nil where this garam has none.
	Store blob.Store
	// FileLimit and FilesLimit are the most bytes of one file, and of an
	// organization's together.
	FileLimit, FilesLimit int64
	// Keep is how long the objects of a deleted file stay.
	Keep time.Duration
	// Beside answers what else takes an organization's room, in bytes,
	// which its owner adds up; nil where nothing does.
	Beside func(ctx context.Context, org grn.GRN) (int64, error)
}

// WithFiles has the store keep files in f.
func (s *Store) WithFiles(f Files) *Store {
	s.files = f
	return s
}

// HoldPiece implements document.FileStore.
func (s *Store) HoldPiece(way document.Way, org grn.GRN, by, owner string) (release func(), err error) {
	return s.held.Hold(way, org, by, owner)
}

// FilesUsage implements document.FileStore.
func (s *Store) FilesUsage(ctx context.Context, org grn.GRN) (document.FilesUsage, error) {
	beside, err := s.beside(ctx, org)
	if err != nil {
		return document.FilesUsage{}, err
	}
	return s.filesUsage(ctx, s.reads(), org, beside)
}

// beside is read before a transaction begins, so that it takes no second
// connection inside one.
func (s *Store) beside(ctx context.Context, org grn.GRN) (int64, error) {
	if s.files.Beside == nil {
		return 0, nil
	}
	return s.files.Beside(ctx, org)
}

func (s *Store) filesUsage(ctx context.Context, q *queries, org grn.GRN, beside int64) (document.FilesUsage, error) {
	r, err := q.FilesUsage(ctx, db.FilesUsageParams{OrgGrn: org.String(), KeepSeconds: s.files.Keep.Seconds()})
	if err != nil {
		return document.FilesUsage{}, pgxerr.Classify(err, "read the room of files", nil, nil)
	}
	u := document.FilesUsage{
		Available: s.files.Store != nil, Used: r.Used + beside, Reserved: r.Reserved, Returning: r.Returning,
		Limit: s.files.FilesLimit, FileLimit: s.files.FileLimit,
	}
	if r.ReturnsAt.Valid {
		// One already due goes at the next clearing, which is soon.
		at := r.ReturnsAt.Time
		if now := time.Now(); at.Before(now) {
			at = now
		}
		u.ReturnsAt = &at
	}
	return u, nil
}

// StartUpload implements document.FileStore.
func (s *Store) StartUpload(ctx context.Context, org grn.GRN, by string, d document.UploadDraft) (document.Upload, error) {
	d, err := d.Check()
	if err != nil {
		return document.Upload{}, err
	}
	return s.startUpload(ctx, org, by, d, true)
}

// startUpload reserves the room of d, which is checked: a draft of
// PutFile names no file and may name no version. The bounds of one's
// unfinished uploads are not asked of a file already here, unbounded.
func (s *Store) startUpload(ctx context.Context, org grn.GRN, by string, d document.UploadDraft, bounded bool) (document.Upload, error) {
	if s.files.Store == nil {
		return document.Upload{}, document.ErrFilesUnconfigured
	}
	if d.Size > s.files.FileLimit {
		return document.Upload{}, document.TooLarge(s.files.FileLimit)
	}
	id, page, under := newID(), newID(), pgtype.UUID{}
	key := cowork.NewFileKey()
	var u document.Upload
	beside, err := s.beside(ctx, org)
	if err != nil {
		return u, err
	}
	err = s.plain(ctx, "start an upload", func(q *queries) error {
		if d.Page != "" {
			cur, err := readTarget(ctx, q, org, d.Page)
			if err != nil {
				return err
			}
			if err := document.CheckVersion(cur, d.Version); err != nil {
				return err
			}
			page = mustID(cur.ID)
		} else if d.Parent != "" {
			if err := readUnder(ctx, q, org, d.Parent); err != nil {
				return err
			}
			under = mustID(d.Parent)
		}
		if _, err := q.LockFilesOf(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "lock the organization's files", nil, nil)
		}
		var reserved int64
		if bounded {
			mine, err := q.OpenUploads(ctx, db.OpenUploadsParams{OrgGrn: org.String(), StartedBy: by})
			if err != nil {
				return pgxerr.Classify(err, "count uploads", nil, nil)
			}
			if mine.Open >= document.MaxUploads {
				return document.ErrUploads
			}
			reserved = mine.Reserved
		}
		usage, err := s.filesUsage(ctx, q, org, beside)
		if err != nil {
			return err
		}
		if d.Size > usage.Left() {
			return document.FilesFull(usage)
		}
		if err := document.MayReserve(reserved, d.Size, s.files.FilesLimit); err != nil {
			return err
		}
		version, fileKey, name, _, err := q.sealBlob(ctx, org, id, page, blobValues{key: key, name: d.Name})
		if err != nil {
			return err
		}
		until, err := q.InsertBlob(ctx, db.InsertBlobParams{
			ID: id, OrgGrn: org.String(), PageID: page, UnderID: under, Replaces: d.Page != "", OverVersion: int32(d.Version),
			Size: d.Size, StartedBy: by, LastsSeconds: document.UploadLasts.Seconds(), KeyVersion: version, FileKey: fileKey, Name: name,
		})
		if err != nil {
			return pgxerr.Classify(err, "start an upload", nil, nil)
		}
		u = document.Upload{
			ID: uuidString(id), Size: d.Size, Page: uuidString(page), New: d.Page == "", Parent: d.Parent, Parts: []int{}, ExpiresAt: until.Time,
		}
		return nil
	})
	return u, err
}

// readTarget reads the page id where a file can be put in it.
func readTarget(ctx context.Context, q *queries, org grn.GRN, id string) (document.Node, error) {
	pid, err := nodeID(id)
	if err != nil {
		return document.Node{}, err
	}
	n, err := readHeld(ctx, q, org, pid)
	if err != nil {
		return document.Node{}, err
	}
	if err := hidden(ctx, q, org, n, ""); err != nil {
		return document.Node{}, err
	}
	return n, takesFile(n)
}

func takesFile(n document.Node) error {
	switch {
	case n.Kind != document.NodeFile:
		return document.ErrNotFile
	case n.TrashedAt != nil:
		return document.ErrTrashed
	}
	return nil
}

// readUnder refuses a page no new page goes under. The upload's end
// asks again, with the page locked.
func readUnder(ctx context.Context, q *queries, org grn.GRN, id string) error {
	pid, err := parentID(id, document.ErrUnknownParent)
	if err != nil {
		return err
	}
	n, err := readHeld(ctx, q, org, pid)
	if err == nil {
		err = hidden(ctx, q, org, n, "")
	}
	switch {
	case errors.Is(err, document.ErrUnknownNode):
		return document.ErrUnknownParent
	case err != nil:
		return err
	case n.TrashedAt != nil:
		return document.ErrTrashed
	case n.Reserved != "":
		return document.ErrReserved
	case n.IsTemplate():
		return cowork.ErrTemplate
	}
	return nil
}

// Upload implements document.FileStore.
func (s *Store) Upload(ctx context.Context, org grn.GRN, by, id string) (document.Upload, error) {
	bid, err := uploadID(id)
	if err != nil {
		return document.Upload{}, err
	}
	q := s.reads()
	b, err := q.GetStartedBlob(ctx, db.GetStartedBlobParams{OrgGrn: org.String(), ID: bid, StartedBy: by})
	if err != nil {
		return document.Upload{}, pgxerr.Classify(err, "read an upload", document.ErrUploadUnknown, nil)
	}
	pieces, err := q.ListPieces(ctx, bid)
	if err != nil {
		return document.Upload{}, pgxerr.Classify(err, "read an upload's parts", nil, nil)
	}
	u := document.Upload{
		ID: id, Size: b.Size, Page: uuidString(b.PageID), New: !b.Replaces && b.State != blobFinished,
		Parent: uuidString(b.UnderID), Parts: []int{}, ExpiresAt: b.ExpiresAt.Time,
	}
	for _, p := range pieces {
		if p.State != pieceWriting {
			u.Parts = append(u.Parts, int(p.Number))
		}
	}
	return u, nil
}

func uploadID(id string) (pgtype.UUID, error) {
	bid, err := nodeID(id)
	if err != nil {
		return pgtype.UUID{}, document.ErrUploadUnknown
	}
	return bid, nil
}

// claim is one send of a piece, which no other send of it runs beside.
type claim struct {
	blob    pgtype.UUID
	number  int32
	attempt int32
	size    int64
	key     cowork.FileKey
	// object is the one to store, and old the one to delete before it.
	object, old pgtype.UUID
}

// PutUploadPart implements document.FileStore. The piece's row names an
// object before the store may have it and until the store has deleted
// it, and no transaction is open while the store is called.
func (s *Store) PutUploadPart(ctx context.Context, org grn.GRN, by, id string, part int, data []byte) error {
	ctx = context.WithoutCancel(ctx)
	if s.files.Store == nil {
		return s.noStore(ctx, org, by, id)
	}
	began := time.Now()
	c, err := s.claimPiece(ctx, org, by, id, part, len(data))
	if err != nil {
		return err
	}
	if c.old.Valid {
		if err := s.files.Store.Delete(ctx, []string{uuidString(c.old)}); err != nil {
			s.storeFailed(ctx, "a part sent again does not take the place of the one before", c.blob, err)
			if err := s.reads().ReleasePiece(ctx, db.ReleasePieceParams{BlobID: c.blob, Number: c.number, Attempt: c.attempt}); err != nil {
				s.storeFailed(ctx, "a part waits to be sent again until its hold has passed", c.blob, err)
			}
			return document.ErrFilesUnavailable
		}
		began = time.Now()
		named, err := s.reads().NamePieceObject(ctx, db.NamePieceObjectParams{
			BlobID: c.blob, Number: c.number, Attempt: c.attempt, ObjectID: c.object, HoldSeconds: pieceHold.Seconds(),
		})
		if err != nil {
			return pgxerr.Classify(err, "name a part's object", nil, nil)
		}
		if named == 0 {
			return document.ErrUploadUnknown
		}
	}
	sealed, err := cowork.SealPiece(c.key, c.place(), data)
	if err != nil {
		return err
	}
	// Counted from before the row said until when the object may arrive.
	put, cancel := context.WithDeadline(ctx, began.Add(blob.CallLimit))
	defer cancel()
	if err := s.files.Store.Put(put, uuidString(c.object), sealed); err != nil {
		s.storeFailed(ctx, "a part is not stored", c.blob, err)
		return document.ErrFilesUnavailable
	}
	return s.keepPiece(ctx, c)
}

// place is what the piece of c is sealed to.
func (c claim) place() cowork.Piece {
	return cowork.Piece{File: uuidString(c.blob), Size: c.size, Number: int(c.number), Object: uuidString(c.object)}
}

// claimPiece takes a piece of an upload for one send of n bytes.
func (s *Store) claimPiece(ctx context.Context, org grn.GRN, by, id string, part, n int) (claim, error) {
	bid, err := uploadID(id)
	if err != nil {
		return claim{}, err
	}
	object := newID()
	var c claim
	err = s.plain(ctx, "take a part", func(q *queries) error {
		b, err := q.LockUpload(ctx, db.LockUploadParams{OrgGrn: org.String(), ID: bid, StartedBy: by})
		if err != nil {
			return pgxerr.Classify(err, "lock an upload", document.ErrUploadUnknown, nil)
		}
		if b.State == blobFinished {
			return document.ErrUploadUnknown
		}
		if want, ok := cowork.PieceLen(b.Size, part); !ok || want != n {
			return cowork.ErrUploadPart
		}
		c = claim{blob: bid, number: int32(part), size: b.Size, object: object}
		if c.key, err = q.blobKey(ctx, org, b); err != nil {
			return err
		}
		held, err := q.LockPiece(ctx, db.LockPieceParams{BlobID: bid, Number: c.number})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			c.attempt, err = q.InsertPiece(ctx, db.InsertPieceParams{
				BlobID: bid, Number: c.number, OrgGrn: org.String(), ObjectID: object, Size: int64(n), HoldSeconds: pieceHold.Seconds(),
			})
		case err != nil:
		case held.State == pieceWriting && held.UnderWay:
			return document.PartUnderWay(time.Until(held.WritingUntil.Time))
		default:
			c.old = held.ObjectID
			c.attempt, err = q.TakePiece(ctx, db.TakePieceParams{BlobID: bid, Number: c.number, HoldSeconds: pieceHold.Seconds()})
		}
		return pgxerr.Classify(err, "take a part", nil, nil)
	})
	return c, err
}

// keepPiece says that the store has the piece of c. An upload canceled
// or lapsed meanwhile has listed its object for deletion.
func (s *Store) keepPiece(ctx context.Context, c claim) error {
	return s.plain(ctx, "keep a part", func(q *queries) error {
		n, err := q.ExtendUpload(ctx, db.ExtendUploadParams{ID: c.blob, LastsSeconds: document.UploadLasts.Seconds()})
		if err == nil && n > 0 {
			n, err = q.KeepPiece(ctx, db.KeepPieceParams{BlobID: c.blob, Number: c.number, Attempt: c.attempt})
		}
		if err != nil {
			return pgxerr.Classify(err, "keep a part", nil, nil)
		}
		if n == 0 {
			return document.ErrUploadUnknown
		}
		return nil
	})
}

// noStore answers an upload this process has no store for: it is of
// another process that has, or of nobody.
func (s *Store) noStore(ctx context.Context, org grn.GRN, by, id string) error {
	if _, err := s.Upload(ctx, org, by, id); err != nil {
		return err
	}
	return document.ErrFilesUnavailable
}

func (s *Store) storeFailed(ctx context.Context, what string, file pgtype.UUID, err error) {
	slog.WarnContext(ctx, what, slog.String("file", uuidString(file)), slog.String("error", err.Error()))
}

// FinishUpload implements document.FileStore.
func (s *Store) FinishUpload(ctx context.Context, org grn.GRN, by, id string) (document.Node, error) {
	bid, err := uploadID(id)
	if err != nil {
		return document.Node{}, err
	}
	for range txTries - 1 {
		n, err := s.finishUpload(ctx, org, by, bid)
		if !errors.Is(err, errResent) {
			return n, err
		}
	}
	return s.finishUpload(ctx, org, by, bid)
}

func (s *Store) finishUpload(ctx context.Context, org grn.GRN, by string, bid pgtype.UUID) (document.Node, error) {
	q := s.reads()
	b, err := q.GetStartedBlob(ctx, db.GetStartedBlobParams{OrgGrn: org.String(), ID: bid, StartedBy: by})
	if err != nil {
		return document.Node{}, pgxerr.Classify(err, "read an upload", document.ErrUploadUnknown, nil)
	}
	if b.State == blobFinished {
		return s.Node(ctx, org, uuidString(b.PageID))
	}
	read, err := wholePieces(ctx, q, b)
	if err != nil {
		return document.Node{}, err
	}
	key, err := q.blobKey(ctx, org, b)
	if err != nil {
		return document.Node{}, err
	}
	var first []byte
	if len(read) > 0 {
		if first, err = s.readPiece(ctx, key, b, read[0]); err != nil {
			return document.Node{}, err
		}
	}
	var out document.Node
	err = s.tx(ctx, org, "finish an upload", func(q *queries) error {
		b, err := q.LockUpload(ctx, db.LockUploadParams{OrgGrn: org.String(), ID: bid, StartedBy: by})
		if err != nil {
			return pgxerr.Classify(err, "lock an upload", document.ErrUploadUnknown, nil)
		}
		if b.State == blobFinished {
			out, err = readHeld(ctx, q, org, b.PageID)
			return err
		}
		pieces, err := wholePieces(ctx, q, b)
		if err != nil {
			return err
		}
		if len(pieces) > 0 && pieces[0].ObjectID != read[0].ObjectID {
			return errResent
		}
		name, err := q.blobName(ctx, org, b)
		if err != nil {
			return err
		}
		f := finished{blob: b, key: key, name: name, first: first}
		if b.Replaces {
			out, err = s.replaceFile(ctx, q, org, by, f)
		} else {
			out, err = s.createFile(ctx, q, org, by, f)
		}
		return err
	})
	return out, err
}

// finished is a file whose pieces are all kept.
type finished struct {
	blob  db.CoworkBlob
	key   cowork.FileKey
	name  string
	first []byte
}

// wholePieces answers the pieces of an upload where every one is kept.
func wholePieces(ctx context.Context, q *queries, b db.CoworkBlob) ([]db.ListPiecesRow, error) {
	pieces, err := q.ListPieces(ctx, b.ID)
	if err != nil {
		return nil, pgxerr.Classify(err, "read an upload's parts", nil, nil)
	}
	if len(pieces) != cowork.PieceCount(b.Size) {
		return nil, document.ErrUploadIncomplete
	}
	for _, p := range pieces {
		if p.State != pieceKept {
			return nil, document.ErrUploadIncomplete
		}
	}
	return pieces, nil
}

// createFile makes the page of a finished upload.
func (s *Store) createFile(ctx context.Context, q *queries, org grn.GRN, by string, f finished) (document.Node, error) {
	info, err := q.finishBlob(ctx, org, f, f.name)
	if err != nil {
		return document.Node{}, err
	}
	body := ""
	d := document.NodeDraft{Parent: uuidString(f.blob.UnderID), Title: f.name, Kind: document.NodeFile, Body: &body}
	return s.createAs(ctx, q, org, f.blob.PageID, by, d, info, "", nil)
}

// replaceFile puts a finished upload in the place of its page's file.
func (s *Store) replaceFile(ctx context.Context, q *queries, org grn.GRN, by string, f finished) (document.Node, error) {
	cur, err := lock(ctx, q, org, uuidString(f.blob.PageID), "")
	if err != nil {
		return document.Node{}, err
	}
	if err := takesFile(cur); err != nil {
		return document.Node{}, err
	}
	if err := q.sameFileAs(ctx, cur, int(f.blob.OverVersion)); err != nil {
		return document.Node{}, err
	}
	next := cur
	next.Title, next.Editor, next.Version = document.FileTitle(cur, f.name), by, cur.Version+1
	called := f.name
	if called == "" {
		called = cur.Title
	}
	if next.File, err = q.finishBlob(ctx, org, f, called); err != nil {
		return document.Node{}, err
	}
	if err := q.putFile(ctx, f.blob.PageID, f.blob.ID); err != nil {
		return document.Node{}, err
	}
	return next, s.keep(ctx, q, org, cur, &next, write{kind: kindFile})
}

// sameFileAs refuses an upload over version, 0 for none named, where
// the page's file is no longer the one it had there. A version that
// moved for another reason, as a new title, is no conflict, except over
// a file the database keeps: no version records which of those a page
// had, so a moved version refuses it.
func (q *queries) sameFileAs(ctx context.Context, cur document.Node, version int) error {
	err := document.CheckVersion(cur, version)
	if !errors.Is(err, document.ErrConflict) {
		return err
	}
	now := ""
	if cur.File != nil {
		if cur.File.ID == "" {
			return document.ErrConflict
		}
		now = cur.File.ID
	}
	of, err := q.VersionFile(ctx, db.VersionFileParams{NodeID: mustID(cur.ID), Version: int32(version)})
	if err != nil {
		return pgxerr.Classify(err, "read the file of a version", document.ErrConflict, nil)
	}
	was := ""
	if of.Valid {
		was = uuidString(of)
	}
	if was != now {
		return document.ErrConflict
	}
	return nil
}

// putFile makes the finished file id the one of the page, in the place
// of one the database keeps too.
func (q *queries) putFile(ctx context.Context, page, id pgtype.UUID) error {
	if err := q.SetNodeFile(ctx, db.SetNodeFileParams{ID: page, FileID: id}); err != nil {
		return pgxerr.Classify(err, "set the page's file", nil, nil)
	}
	return pgxerr.Classify(q.DeleteNodeFile(ctx, page), "delete the file before", nil, nil)
}

// fileInfo reads what the file id of the store is.
func (q *queries) fileInfo(ctx context.Context, org grn.GRN, id string) (*document.FileInfo, error) {
	b, err := q.GetBlob(ctx, db.GetBlobParams{OrgGrn: org.String(), ID: mustID(id)})
	if err != nil {
		return nil, pgxerr.Classify(err, "read a file", document.ErrNoFile, nil)
	}
	return q.openBlobInfo(ctx, org, b)
}

// finishBlob ends the upload of f, whose type is that of a file named
// called, and seals its values under the key written under now.
func (q *queries) finishBlob(ctx context.Context, org grn.GRN, f finished, called string) (*document.FileInfo, error) {
	media := string(cowork.FileType(called, f.first))
	version, key, name, sealed, err := q.sealBlob(ctx, org, f.blob.ID, f.blob.PageID, blobValues{key: f.key, name: f.name, media: media})
	if err != nil {
		return nil, err
	}
	if err := q.FinishBlob(ctx, db.FinishBlobParams{ID: f.blob.ID, KeyVersion: version, FileKey: key, Name: name, MediaType: sealed}); err != nil {
		return nil, pgxerr.Classify(err, "finish an upload", nil, nil)
	}
	if err := q.FinishPieces(ctx, f.blob.ID); err != nil {
		return nil, pgxerr.Classify(err, "finish an upload's parts", nil, nil)
	}
	return &document.FileInfo{ID: uuidString(f.blob.ID), Name: f.name, MediaType: media, Bytes: int(f.blob.Size)}, nil
}

// readPiece reads and opens one piece of the file b.
func (s *Store) readPiece(ctx context.Context, key cowork.FileKey, b db.CoworkBlob, p db.ListPiecesRow) ([]byte, error) {
	if s.files.Store == nil {
		return nil, document.ErrFilesUnavailable
	}
	object := uuidString(p.ObjectID)
	sealed, err := s.files.Store.Get(ctx, object)
	var data []byte
	if err == nil {
		data, err = cowork.OpenPiece(key, cowork.Piece{File: uuidString(b.ID), Size: b.Size, Number: int(p.Number), Object: object}, sealed)
	}
	switch {
	case err == nil:
		return data, nil
	case ctx.Err() != nil:
		return nil, pgxerr.Classify(ctx.Err(), "read a file", nil, nil)
	case errors.Is(err, blob.ErrNotFound), errors.Is(err, cowork.ErrPieceDamaged):
		slog.ErrorContext(ctx, "a piece of a file does not open", slog.String("file", uuidString(b.ID)),
			slog.Int("piece", int(p.Number)), slog.String("object", object), slog.String("error", err.Error()))
		return nil, cowork.ErrPieceDamaged
	}
	s.storeFailed(ctx, "a file is not read", b.ID, err)
	return nil, document.ErrFilesUnavailable
}

// CancelUpload implements document.FileStore. What the store holds of
// it is deleted at once where the store answers, and otherwise at a
// later clearing.
func (s *Store) CancelUpload(ctx context.Context, org grn.GRN, by, id string) error {
	return s.cancelUpload(ctx, org, pgtype.Text{String: by, Valid: true}, id)
}

// CancelAnyUpload implements document.FileStore.
func (s *Store) CancelAnyUpload(ctx context.Context, org grn.GRN, id string) error {
	return s.cancelUpload(ctx, org, pgtype.Text{}, id)
}

func (s *Store) cancelUpload(ctx context.Context, org grn.GRN, by pgtype.Text, id string) error {
	bid, err := uploadID(id)
	if err != nil {
		return err
	}
	n, err := s.reads().CancelUpload(ctx, db.CancelUploadParams{OrgGrn: org.String(), ID: bid, StartedBy: by})
	if err != nil {
		return pgxerr.Classify(err, "cancel an upload", nil, nil)
	}
	if n == 0 {
		return document.ErrUploadUnknown
	}
	if s.files.Store != nil {
		if _, _, err := s.deleteDue(ctx, pgtype.Text{String: org.String(), Valid: true}, beforeAll); err != nil && ctx.Err() == nil {
			s.storeFailed(ctx, "the parts of a canceled upload are left to the clearing", bid, err)
		}
	}
	return nil
}

// PutFile implements document.FileStore.
func (s *Store) PutFile(ctx context.Context, org grn.GRN, editor, id string, over int, data []byte) (document.Node, error) {
	if len(data) > document.MaxFileBytes {
		return document.Node{}, document.TooLarge(document.MaxFileBytes)
	}
	if _, err := nodeID(id); err != nil {
		return document.Node{}, err
	}
	u, err := s.startUpload(ctx, org, editor, document.UploadDraft{Size: int64(len(data)), Page: id, Version: over}, false)
	if err != nil {
		return document.Node{}, err
	}
	n, err := s.sendWhole(ctx, org, editor, u, data)
	if err != nil {
		ctx := context.WithoutCancel(ctx)
		if err := s.CancelUpload(ctx, org, editor, u.ID); err != nil && !errors.Is(err, document.ErrUploadUnknown) {
			s.storeFailed(ctx, "an upload that failed is left to lapse", mustID(u.ID), err)
		}
	}
	return n, err
}

func (s *Store) sendWhole(ctx context.Context, org grn.GRN, by string, u document.Upload, data []byte) (document.Node, error) {
	for i := range cowork.PieceCount(u.Size) {
		n, _ := cowork.PieceLen(u.Size, i)
		if err := s.PutUploadPart(ctx, org, by, u.ID, i, data[:n]); err != nil {
			return document.Node{}, err
		}
		data = data[n:]
	}
	return s.FinishUpload(ctx, org, by, u.ID)
}

// ClearFiles deletes the uploads that lapsed and what the store is to
// hold no longer, every while until ctx is done. Any number of processes
// run it at once.
func (s *Store) ClearFiles(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := s.clearFiles(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "the clearing of files stopped and goes on at its next pass", slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Store) clearFiles(ctx context.Context) error {
	for {
		gone, err := s.reads().ClearLapsedUploads(ctx, clearBatch)
		if err != nil {
			return pgxerr.Classify(err, "clear lapsed uploads", nil, nil)
		}
		if len(gone) < clearBatch {
			break
		}
	}
	if s.files.Store == nil {
		return nil
	}
	var refused error
	for at := beforeAll; ; {
		next, more, err := s.deleteDue(ctx, pgtype.Text{}, at)
		var some *blob.NotDeletedError
		if err != nil && !errors.As(err, &some) {
			return err
		}
		refused = errors.Join(refused, err)
		if !more {
			return refused
		}
		at = next
	}
}

// beforeAll is before every object to delete.
var beforeAll = db.DueObjectsRow{DueFrom: pgtype.Timestamptz{InfinityModifier: pgtype.NegativeInfinity, Valid: true}, ObjectID: zeroID}

// deleteDue deletes one batch of the objects that are due after at, of
// one organization where org is set, and says where it ended and whether
// there may be more. An object leaves the list once the store has
// answered that it is gone.
func (s *Store) deleteDue(ctx context.Context, org pgtype.Text, at db.DueObjectsRow) (last db.DueObjectsRow, more bool, err error) {
	q := s.reads()
	due, err := q.DueObjects(ctx, db.DueObjectsParams{
		KeepSeconds: s.files.Keep.Seconds(), OrgGrn: org, AfterDue: at.DueFrom, AfterID: at.ObjectID, Max: clearBatch,
	})
	if err != nil {
		return at, false, pgxerr.Classify(err, "list objects to delete", nil, nil)
	}
	if len(due) == 0 {
		return at, false, nil
	}
	names := make([]string, len(due))
	for i, d := range due {
		names[i] = uuidString(d.ObjectID)
	}
	refused := s.files.Store.Delete(ctx, names)
	remain := map[string]bool{}
	if refused != nil {
		var some *blob.NotDeletedError
		if !errors.As(refused, &some) {
			return at, false, refused
		}
		for _, name := range some.Names {
			remain[name] = true
		}
	}
	var gone []pgtype.UUID
	for i, d := range due {
		if !remain[names[i]] {
			gone = append(gone, d.ObjectID)
		}
	}
	if err := q.ObjectsDeleted(ctx, gone); err != nil {
		return at, false, pgxerr.Classify(err, "end a deletion", nil, nil)
	}
	return due[len(due)-1], len(due) == clearBatch, refused
}
