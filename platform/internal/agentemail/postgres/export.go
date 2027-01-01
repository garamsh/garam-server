package postgres

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/letter"
	"github.com/garamsh/garam-server/platform/internal/agentemail/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/blob"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Export is the Part of an organization's email (ADR-0479). Spam, and
// email held while its domain was not connected, are not in it.
type Export struct {
	pool  *pgxpool.Pool
	keys  sealedtext.KeySpace
	files blob.Store
	// Most is the most emails a file holds: the oldest are left out.
	Most int
}

// mostEmails is the Most of an Export unless a test says otherwise.
const mostEmails = 1_000_000

// NewExport answers the Part, which reads attachments from files.
func NewExport(pool *pgxpool.Pool, keys sealedtext.KeySpace, files blob.Store) *Export {
	return &Export{pool: pool, keys: keys, files: files, Most: mostEmails}
}

var _ orgexport.Part = (*Export)(nil)

const readOp = "read an organization's email for its file"

// WriteExport implements orgexport.Part.
func (e *Export) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	of := org.String()
	list := func(name string, page orgexport.Page[orgexport.Row]) error {
		return orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/"+name, page)
	}
	if err := list("email-domains.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		return e.rows(ctx, func(q *db.Queries) ([]orgexport.Row, error) {
			rows, err := q.ExportDomains(ctx, db.ExportDomainsParams{OrgGrn: of, After: after, Most: orgexport.PageSize})
			return orgexport.AsRows(rows), err
		})
	}); err != nil {
		return err
	}
	if err := e.addresses(ctx, org, w); err != nil {
		return err
	}
	if err := list("email-address-holders.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		return e.rows(ctx, func(q *db.Queries) ([]orgexport.Row, error) {
			rows, err := q.ExportHolders(ctx, db.ExportHoldersParams{OrgGrn: of, After: after, Most: orgexport.PageSize})
			return orgexport.AsRows(rows), err
		})
	}); err != nil {
		return err
	}
	if err := list("email-settings.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		return e.rows(ctx, func(q *db.Queries) ([]orgexport.Row, error) {
			rows, err := q.ExportSettings(ctx, db.ExportSettingsParams{OrgGrn: of, After: after, Most: orgexport.PageSize})
			return orgexport.AsRows(rows), err
		})
	}); err != nil {
		return err
	}
	if err := list("email-readers.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		return e.rows(ctx, func(q *db.Queries) ([]orgexport.Row, error) {
			rows, err := q.ExportReaders(ctx, db.ExportReadersParams{OrgGrn: of, After: after, Most: orgexport.PageSize})
			return orgexport.AsRows(rows), err
		})
	}); err != nil {
		return err
	}
	if err := list("email-sending.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		return e.rows(ctx, func(q *db.Queries) ([]orgexport.Row, error) {
			rows, err := q.ExportSendingState(ctx, db.ExportSendingStateParams{OrgGrn: of, After: after, Most: orgexport.PageSize})
			return orgexport.AsRows(rows), err
		})
	}); err != nil {
		return err
	}
	if err := orgexport.ListRows(ctx, w, orgexport.FolderEmail+"/threads.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		return e.rows(ctx, func(q *db.Queries) ([]orgexport.Row, error) {
			rows, err := q.ExportThreads(ctx, db.ExportThreadsParams{OrgGrn: of, After: after, Most: orgexport.PageSize})
			return orgexport.AsRows(rows), err
		})
	}); err != nil {
		return err
	}
	if err := orgexport.LineRows(ctx, w, orgexport.FolderEmail+"/received.jsonl", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		return e.rows(ctx, func(q *db.Queries) ([]orgexport.Row, error) {
			rows, err := q.ExportEmailRecords(ctx, db.ExportEmailRecordsParams{OrgGrn: of, After: after, Most: orgexport.PageSize})
			return orgexport.AsRows(rows), err
		})
	}); err != nil {
		return err
	}
	if err := orgexport.LineRows(ctx, w, orgexport.FolderEmail+"/sent.jsonl", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		return e.rows(ctx, func(q *db.Queries) ([]orgexport.Row, error) {
			rows, err := q.ExportSendRecords(ctx, db.ExportSendRecordsParams{OrgGrn: of, After: after, Most: orgexport.PageSize})
			return orgexport.AsRows(rows), err
		})
	}); err != nil {
		return err
	}
	from, err := e.from(ctx, org, w)
	if err != nil {
		return err
	}
	if err := e.received(ctx, org, from, w); err != nil {
		return err
	}
	return e.sent(ctx, org, from, w)
}

