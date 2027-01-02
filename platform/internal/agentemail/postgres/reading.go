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
		out, err = box.listed(ctx, rows, folder.Spam, all)
		if err != nil {
			return err
		}
		return nil
	})
	return out, err
}

// Thread implements agentemail.Reading.
func (s *Sends) Thread(ctx context.Context, org, bot grn.GRN, thread uuid.UUID,
	page listfilter.Filter) (agentemail.Thread, []agentemail.Message, *listfilter.Cursor, error) {
	var out agentemail.Thread
	var messages []agentemail.Message
	var next *listfilter.Cursor
	params := db.ThreadEmailsParams{OrgGrn: org.String(), Thread: id(thread), Most: int32(page.Limit)}
	var err error
	if params.AfterAt, params.AfterID, err = after(page.After); err != nil {
		return out, nil, nil, err
	}
	err = s.read(ctx, org, bot, "read an email thread", func(box mailbox, all []agentemail.Address) error {
		// A thread of spam alone is in the spam folder.
		var row db.ReadThreadsRow
		found, folder := false, false
		for _, spam := range []bool{false, true} {
			rows, err := box.q.ReadThreads(ctx, db.ReadThreadsParams{
				OrgGrn: org.String(), BotGrn: bot.String(), Thread: id(thread), Spam: spam, Most: 1,
			})
			if err != nil {
				return err
			}
			if len(rows) > 0 {
				row, found, folder = rows[0], true, spam
				break
			}
		}
		if !found {
			return agentemail.ErrNoThread
		}
		listed, err := box.listed(ctx, []db.ReadThreadsRow{row}, folder, all)
		if err != nil {
			return err
		}
		out = listed[0]
		went, err := box.q.ThreadEmails(ctx, params)
		if err != nil {
			return err
		}
		lines := make([]agentemail.ThreadLine, 0, len(went))
		for _, w := range went {
			lines = append(lines, agentemail.ThreadLine{At: w.At.Time, ID: w.Of.Bytes, Size: w.Size})
		}
		// The filter asks for one line past the page.
		messages, next, err = agentemail.ThreadPage(lines, page.Limit-1,
			func(i int) (agentemail.Message, bool, error) {
				one, err := box.message(ctx, went[i].Of.Bytes, went[i].Sent, all)
				// One deleted for its age since it was listed is left out.
				if errors.Is(err, pgx.ErrNoRows) {
					return one, false, nil
				}
				return one, err == nil, err
			})
		return err
	})
	return out, messages, next, err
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

// listed are threads as a list shows them in a folder: the subject is
// the oldest email's, and whom it is with the newest's. It is one query
// however many threads there are, and opens two of each at most.
func (m mailbox) listed(ctx context.Context, rows []db.ReadThreadsRow, spam bool,
	all []agentemail.Address) ([]agentemail.Thread, error) {
	threads := make([]pgtype.UUID, len(rows))
	for i, row := range rows {
		threads[i] = row.ID
	}
	ends, err := m.q.ThreadEnds(ctx, db.ThreadEndsParams{OrgGrn: m.org.String(), Threads: threads, Spam: spam})
	if err != nil {
		return nil, err
	}
	of := map[pgtype.UUID][]db.ThreadEndsRow{}
	for _, end := range ends {
		of[end.ThreadID] = append(of[end.ThreadID], end)
	}
	out := make([]agentemail.Thread, 0, len(rows))
	for _, row := range rows {
		one := agentemail.Thread{ID: row.ID.Bytes, LastAt: row.LastAt.Time, Count: int(row.Count), Waiting: row.Waiting}
		if mine := of[row.ID]; len(mine) > 0 {
			first, err := m.end(ctx, mine[0])
			if err != nil {
				return nil, err
			}
			last := first
			if len(mine) > 1 {
				if last, err = m.end(ctx, mine[len(mine)-1]); err != nil {
					return nil, err
				}
			}
			one.Subject = first.subject
			for _, a := range last.with {
				if !slices.ContainsFunc(all, func(own agentemail.Address) bool { return strings.EqualFold(own.Address, a.Address) }) {
					one.With = append(one.With, a)
				}
			}
		}
		out = append(out, one)
	}
	return out, nil
}

// threadEnd is what a list takes from one end of a thread.
type threadEnd struct {
	subject string
	with    []letter.Address
}

// end opens one end of a thread, without what is attached to it.
func (m mailbox) end(ctx context.Context, row db.ThreadEndsRow) (threadEnd, error) {
	var out threadEnd
	if row.Sent {
		var content agentemail.SendContent
		if err := m.open(ctx, row.Of.Bytes, agentemail.ColumnSend, row.KeyVersion, row.ContentSealed, &content); err != nil {
			return out, err
		}
		out.subject = content.Subject
		for _, to := range content.To {
			out.with = append(out.with, letter.Address{Address: to})
		}
		return out, nil
	}
	var content said
	if err := m.open(ctx, row.Of.Bytes, agentemail.ColumnEmail, row.KeyVersion, row.ContentSealed, &content); err != nil {
		return out, err
	}
	out.subject, out.with = content.Subject, content.To
	if len(content.From) > 0 {
		out.with = content.From[:1]
	}
	out.with = slices.Concat(out.with, content.Cc)
	return out, nil
}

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
	// What came is not said to be kept until there is a way to read it.
	for i, named := range content.Attachments {
		size, has := kept[i]
		out.Attachments = append(out.Attachments, agentemail.Attachment{
			Number: i, Name: named.Name, Type: named.Type, Size: size, Sized: has,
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
	for _, f := range send.Files {
		out.Attachments = append(out.Attachments, agentemail.Attachment{
			Number: f.Number, Name: f.Name, Type: f.Type, Size: f.Size, Sized: true, Kept: true,
		})
	}
	return out, nil
}
