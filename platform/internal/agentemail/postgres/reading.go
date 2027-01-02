package postgres

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/letter"
	"github.com/garamsh/garam-server/platform/internal/agentemail/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/grn"
)

var _ agentemail.Reading = (*Sends)(nil)

// Threads implements agentemail.Reading.
func (s *Sends) Threads(ctx context.Context, org, bot grn.GRN, folder agentemail.Folder,
	page listfilter.Filter) ([]agentemail.Thread, error) {
	params := db.ReadThreadsParams{
		OrgGrn: org.String(), BotGrn: bot.String(), Spam: folder.Spam, Most: int32(page.Limit),
	}
	var err error
	if params.AfterAt, params.AfterID, err = after(page.After); err != nil {
		return nil, err
	}
	var out []agentemail.Thread
	err = s.read(ctx, org, bot, "list email threads", func(box mailbox, all []agentemail.Address) error {
		rows, err := box.q.ReadThreads(ctx, params)
		if err != nil {
			return err
		}
		out = make([]agentemail.Thread, 0, len(rows))
		for _, row := range rows {
			one, err := box.listed(ctx, row, all)
			if err != nil {
				return err
			}
			out = append(out, one)
		}
		return nil
	})
	return out, err
}

// Thread implements agentemail.Reading.
func (s *Sends) Thread(ctx context.Context, org, bot grn.GRN, thread uuid.UUID,
	page listfilter.Filter) (agentemail.Thread, []agentemail.Message, error) {
	var out agentemail.Thread
	var messages []agentemail.Message
	params := db.ThreadEmailsParams{OrgGrn: org.String(), Thread: id(thread), Most: int32(page.Limit)}
	var err error
	if params.AfterAt, params.AfterID, err = after(page.After); err != nil {
		return out, nil, err
	}
	err = s.read(ctx, org, bot, "read an email thread", func(box mailbox, all []agentemail.Address) error {
		// A thread of spam alone is in the spam folder.
		var row db.ReadThreadsRow
		found := false
		for _, spam := range []bool{false, true} {
			rows, err := box.q.ReadThreads(ctx, db.ReadThreadsParams{
				OrgGrn: org.String(), BotGrn: bot.String(), Thread: id(thread), Spam: spam, Most: 1,
			})
			if err != nil {
				return err
			}
			if len(rows) > 0 {
				row, found = rows[0], true
				break
			}
		}
		if !found {
			return agentemail.ErrNoThread
		}
		var err error
		if out, err = box.listed(ctx, row, all); err != nil {
			return err
		}
		went, err := box.q.ThreadEmails(ctx, params)
		if err != nil {
			return err
		}
		messages = make([]agentemail.Message, 0, len(went))
		for _, w := range went {
			one, err := box.message(ctx, w.Of.Bytes, w.Sent, all)
			if err != nil {
				return err
			}
			messages = append(messages, one)
		}
		return nil
	})
	return out, messages, err
}

// after is a cursor as a query compares to it.
func after(c listfilter.Cursor) (pgtype.Timestamptz, pgtype.UUID, error) {
	if c.IsZero() {
		return pgtype.Timestamptz{}, pgtype.UUID{}, nil
	}
	t, err := c.Time()
	if err != nil {
		return pgtype.Timestamptz{}, pgtype.UUID{}, err
	}
	of, err := uuid.Parse(c.ID)
	if err != nil {
		return pgtype.Timestamptz{}, pgtype.UUID{}, listfilter.ErrToken
	}
	return at(t), id(of), nil
}