// rows reads one page of a list, its times written in UTC.
func (e *Export) rows(ctx context.Context, read func(*db.Queries) ([]orgexport.Row, error)) (out []orgexport.Row, err error) {
	err = pgx.BeginFunc(ctx, e.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if err := q.SayUTC(ctx); err != nil {
			return err
		}
		out, err = read(q)
		return err
	})
	return out, pgxerr.Classify(err, readOp, nil, nil)
}

// beginning is the oldest email a file holds, and zero for one that holds
// every email.
type beginning struct {
	at time.Time
	id uuid.UUID
}

// since is the beginning as a query compares to it, which the zero time
// is a value of too.
func (b beginning) since() pgtype.Timestamptz { return pgtype.Timestamptz{Time: b.at, Valid: true} }

// from answers where the emails of a file begin, and says in the file how
// many are left out before it.
func (e *Export) from(ctx context.Context, org grn.GRN, w orgexport.Writer) (beginning, error) {
	var out beginning
	var older int64
	err := w.Read(ctx, func(ctx context.Context) error {
		out, older = beginning{}, 0
		q := db.New(e.pool)
		count, err := q.ExportEmailCount(ctx, org.String())
		if err != nil || count <= int64(e.Most) {
			return pgxerr.Classify(err, readOp, nil, nil)
		}
		row, err := q.ExportOldestKept(ctx, db.ExportOldestKeptParams{OrgGrn: org.String(), Skip: int32(e.Most - 1)})
		if err != nil {
			return pgxerr.Classify(err, readOp, nil, nil)
		}
		out, older = beginning{at: row.At.Time, id: row.ID.Bytes}, count-int64(e.Most)
		return nil
	})
	if err == nil && older > 0 {
		w.LeaveOutOlder(int(older))
	}
	return out, err
}

// opened runs fn where the organization's sealed values can be opened.
func (e *Export) opened(ctx context.Context, org grn.GRN, fn func(mailbox) error) error {
	err := e.keys.WithSpaceKeys(ctx, readOp, func(tx pgx.Tx, keys seal.Keys) error {
		return fn(mailbox{q: db.New(tx), tx: tx, keys: keys, org: org})
	})
	if err != nil && errorx.KindOf(err) == errorx.KindUnknown {
		return errorx.Wrap(err, readOp, errorx.KindUnavailable)
	}
	return err
}

type exportedAddress struct {
	ID        uuid.UUID `json:"id"`
	Org       string    `json:"organization"`
	Domain    uuid.UUID `json:"domainId"`
	Address   string    `json:"address"`
	Kind      string    `json:"kind"`
	CreatedAt any       `json:"createdAt"`

	shut bool
}

// address is the address of one row, as people write it.
func (m mailbox) address(ctx context.Context, of uuid.UUID, version int32, sealed []byte, domain string) (string, error) {
	key, err := m.keys.Version(ctx, seal.Owner{GRN: m.org.String()}, version)
	if err != nil {
		return "", err
	}
	derived, err := key.Derive(seal.Emails, of.String())
	if err != nil {
		return "", err
	}
	name, err := derived.Open(seal.Place{Column: agentemail.ColumnAddress, Row: m.org.String()}, sealed)
	if err != nil {
		return "", errorx.Wrap(err, agentemail.ColumnAddress)
	}
	return string(name) + "@" + domain, nil
}

