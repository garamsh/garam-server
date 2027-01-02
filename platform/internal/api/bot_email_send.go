package api

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// EmailSendBody bounds the body of a send: its 1 MiB of text, as JSON
// writes it at the longest, and the rest. The composition root holds a
// request to it.
const EmailSendBody = 7 << 20

// WithEmailSends gives the server what takes bots' sends (ADR-0476
// decisions 14 to 18). A server without it answers them unavailable.
func (s *Server) WithEmailSends(out *agentemail.Outbound) *Server {
	if out.May == nil {
		out.May = s.mayBotSend
	}
	s.emailOutbound = out
	return s
}

// SendBotEmail takes what a bot asks to send, with the bot's credential
// and no person's session. How the run it is asked in began, and what is
// in it, are read from garam's own rows and never from the request.
func (s *Server) SendBotEmail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug) {
	o, bot := orgGRN(orgSlug), registration.NewBotGRN(orgGRN(orgSlug), slug)
	sender, asking, err := s.emailSender(r, bot)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.emailOutbound == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "email is not sent here"))
		return
	}
	var body apigen.EmailSendRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	asked, err := askedSend(body)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.emailOutbound.Admit(r.Context(), o, bot, asked); err != nil {
		writeEmailSendError(w, err)
		return
	}
	files, err := s.emailCopies(r, orgSlug, sender, asked.Attachments)
	if err != nil {
		writeError(w, err)
		return
	}
	named, err := s.namedLines(r, o)
	if err != nil {
		writeError(w, err)
		return
	}
	send, err := s.emailOutbound.Ask(r.Context(), o, bot, agentemail.Making{
		Asked: asked, Asking: asking, Files: files, Named: named,
	})
	if err != nil {
		writeEmailSendError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, emailSend(send))
}

// emailSendPage bounds one page of a bot's sends.
const emailSendPage = 50

// ListBotEmailSends lists what a bot sent or asked to send, the newest
// first, to who may read its email.
func (s *Server) ListBotEmailSends(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug,
	params apigen.ListBotEmailSendsParams) {
	o, bot := orgGRN(orgSlug), registration.NewBotGRN(orgGRN(orgSlug), slug)
	if err := s.emailSendReader(r, o, bot); err != nil {
		writeError(w, err)
		return
	}
	page, err := listfilter.ParsePage(params.PageSize, params.PageToken, emailSendPage)
	if err != nil {
		writeError(w, err)
		return
	}
	query := agentemail.SendQuery{Page: page.Filter()}
	if params.State != nil {
		query.State = agentemail.SendState(*params.State)
	}
	if params.Thread != nil {
		if query.Thread, err = uuid.Parse(*params.Thread); err != nil {
			writeError(w, agentemail.ErrSendNotFound)
			return
		}
	}
	sends, err := s.emailOutbound.List(r.Context(), o, bot, query)
	if err != nil {
		writeError(w, err)
		return
	}
	sends, next := listfilter.Cut(sends, page, func(one agentemail.Send) listfilter.Cursor {
		return listfilter.At(one.CreatedAt, one.Key.String())
	})
	// Email bears the mark of outside words, what a bot sent of it too.
	if sends, err = asGiven(s, r, sends, unkept[agentemail.Send]); err != nil {
		writeError(w, err)
		return
	}
	out := apigen.EmailSendPage{Sends: make([]apigen.EmailSend, 0, len(sends)), NextPageToken: next}
	for _, one := range sends {
		out.Sends = append(out.Sends, emailSend(one))
	}
	writeJSON(w, http.StatusOK, out)
}

// GetBotEmailSend answers one send, with all of what goes and why it
// waits.
func (s *Server) GetBotEmailSend(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug,
	send apigen.EmailSendId) {
	o, bot := orgGRN(orgSlug), registration.NewBotGRN(orgGRN(orgSlug), slug)
	if err := s.emailSendReader(r, o, bot); err != nil {
		writeError(w, err)
		return
	}
	id, err := uuid.Parse(send)
	if err != nil {
		writeError(w, agentemail.ErrSendNotFound)
		return
	}
	one, err := s.emailOutbound.Get(r.Context(), o, bot, id)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.givenOne(r, true); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, emailSend(one))
}

