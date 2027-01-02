package postgres

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// named is what is sealed of a copy beside its content.
type named struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// kept is a copy's row, opened. Its content is in the store in sealed
// pieces under copy, which one sent again names too.
type kept struct {
	number int
	size   int64
	copy   uuid.UUID
	what   named
	key    cowork.FileKey
}

func (k kept) object(piece int) (string, cowork.Piece) {
	file := k.copy.String() + "/" + strconv.Itoa(k.number)
	name := "email-send/" + file + "/" + strconv.Itoa(piece)
	return name, cowork.Piece{File: file, Size: k.size, Number: piece, Object: name}
}

func (k kept) pieces() int {
	return int((k.size + cowork.PieceSize - 1) / cowork.PieceSize)
}

// put seals the content of files into the store. Each piece is listed to
// be deleted first and taken off the list as its row is written, so that
// none stays of a send that is not made.
func (s *Sends) put(ctx context.Context, org grn.GRN, files []agentemail.OutFile) ([]kept, []string, error) {
	if len(files) == 0 {
		return nil, nil, nil
	}
	if s.files == nil || s.rooms == nil {
		return nil, nil, errorx.New(errorx.KindUnavailable, "attachments are not kept here")
	}
	var size int64
	for _, f := range files {
		size += int64(len(f.Content))
	}
	held, err := db.New(s.pool).EmailBytes(ctx, org.String())
	if err != nil {
		return nil, nil, errorx.Wrap(err, "read what email takes", errorx.KindUnavailable)
	}
	left, _, err := s.rooms.Room(ctx, org)
	if err != nil {
		return nil, nil, err
	}
	if held+size > left {
		return nil, nil, agentemail.ErrNoRoom
	}
	out := make([]kept, len(files))
	var objects []string
	for number, f := range files {
		k := kept{number: number, size: int64(len(f.Content)), copy: uuid.New(),
			what: named{Name: f.Name, Type: f.Type}, key: cowork.NewFileKey()}
		for i := range k.pieces() {
			name, _ := k.object(i)
			objects = append(objects, name)
		}
		out[number] = k
	}
	if len(objects) > 0 {
		if err := db.New(s.pool).ListForDeletion(ctx, db.ListForDeletionParams{
			Objects: objects, OrgGrn: org.String(), DueFrom: at(time.Now().Add(strayKept)),
		}); err != nil {
			return nil, nil, errorx.Wrap(err, "list the pieces to be written", errorx.KindUnavailable)
		}
	}
	for number, k := range out {
		content := files[number].Content
		for i := range k.pieces() {
			name, piece := k.object(i)
			sealed, err := cowork.SealPiece(k.key, piece,
				content[i*cowork.PieceSize:min(len(content), (i+1)*cowork.PieceSize)])
			if err != nil {
				return nil, nil, err
			}
			if err := s.files.Put(ctx, name, sealed); err != nil {
				return nil, nil, errorx.Wrap(err, "store an attachment", errorx.KindUnavailable)
			}
		}
	}
	return out, objects, nil
}

// keepCopies writes the rows of a send's copies.
func (m mailbox) keepCopies(ctx context.Context, send uuid.UUID, all []kept) error {
	for _, k := range all {
		number := strconv.Itoa(k.number)
		plain, err := json.Marshal(k.what)
		if err != nil {
			return err
		}
		what, version, err := m.seal(ctx, send, agentemail.ColumnSendAttachment, string(plain), number)
		if err != nil {
			return err
		}
		fileKey, _, err := m.seal(ctx, send, agentemail.ColumnSendFileKey,
			base64.StdEncoding.EncodeToString(k.key[:]), number)
		if err != nil {
			return err
		}
		if err := m.q.InsertSendAttachment(ctx, db.InsertSendAttachmentParams{
			SendKey: id(send), Number: int32(k.number), OrgGrn: m.org.String(), Size: k.size, Copy: id(k.copy),
			WhatSealed: what, FileKeySealed: fileKey, KeyVersion: version,
		}); err != nil {
			return err
		}
	}
	return nil
}