func (e *Export) addresses(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	out, err := orgexport.NewList(w, orgexport.FolderOrganization+"/email-addresses.json")
	if err != nil {
		return err
	}
	page := func(ctx context.Context, after string) (all []exportedAddress, err error) {
		err = e.opened(ctx, org, func(m mailbox) error {
			rows, err := m.q.ExportAddresses(ctx, db.ExportAddressesParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
			if err != nil {
				return err
			}
			all = make([]exportedAddress, len(rows))
			for i, r := range rows {
				all[i] = exportedAddress{ID: r.ID.Bytes, Org: org.String(), Domain: r.DomainID.Bytes, Kind: r.Kind, CreatedAt: r.CreatedAt.Time.UTC()}
				all[i].Address, err = m.address(ctx, all[i].ID, r.KeyVersion, r.NameSealed, r.Domain)
				if all[i].shut = errors.Is(err, seal.ErrSealed); err != nil && !all[i].shut {
					return err
				}
			}
			return nil
		})
		return all, err
	}
	err = orgexport.EachRow(ctx, w, page, func(a exportedAddress) string { return a.ID.String() }, func(a exportedAddress) error {
		if a.shut {
			w.Pass(orgexport.Item{Kind: orgexport.KindEmail, ID: a.ID.String()})
			return nil
		}
		return out.Add(a)
	})
	if err != nil {
		return err
	}
	return out.Close()
}

// exportedEmail is one email, opened, and the copies it goes with.
type exportedEmail struct {
	id    uuid.UUID
	email agentemail.KeptEmail
	files []exportedFile
	shut  bool
}

// exportedFile is a file's place in the store and the key of its pieces.
type exportedFile struct {
	name, kind string
	size       int64
	// object and piece name a piece, as it was sealed.
	object func(piece int) (string, cowork.Piece)
	key    cowork.FileKey
}

func (e *Export) received(ctx context.Context, org grn.GRN, from beginning, w orgexport.Writer) error {
	page := func(ctx context.Context, after string) (all []exportedEmail, err error) {
		err = e.opened(ctx, org, func(m mailbox) error {
			rows, err := m.q.ExportEmails(ctx, db.ExportEmailsParams{
				OrgGrn: org.String(), After: after, SinceAt: from.since(), SinceID: id(from.id), Most: orgexport.PageSize,
			})
			if err != nil {
				return err
			}
			all = make([]exportedEmail, len(rows))
			for i, r := range rows {
				one := &all[i]
				one.id = r.ID.Bytes
				var content said
				err := m.open(ctx, one.id, agentemail.ColumnEmail, r.KeyVersion, r.ContentSealed, &content)
				if err == nil {
					one.files, err = m.receivedFiles(ctx, one.id, content.Attachments)
				}
				if one.shut = errors.Is(err, seal.ErrSealed); one.shut {
					continue
				}
				if err != nil {
					return err
				}
				person := func(all []letter.Address) (out []agentemail.Person) {
					for _, a := range all {
						out = append(out, agentemail.Person{Name: a.Name, Address: a.Address})
					}
					return out
				}
				one.email = agentemail.KeptEmail{
					From: person(content.From), To: person(content.To), Cc: person(content.Cc), ReplyTo: person(content.ReplyTo),
					Subject: content.Subject, Text: content.Text, MessageID: content.MessageID,
					InReplyTo: content.InReplyTo, References: content.References, Date: r.ReceivedAt.Time,
				}
			}
			return nil
		})
		return all, err
	}
	return orgexport.EachRow(ctx, w, page, func(m exportedEmail) string { return m.id.String() }, func(m exportedEmail) error {
		return e.write(ctx, w, m)
	})
}

// receivedFiles are the attachments garam kept of an email.
func (m mailbox) receivedFiles(ctx context.Context, email uuid.UUID, named []saidAttachment) ([]exportedFile, error) {
	rows, err := m.q.ExportEmailAttachments(ctx, db.ExportEmailAttachmentsParams{OrgGrn: m.org.String(), EmailID: id(email)})
	if err != nil {
		return nil, err
	}
	out := make([]exportedFile, 0, len(rows))
	for _, r := range rows {
		key, err := m.keys.Version(ctx, seal.Owner{GRN: m.org.String()}, r.KeyVersion)
		if err != nil {
			return nil, err
		}
		derived, err := key.Derive(seal.Emails, email.String())
		if err != nil {
			return nil, err
		}
		number := strconv.Itoa(int(r.Number))
		encoded, err := derived.Open(seal.Place{Column: agentemail.ColumnFileKey, Row: m.org.String() + " " + number}, r.FileKeySealed)
		if err != nil {
			return nil, errorx.Wrap(err, agentemail.ColumnFileKey)
		}
		f := exportedFile{size: r.Size}
		raw, err := base64.StdEncoding.DecodeString(string(encoded))
		if err != nil || len(raw) != len(f.key) {
			return nil, errorx.New(errorx.KindInternal, "an attachment's key is not one")
		}
		copy(f.key[:], raw)
		if int(r.Number) < len(named) {
			f.name, f.kind = named[r.Number].Name, named[r.Number].Type
		}
		file := email.String() + "/" + number
		f.object = func(piece int) (string, cowork.Piece) {
			object := pieceName(email, int(r.Number), piece)
			return object, cowork.Piece{File: file, Size: f.size, Number: piece, Object: object}
		}
		out = append(out, f)
	}
	return out, nil
}

// exportedSend is one send, opened.
type exportedSend struct {
	key uuid.UUID
	exportedEmail
}

func (e *Export) sent(ctx context.Context, org grn.GRN, from beginning, w orgexport.Writer) error {
	page := func(ctx context.Context, after string) (all []exportedSend, err error) {
		err = e.opened(ctx, org, func(m mailbox) error {
			rows, err := m.q.ExportSends(ctx, db.ExportSendsParams{
				OrgGrn: org.String(), After: after, SinceAt: from.since(), SinceID: id(from.id), Most: orgexport.PageSize,
			})
			if err != nil {
				return err
			}
			all = make([]exportedSend, len(rows))
			for i, r := range rows {
				all[i].key, all[i].id = r.Key.Bytes, r.Key.Bytes
				err := m.sendEmail(ctx, r, &all[i].exportedEmail)
				if all[i].shut = errors.Is(err, seal.ErrSealed); err != nil && !all[i].shut {
					return err
				}
			}
			return nil
		})
		return all, err
	}
	return orgexport.EachRow(ctx, w, page, func(s exportedSend) string { return s.key.String() }, func(s exportedSend) error {
		return e.write(ctx, w, s.exportedEmail)
	})
}

// sendEmail reads one send as the email it is.
func (m mailbox) sendEmail(ctx context.Context, r db.EmailSend, out *exportedEmail) error {
	var content agentemail.SendContent
	if err := m.open(ctx, out.id, agentemail.ColumnSend, r.KeyVersion.Int32, r.ContentSealed, &content); err != nil {
		return err
	}
	a, err := m.q.ExportAddress(ctx, db.ExportAddressParams{OrgGrn: m.org.String(), ID: r.AddressID})
	if err != nil {
		return err
	}
	from, err := m.address(ctx, a.ID.Bytes, a.KeyVersion, a.NameSealed, a.Domain)
	if err != nil {
		return err
	}
	out.email = agentemail.KeptEmail{
		From: []agentemail.Person{{Name: content.FromName, Address: from}}, Subject: content.Subject, Text: content.Text,
		MessageID: out.id.String() + "@" + a.Domain, InReplyTo: []string{content.InReplyTo}, References: content.References,
		Date: r.CreatedAt.Time, State: r.State,
	}
	for _, to := range content.To {
		out.email.To = append(out.email.To, agentemail.Person{Address: to})
	}
	copies, err := m.copies(ctx, out.id)
	if err != nil {
		return err
	}
	for _, k := range copies {
		out.files = append(out.files, exportedFile{name: k.what.Name, kind: k.what.Type, size: k.size, key: k.key, object: k.object})
	}
	return nil
}

// write writes one email as an .eml. A file of it that cannot be read is
// passed, and the email is then not whole.
func (e *Export) write(ctx context.Context, w orgexport.Writer, m exportedEmail) error {
	item := orgexport.Item{Kind: orgexport.KindEmail, ID: m.id.String()}
	if m.shut {
		w.Pass(item)
		return nil
	}
	whole := true
	for _, f := range m.files {
		m.email.Files = append(m.email.Files, agentemail.KeptFile{Name: f.name, Type: f.kind, Write: func(to io.Writer) error {
			err := e.content(ctx, f, to)
			if errors.Is(err, blob.ErrNotFound) || errors.Is(err, cowork.ErrPieceDamaged) {
				whole = false
				return nil
			}
			return err
		}})
	}
	to, err := w.Create(orgexport.FolderEmail+"/"+orgexport.Name(m.email.Subject, m.id.String(), ".eml"), false)
	if err != nil {
		return err
	}
	if err := agentemail.WriteEML(to, m.email); err != nil {
		return err
	}
	if !whole {
		w.Pass(item)
	}
	return nil
}

func (e *Export) content(ctx context.Context, f exportedFile, to io.Writer) error {
	if f.size > 0 && e.files == nil {
		return blob.ErrNotFound
	}
	for i := 0; int64(i)*cowork.PieceSize < f.size; i++ {
		name, piece := f.object(i)
		sealed, err := e.files.Get(ctx, name)
		if err != nil {
			return errorx.Wrap(err, "read an attachment", errorx.KindUnavailable)
		}
		plain, err := cowork.OpenPiece(f.key, piece, sealed)
		if err != nil {
			return err
		}
		if _, err := to.Write(plain); err != nil {
			return errorx.Wrap(err, "write an attachment")
		}
	}
	return nil
}