// AnswerBotEmailSend is the responsible person's press on a send that
// waits or whose outcome is unknown. It takes a person's session: no
// bot's token answers a send (garam's ADR-0482 decision 16).
func (s *Server) AnswerBotEmailSend(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug,
	send apigen.EmailSendId) {
	o, bot := orgGRN(orgSlug), registration.NewBotGRN(orgGRN(orgSlug), slug)
	u, err := s.emailReader(r, o, bot)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.EmailSendAnswer
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	id, err := uuid.Parse(send)
	if err != nil {
		writeError(w, agentemail.ErrSendNotFound)
		return
	}
	one, err := s.emailOutbound.Press(r.Context(), o, bot, agentemail.Press{
		ID: id, Person: u, Kind: agentemail.PressKind(body.Answer), Revision: body.Revision,
		ToReplyTo: body.ToReplyTo != nil && *body.ToReplyTo,
	})
	if err != nil {
		writeEmailSendError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, emailSend(one))
}

// emailSendReader holds a read of a bot's sends to who mayReadBotEmail
// admits. To anybody else there is no send.
func (s *Server) emailSendReader(r *http.Request, o, bot grn.GRN) error {
	if err := s.mayReadBotEmail(r, o, bot, agentemail.ErrSendNotFound); err != nil {
		return err
	}
	if s.emailOutbound == nil {
		return errorx.New(errorx.KindUnavailable, "email is not sent here")
	}
	return nil
}

// emailReader holds a press to the session of the responsible person or
// a reader: no bot's token answers a send. No role opens a bot's email,
// and whoever may not read it is told nothing is there (garam's ADR-0482
// decision 9).
func (s *Server) emailReader(r *http.Request, o, bot grn.GRN) (grn.GRN, error) {
	var none grn.GRN
	u, c, err := s.emailMember(r, o)
	if err != nil {
		return none, err
	}
	may, err := s.mayReadEmail(r.Context(), c.org, bot, []grn.GRN{u.GRN})
	if err != nil {
		return none, err
	}
	if !may {
		return none, agentemail.ErrSendNotFound
	}
	if s.emailOutbound == nil {
		return none, errorx.New(errorx.KindUnavailable, "email is not sent here")
	}
	return u.GRN, nil
}

// emailSender holds a request to the bot's own credential or token, and
// answers the bot as it was admitted and what is known of the run it was
// made in. A credential names no run.
func (s *Server) emailSender(r *http.Request, bot grn.GRN) (*user.User, agentemail.Asking, error) {
	var none agentemail.Asking
	if delegatedPresented(r) {
		u, err := s.delegated(r)
		if err != nil {
			return nil, none, err
		}
		if u.GRN != bot {
			return nil, none, registration.ErrBotNotFound
		}
		if err := identity.RequireScope(u.Scope, org.ActionEmailSend); err != nil {
			return nil, none, err
		}
		return u, agentemail.Asking{Run: u.BotRun, PersonBegan: u.BotRunByPerson, Outside: u.BotRunOutside}, nil
	}
	held, err := s.botWithCredential(r, apigen.Org(bot.Organization), apigen.RegisteredBotSlug(bot.Identifier))
	if err != nil {
		return nil, none, err
	}
	return &user.User{GRN: held}, none, nil
}

