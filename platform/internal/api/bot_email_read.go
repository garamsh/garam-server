package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"golang.org/x/net/idna"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/letter"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The bounds of one page of a bot's threads and of one thread.
const (
	emailThreadPage  = 50
	emailMessagePage = 50
)

// WithEmailReading gives the server what is read of bots' email. A
// server without it answers those reads unavailable.
func (s *Server) WithEmailReading(reading agentemail.Reading) *Server {
	s.emailReading = reading
	return s
}

// ListBotEmailThreads lists a bot's threads, the newest first, to who
// may read its email.
func (s *Server) ListBotEmailThreads(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug,
	params apigen.ListBotEmailThreadsParams) {
	o, bot := orgGRN(orgSlug), registration.NewBotGRN(orgGRN(orgSlug), slug)
	if err := s.emailThreadReader(r, o, bot); err != nil {
		writeError(w, err)
		return
	}
	page, err := listfilter.ParsePage(params.PageSize, params.PageToken, emailThreadPage)
	if err != nil {
		writeError(w, err)
		return
	}
	folder := agentemail.Folder{Spam: params.Spam != nil && *params.Spam}
	threads, err := s.emailReading.Threads(r.Context(), o, bot, folder, page.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	threads, next := listfilter.Cut(threads, page, func(t agentemail.Thread) listfilter.Cursor {
		return listfilter.At(t.LastAt, t.ID.String())
	})
	// Email bears the mark of outside words, every thread of it.
	if threads, err = asGiven(s, r, threads, unkept[agentemail.Thread]); err != nil {
		writeError(w, err)
		return
	}
	out := apigen.EmailThreadPage{Threads: make([]apigen.EmailThread, 0, len(threads)), NextPageToken: next}
	for _, t := range threads {
		out.Threads = append(out.Threads, emailThread(t))
	}
	writeJSON(w, http.StatusOK, out)
}

// GetBotEmailThread answers a thread, the oldest email first.
func (s *Server) GetBotEmailThread(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug,
	thread apigen.EmailThreadId, params apigen.GetBotEmailThreadParams) {
	o, bot := orgGRN(orgSlug), registration.NewBotGRN(orgGRN(orgSlug), slug)
	if err := s.emailThreadReader(r, o, bot); err != nil {
		writeError(w, err)
		return
	}
	id, err := uuid.Parse(thread)
	if err != nil {
		writeError(w, agentemail.ErrNoThread)
		return
	}
	page, err := listfilter.ParsePage(params.PageSize, params.PageToken, emailMessagePage)
	if err != nil {
		writeError(w, err)
		return
	}
	one, messages, after, err := s.emailReading.Thread(r.Context(), o, bot, id, page.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.givenOne(r, true); err != nil {
		writeError(w, err)
		return
	}
	// The store says where the next page begins: an email that went as
	// the page was read leaves it short with more behind it.
	var next *string
	if after != nil {
		token := after.Token()
		next = &token
	}
	out := apigen.EmailThreadDetail{
		Thread: emailThread(one), Emails: make([]apigen.Email, 0, len(messages)), NextPageToken: next,
	}
	for _, m := range messages {
		out.Emails = append(out.Emails, emailMessage(m))
	}
	writeJSON(w, http.StatusOK, out)
}

// emailThreadReader holds a read of a bot's threads to who
// mayReadBotEmail admits. To anybody else there is no thread.
func (s *Server) emailThreadReader(r *http.Request, o, bot grn.GRN) error {
	if err := s.mayReadBotEmail(r, o, bot, agentemail.ErrNoThread); err != nil {
		return err
	}
	if s.emailReading == nil {
		return errorx.New(errorx.KindUnavailable, "email is not read here")
	}
	return nil
}

// mayReadBotEmail holds a request to the session of a person who reads
// the bot's email, or to the bot's own token in a run whose every asker
// does (ADR-0476 decision 20). Anybody else is answered none.
func (s *Server) mayReadBotEmail(r *http.Request, o, bot grn.GRN, none error) error {
	var readers []grn.GRN
	if delegatedPresented(r) {
		u, err := s.delegated(r)
		if err != nil {
			return err
		}
		if u.GRN != bot {
			return none
		}
		if err := identity.RequireScope(u.Scope, org.ActionEmailRead); err != nil {
			return err
		}
		if u.BotRun == "" || s.runs == nil {
			return none
		}
		if s.emailRecipients == nil {
			return agentemail.ErrUnconfigured
		}
		// The bot is asked too, with its owner where it has one, so that
		// a rule that forbids it holds whoever asked (garam ADR-0482
		// decision 17).
		q := partiesOf(u)
		q.Action = org.ActionEmailRead
		if q.Resource, err = s.emailResource(r.Context(), o, bot); err != nil {
			return err
		}
		allowed, err := s.decides(r, q)
		if err != nil {
			return err
		}
		if !allowed {
			return none
		}
		askers, err := s.runs.Askers(r.Context(), u.BotRun)
		if err != nil {
			return err
		}
		for _, asker := range askers {
			person, err := grn.Parse(asker)
			if err != nil {
				return none
			}
			readers = append(readers, person)
		}
	} else {
		u, _, err := s.emailMember(r, o)
		if err != nil {
			return err
		}
		readers = []grn.GRN{u.GRN}
	}
	may, err := s.mayReadEmail(r.Context(), o, bot, readers)
	if err != nil {
		return err
	}
	if !may {
		return none
	}
	return nil
}

// mayReadEmail answers whether every one of readers may read the bot's
// email: by the rows that say who reads it, and then by the policy.
// Nobody may where none are named.
func (s *Server) mayReadEmail(ctx context.Context, o, bot grn.GRN, readers []grn.GRN) (bool, error) {
	may, err := s.emailRecipients.MayReadAll(ctx, o, bot, readers)
	if err != nil || !may {
		return false, err
	}
	resource, err := s.emailResource(ctx, o, bot)
	if err != nil {
		return false, err
	}
	for _, reader := range readers {
		q := policydecision.Question{Subject: reader, Action: org.ActionEmailRead, Resource: resource}
		d, err := s.decisions.Evaluate(ctx, q)
		if err != nil {
			return false, s.issuer.Undecided(ctx, q, err)
		}
		if !d.Allowed {
			return false, nil
		}
	}
	return true, nil
}

// emailResource is what the policy is asked about for a bot's email: the
// bot, and the organization where garam's rows say the policy is told of
// no such bot, which it would refuse whoever asked. Its email stays.
func (s *Server) emailResource(ctx context.Context, o, bot grn.GRN) (grn.GRN, error) {
	known, err := s.emailRecipients.PolicyKnows(ctx, bot)
	if err != nil || known {
		return bot, err
	}
	return o, nil
}

func emailThread(t agentemail.Thread) apigen.EmailThread {
	count, waiting, with := t.Count, t.Waiting, emailMailboxes(t.With)
	return apigen.EmailThread{
		Id: t.ID.String(), LastAt: t.LastAt, Subject: &t.Subject, Count: &count, Waiting: &waiting, With: &with,
	}
}

func emailMailbox(a letter.Address) apigen.EmailMailbox {
	out := apigen.EmailMailbox{Address: a.Address}
	if a.Name != "" {
		out.Name = &a.Name
	}
	if ascii := asciiAddress(a.Address); ascii != "" {
		out.Ascii = &ascii
	}
	return out
}

// asciiAddress is an address with its domain in the ASCII form, by which
// a name of look-alike letters is told, and empty where the domain is
// written so already (ADR-0482 decision 16).
func asciiAddress(address string) string {
	at := strings.LastIndexByte(address, '@')
	if at < 0 {
		return ""
	}
	domain := address[at+1:]
	ascii, err := idna.Lookup.ToASCII(domain)
	if err != nil {
		// A name no look-up takes is still shown as what it is made of.
		ascii, err = idna.Punycode.ToASCII(domain)
	}
	if err != nil || strings.EqualFold(ascii, domain) {
		return ""
	}
	return address[:at+1] + ascii
}

func emailMailboxes(all []letter.Address) []apigen.EmailMailbox {
	out := make([]apigen.EmailMailbox, 0, len(all))
	for _, a := range all {
		out = append(out, emailMailbox(a))
	}
	return out
}

func emailMessage(m agentemail.Message) apigen.Email {
	direction := apigen.EmailIn
	to, cc := emailMailboxes(m.To), emailMailboxes(m.Cc)
	out := apigen.Email{
		Id: m.ID.String(), At: m.At, Direction: &direction, To: &to, Cc: &cc, Subject: &m.Subject, Text: &m.Text,
		Truncated: &m.Truncated, Automatic: &m.Automatic, Virus: &m.Virus, Spam: &m.Spam,
	}
	if m.Send != uuid.Nil {
		direction = apigen.EmailOut
		send := m.Send.String()
		out.Send = &send
	} else if m.SenderKnown {
		// Absent means it is not known.
		out.SenderKnown = &m.SenderKnown
	}
	if m.From != nil {
		from := emailMailbox(*m.From)
		out.From = &from
	}
	if m.ReplyTo != nil {
		replyTo := emailMailbox(*m.ReplyTo)
		out.ReplyTo = &replyTo
	}
	attachments := make([]apigen.EmailAttachment, 0, len(m.Attachments))
	for _, a := range m.Attachments {
		one := apigen.EmailAttachment{Id: strconv.Itoa(a.Number), Name: &a.Name, Type: &a.Type, Kept: &a.Kept}
		// The size of what was not stored is not known.
		if a.Sized {
			one.Size = &a.Size
		}
		attachments = append(attachments, one)
	}
	out.Attachments = &attachments
	return out
}