// copies reads the rows of a send's copies.
func (m mailbox) copies(ctx context.Context, send uuid.UUID) ([]kept, error) {
	rows, err := m.q.SendAttachments(ctx, db.SendAttachmentsParams{OrgGrn: m.org.String(), SendKey: id(send)})
	if err != nil {
		return nil, err
	}
	out := make([]kept, 0, len(rows))
	for _, row := range rows {
		key, err := m.keys.Version(ctx, seal.Owner{GRN: m.org.String()}, row.KeyVersion)
		if err != nil {
			return nil, err
		}
		derived, err := key.Derive(seal.Emails, send.String())
		if err != nil {
			return nil, err
		}
		place := m.org.String() + " " + strconv.Itoa(int(row.Number))
		open := func(column string, sealed []byte) ([]byte, error) {
			plain, err := derived.Open(seal.Place{Column: column, Row: place}, sealed)
			if err != nil {
				return nil, errorx.Wrap(err, column)
			}
			return plain, nil
		}
		k := kept{number: int(row.Number), size: row.Size, copy: row.Copy.Bytes}
		what, err := open(agentemail.ColumnSendAttachment, row.WhatSealed)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(what, &k.what); err != nil {
			return nil, err
		}
		encoded, err := open(agentemail.ColumnSendFileKey, row.FileKeySealed)
		if err != nil {
			return nil, err
		}
		raw, err := base64.StdEncoding.DecodeString(string(encoded))
		if err != nil || len(raw) != len(k.key) {
			return nil, errorx.New(errorx.KindInternal, "an attachment's key is not one")
		}
		copy(k.key[:], raw)
		out = append(out, k)
	}
	return out, nil
}

// content reads a copy's content out of the store.
func (s *Sends) content(ctx context.Context, k kept) (agentemail.OutFile, error) {
	out := agentemail.OutFile{Name: k.what.Name, Type: k.what.Type, Content: make([]byte, 0, k.size)}
	if k.pieces() > 0 && s.files == nil {
		return out, errorx.New(errorx.KindUnavailable, "attachments are not kept here")
	}
	for i := range k.pieces() {
		name, piece := k.object(i)
		sealed, err := s.files.Get(ctx, name)
		if err != nil {
			return out, errorx.Wrap(err, "read an attachment", errorx.KindUnavailable)
		}
		plain, err := cowork.OpenPiece(k.key, piece, sealed)
		if err != nil {
			return out, err
		}
		out.Content = append(out.Content, plain...)
	}
	return out, nil
}

// Files implements agentemail.Sends.
func (s *Sends) Files(ctx context.Context, org grn.GRN, key uuid.UUID) ([]agentemail.OutFile, error) {
	var all []kept
	err := s.inSpace(ctx, org, "read a send's attachments", func(box mailbox) (err error) {
		all, err = box.copies(ctx, key)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := make([]agentemail.OutFile, 0, len(all))
	for _, k := range all {
		one, err := s.content(ctx, k)
		if err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, nil
}

// File implements agentemail.Sends.
func (s *Sends) File(ctx context.Context, org, bot grn.GRN, send uuid.UUID, number int) (agentemail.OutFile, error) {
	var found *kept
	err := s.inSpace(ctx, org, "read a send's attachment", func(box mailbox) error {
		row, err := box.q.SendByID(ctx, db.SendByIDParams{OrgGrn: org.String(), BotGrn: bot.String(), ID: id(send)})
		if errors.Is(err, pgx.ErrNoRows) {
			return agentemail.ErrSendNotFound
		}
		if err != nil {
			return err
		}
		all, err := box.copies(ctx, row.Key.Bytes)
		for _, k := range all {
			if k.number == number {
				found = &k
			}
		}
		return err
	})
	switch {
	case err != nil:
		return agentemail.OutFile{}, err
	case found == nil:
		return agentemail.OutFile{}, agentemail.ErrSendNotFound
	}
	return s.content(ctx, *found)
}

// inSpace runs fn where the organization's sealed rows can be opened.
func (s *Sends) inSpace(ctx context.Context, org grn.GRN, op string, fn func(mailbox) error) error {
	err := s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, keys seal.Keys) error {
		return fn(mailbox{q: db.New(tx), tx: tx, keys: keys, org: org})
	})
	if err != nil && errorx.KindOf(err) == errorx.KindUnknown {
		return errorx.Wrap(err, op, errorx.KindUnavailable)
	}
	return err
}