// mayBotSend asks the policy for iam:email.send on the bot, of the bot
// and, where a person owns it, of them with it (ADR-0476 decision 14). It
// is asked as a send is taken, pressed and let go after a delay, the last
// two with no request of the bot's. A bot the policy lets send that is
// switched off answers agentemail.ErrBotOff.
func (s *Server) mayBotSend(ctx context.Context, o, bot grn.GRN) error {
	q := policydecision.Question{Subject: bot, Action: org.ActionEmailSend, Resource: bot}
	if s.registrations != nil {
		b, err := s.registrations.Get(ctx, bot)
		switch {
		case errorx.IsKind(err, errorx.KindNotFound):
		case err != nil:
			return err
		case b.Owner.ServiceType == user.ServiceType:
			q.Subject, q.Actor = b.Owner, bot
		}
	}
	d, err := s.decisions.Evaluate(ctx, q)
	if err != nil {
		return s.issuer.Undecided(ctx, q, err)
	}
	if !d.Allowed {
		return errorx.New(errorx.KindPermissionDenied, "the policy does not let this bot send email")
	}
	if s.botRecords == nil {
		return nil
	}
	off, err := s.botRecords.SwitchedOff(ctx, o, bot)
	if err != nil {
		return err
	}
	if off {
		return agentemail.ErrBotOff
	}
	return nil
}

// askedSend reads a request. No run is yet given an email by garam, so
// none may be answered.
func askedSend(body apigen.EmailSendRequest) (agentemail.Asked, error) {
	out := agentemail.Asked{ID: body.Id, To: body.To, Subject: body.Subject, Text: body.Text}
	var err error
	if out.From, err = uuid.Parse(body.From); err != nil {
		return agentemail.Asked{}, agentemail.ErrNoFrom
	}
	if body.Answers != nil {
		return agentemail.Asked{}, agentemail.ErrNotFound
	}
	if body.Attachments != nil {
		out.Attachments = *body.Attachments
	}
	return out, nil
}

// writeEmailSendError answers a refused send, with when one past a limit
// may be asked again.
func writeEmailSendError(w http.ResponseWriter, err error) {
	var limited *agentemail.SendLimited
	if errors.As(err, &limited) {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(limited.RetryAfter.Seconds())))))
	}
	writeError(w, err)
}

func emailSend(s agentemail.Send) apigen.EmailSend {
	thread, revision, kind := s.Thread.String(), s.Revision, apigen.EmailAddressKind(agentemail.KindOwn)
	out := apigen.EmailSend{
		Id: s.ID.String(), State: apigen.EmailSendState(s.State), Revision: &revision, Thread: &thread,
		CreatedAt: &s.CreatedAt,
	}
	if s.From != "" {
		out.From = &apigen.EmailAddress{Id: s.AddressID.String(), Address: s.From, Kind: &kind}
	}
	// What was deleted for its age is not answered as empty.
	if s.ContentDeletedAt.IsZero() {
		out.FromName, out.Subject, out.Text = &s.Content.FromName, &s.Content.Subject, &s.Content.Text
		to := make([]apigen.EmailRecipient, 0, len(s.Content.To))
		for _, address := range s.Content.To {
			to = append(to, apigen.EmailRecipient{Address: address})
		}
		out.To = &to
		if s.Content.ReplyTo != "" {
			out.ReplyTo = &s.Content.ReplyTo
		}
	} else {
		out.ContentDeletedAt = &s.ContentDeletedAt
	}
	if len(s.Why) > 0 {
		why := make([]apigen.EmailWaitReason, 0, len(s.Why))
		for _, reason := range s.Why {
			why = append(why, apigen.EmailWaitReason(reason))
		}
		out.Why = &why
	}
	if s.State == agentemail.SendWaiting {
		lapses := s.CreatedAt.Add(agentemail.LapsesAfter)
		out.LapsesAt = &lapses
	}
	if s.Again != uuid.Nil {
		again := s.Again.String()
		out.Again = &again
	}
	if len(s.Files) > 0 {
		files := make([]apigen.EmailAttachment, 0, len(s.Files))
		for _, f := range s.Files {
			// The send holds its own copy, which the person who presses
			// reads first.
			name, kind, size, kept := f.Name, f.Type, f.Size, true
			files = append(files, apigen.EmailAttachment{
				Id: strconv.Itoa(f.Number), Name: &name, Type: &kind, Size: &size, Kept: &kept,
			})
		}
		out.Attachments = &files
	}
	return out
}