// listed is a thread as a list shows it: its subject is the oldest
// email's, and whom it is with the newest's.
func (m mailbox) listed(ctx context.Context, row db.ReadThreadsRow, all []agentemail.Address) (agentemail.Thread, error) {
	out := agentemail.Thread{ID: row.ID.Bytes, LastAt: row.LastAt.Time, Count: int(row.Count), Waiting: row.Waiting}
	went, err := m.q.ThreadEmails(ctx, db.ThreadEmailsParams{OrgGrn: m.org.String(), Thread: row.ID, Most: maxThreadEnds})
	if err != nil || len(went) == 0 {
		return out, err
	}
	first, err := m.message(ctx, went[0].Of.Bytes, went[0].Sent, all)
	if err != nil {
		return out, err
	}
	out.Subject = first.Subject
	last := first
	if n := len(went) - 1; n > 0 {
		if last, err = m.message(ctx, went[n].Of.Bytes, went[n].Sent, all); err != nil {
			return out, err
		}
	}
	with := last.To
	if last.Send == uuid.Nil && last.From != nil {
		with = []letter.Address{*last.From}
	}
	for _, a := range slices.Concat(with, last.Cc) {
		if !slices.ContainsFunc(all, func(own agentemail.Address) bool { return strings.EqualFold(own.Address, a.Address) }) {
			out.With = append(out.With, a)
		}
	}
	return out, nil
}

// maxThreadEnds bounds what is looked through for the two ends of a
// thread.
const maxThreadEnds = 1000

// message is one email that came or went, opened.
func (m mailbox) message(ctx context.Context, of uuid.UUID, sent bool, all []agentemail.Address) (agentemail.Message, error) {
	if sent {
		return m.wentOut(ctx, of, all)
	}
	out := agentemail.Message{ID: of}
	r, err := m.q.ThreadEmail(ctx, db.ThreadEmailParams{OrgGrn: m.org.String(), ID: id(of)})
	if err != nil {
		return out, err
	}
	var content said
	if err := m.open(ctx, of, agentemail.ColumnEmail, r.KeyVersion, r.ContentSealed, &content); err != nil {
		return out, err
	}
	out.At, out.To, out.Cc = r.ReceivedAt.Time, content.To, content.Cc
	out.Subject, out.Text = content.Subject, content.Text
	if len(content.From) > 0 {
		out.From = &content.From[0]
	}
	if len(content.ReplyTo) > 0 {
		out.ReplyTo = &content.ReplyTo[0]
	}
	out.SenderKnown, out.Truncated, out.Automatic = r.SenderKnown, r.Cut, r.Automatic
	out.Virus, out.Spam = r.Virus, r.Spam
	rows, err := m.q.ThreadAttachments(ctx, db.ThreadAttachmentsParams{OrgGrn: m.org.String(), EmailID: id(of)})
	if err != nil {
		return out, err
	}
	kept := map[int]int64{}
	for _, a := range rows {
		kept[int(a.Number)] = a.Size
	}
	for i, named := range content.Attachments {
		size, has := kept[i]
		out.Attachments = append(out.Attachments, agentemail.Attachment{
			Number: i, Name: named.Name, Type: named.Type, Size: size, Kept: has,
		})
	}
	return out, nil
}

// wentOut is a send that went, as the email it was.
func (m mailbox) wentOut(ctx context.Context, key uuid.UUID, all []agentemail.Address) (agentemail.Message, error) {
	row, err := m.q.ThreadSend(ctx, db.ThreadSendParams{OrgGrn: m.org.String(), Key: id(key)})
	if errors.Is(err, pgx.ErrNoRows) {
		return agentemail.Message{}, agentemail.ErrNoThread
	}
	if err != nil {
		return agentemail.Message{}, err
	}
	send, err := m.send(ctx, row, all)
	if err != nil {
		return agentemail.Message{}, err
	}
	out := agentemail.Message{
		ID: send.Key, Send: send.ID, At: send.CreatedAt, Subject: send.Content.Subject, Text: send.Content.Text,
		From: &letter.Address{Name: send.Content.FromName, Address: send.From},
	}
	for _, to := range send.Content.To {
		out.To = append(out.To, letter.Address{Address: to})
	}
	if send.Content.ReplyTo != "" {
		out.ReplyTo = &letter.Address{Address: send.Content.ReplyTo}
	}
	for _, f := range send.Files {
		out.Attachments = append(out.Attachments, agentemail.Attachment{
			Number: f.Number, Name: f.Name, Type: f.Type, Size: f.Size, Kept: true,
		})
	}
	return out, nil
}
