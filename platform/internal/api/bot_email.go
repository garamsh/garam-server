package api

import (
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// unownedEmailPage is the most bots one page of the list holds.
const unownedEmailPage = 100

// GetBotEmail answers a bot's email to each who asks as much as they may
// see: everything to who is responsible, reads or configures the bot,
// whether it is on and who is responsible to another member, and its
// addresses to the bot itself.
func (s *Server) GetBotEmail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug) {
	o, bot := orgGRN(orgSlug), registration.NewBotGRN(orgGRN(orgSlug), slug)
	if _, credential, ok := strings.Cut(r.Header.Get("Authorization"), " "); delegatedPresented(r) ||
		ok && strings.HasPrefix(credential, registration.CredentialPrefix) {
		s.botOwnEmail(w, r, orgSlug, slug)
		return
	}
	u, c, err := s.emailMember(r, o)
	if err != nil {
		writeError(w, err)
		return
	}
	// A deployment with no mail service is told apart from an organization
	// with no domain.
	if s.emailDomains == nil {
		writeError(w, agentemail.ErrUnconfigured)
		return
	}
	set, err := s.emailRecipients.Read(r.Context(), o, bot)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeBotEmail(w, r, u, c, bot, set)
}

// botOwnEmail answers a bot's token or credential its own bot's email: its
// addresses and no email, so a token names the action the bot's own mailbox
// asks, and iam:email.read is left to what reads email.
func (s *Server) botOwnEmail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug) {
	o := orgGRN(orgSlug)
	bot, _, err := s.botOrDelegated(r, orgSlug, slug, message.ActionSend)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.emailRecipients == nil {
		writeJSON(w, http.StatusOK, apigen.BotEmail{On: false})
		return
	}
	set, err := s.emailRecipients.Read(r.Context(), o, bot)
	if err != nil {
		writeError(w, err)
		return
	}
	available, _, err := s.emailAvailable(r, o)
	if err != nil {
		writeError(w, err)
		return
	}
	stopped, err := s.sendingStopped(r.Context(), o)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.BotEmail{
		On: set.On, Available: &available, Addresses: emailAddresses(set.Addresses), SendingStopped: stopped,
	})
}

// emailMember is the person of a session who is a member of the
// organization.
func (s *Server) emailMember(r *http.Request, o grn.GRN) (*user.User, *caller, error) {
	u, err := s.currentUser(r)
	if err != nil {
		return nil, nil, err
	}
	c, err := s.callerIn(r, o, u)
	if err != nil {
		return nil, nil, err
	}
	if s.emailRecipients == nil {
		return nil, nil, agentemail.ErrUnconfigured
	}
	return u, c, nil
}

// emailAvailable answers whether email can be turned on: a connected
// domain that receives is there, and answers those.
func (s *Server) emailAvailable(r *http.Request, o grn.GRN) (bool, []apigen.EmailDomain, error) {
	receiving := []apigen.EmailDomain{}
	if s.emailDomains == nil {
		return false, receiving, nil
	}
	domains, err := s.emailDomains.Live(r.Context(), o)
	if err != nil {
		return false, nil, err
	}
	for _, d := range domains {
		if d.State == agentemail.StateConnected && d.Receives {
			receiving = append(receiving, apigen.EmailDomain{Id: d.ID.String(), Name: d.Name, State: apigen.EmailDomainState(d.State)})
		}
	}
	return len(receiving) > 0, receiving, nil
}

// writeBotEmail answers set as far as the person may see it.
func (s *Server) writeBotEmail(w http.ResponseWriter, r *http.Request, u *user.User, c *caller, bot grn.GRN, set agentemail.Settings) {
	mayConfigure, err := s.allows(r, c, bot, org.ActionBotConfigure)
	if err != nil {
		writeError(w, err)
		return
	}
	mayRead, err := s.emailRecipients.MayReadAll(r.Context(), c.org, bot, []grn.GRN{u.GRN})
	if err != nil {
		writeError(w, err)
		return
	}
	full := mayRead || mayConfigure
	if !full {
		// Who has no part in the email is told of the bot only where
		// they may read bots at all.
		may, err := s.allows(r, c, bot, org.ActionBotRead)
		if err != nil {
			writeError(w, err)
			return
		}
		if !may {
			writeError(w, agentemail.ErrNoBot)
			return
		}
	}
	parties := slices.Clone(set.Readers)
	if !set.Responsible.IsZero() {
		parties = append(parties, set.Responsible)
	}
	names, err := s.emailRecipients.PartyNames(r.Context(), c.org, parties)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.BotEmail{On: set.On}
	if !set.Responsible.IsZero() {
		responsible := emailParty(set.Responsible, names)
		out.Responsible = &responsible
	}
	if !full {
		writeJSON(w, http.StatusOK, out)
		return
	}
	available, domains, err := s.emailAvailable(r, c.org)
	if err != nil {
		writeError(w, err)
		return
	}
	value := apigen.EmailSendPolicy(set.Value)
	readers := make([]apigen.EmailParty, 0, len(set.Readers))
	for _, reader := range set.Readers {
		readers = append(readers, emailParty(reader, names))
	}
	out.Available, out.Value, out.Addresses, out.Readers = &available, &value, emailAddresses(set.Addresses), &readers
	out.MayRead, out.MayConfigure = &mayRead, &mayConfigure
	if out.SendingStopped, err = s.sendingStopped(r.Context(), c.org); err != nil {
		writeError(w, err)
		return
	}
	if mayConfigure {
		version := int(set.Version)
		out.Version, out.Domains = &version, &domains
	}
	writeJSON(w, http.StatusOK, out)
}

// SetBotEmail turns a bot's email on or off and sets who it is for. It
// takes a person's session alone.
func (s *Server) SetBotEmail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug) {
	o, bot := orgGRN(orgSlug), registration.NewBotGRN(orgGRN(orgSlug), slug)
	u, c, err := s.emailMember(r, o)
	if err == nil {
		err = s.authorizeOn(r, o, bot, u, org.ActionBotConfigure)
	}
	if err == nil && s.emailDomains == nil {
		err = agentemail.ErrUnconfigured
	}
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotEmailSettings
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	request, err := emailRequest(body)
	if err != nil {
		writeError(w, err)
		return
	}
	set, err := s.emailRecipients.Configure(r.Context(), o, bot, request)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeBotEmail(w, r, u, c, bot, set)
}

// emailRequest reads what a request asks for.
func emailRequest(body apigen.BotEmailSettings) (agentemail.Request, error) {
	out := agentemail.Request{On: body.On, Value: agentemail.Policy(body.Value), Version: int64(body.Version)}
	if body.Address != nil {
		domain, err := uuid.Parse(body.Address.Domain)
		if err != nil {
			return out, agentemail.ErrNotFound
		}
		out.Address = &agentemail.Choice{Name: body.Address.Name, Domain: domain}
	}
	if body.Responsible != nil {
		person, err := grn.Parse(*body.Responsible)
		if err != nil {
			return out, agentemail.ErrResponsible
		}
		out.Responsible = person
	}
	if body.Readers != nil {
		for _, one := range *body.Readers {
			reader, err := grn.Parse(one)
			if err != nil {
				return out, agentemail.ErrReader
			}
			out.Readers = append(out.Readers, reader)
		}
	}
	return out, nil
}

// NameBotEmailResponsible names who answers for email nobody answers for.
func (s *Server) NameBotEmailResponsible(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug) {
	o, err := s.emailAdministrator(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	u, c, err := s.emailMember(r, o)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotEmailResponsible
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	person, err := grn.Parse(body.Responsible)
	if err != nil {
		writeError(w, agentemail.ErrResponsible)
		return
	}
	bot := registration.NewBotGRN(o, slug)
	set, err := s.emailRecipients.Name(r.Context(), o, bot, person)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeBotEmail(w, r, u, c, bot, set)
}

// ListUnownedEmail lists the bots whose email nobody answers for, with no
// word of the email itself.
func (s *Server) ListUnownedEmail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListUnownedEmailParams) {
	o, err := s.emailAdministrator(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	page, err := listfilter.ParsePage(params.PageSize, params.PageToken, unownedEmailPage)
	if err != nil {
		writeError(w, err)
		return
	}
	bots, err := s.emailRecipients.Unowned(r.Context(), o, page.After.ID, page.Size+1)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.UnownedEmailPage{Bots: []apigen.UnownedEmail{}}
	if len(bots) > page.Size {
		bots = bots[:page.Size]
		next := listfilter.Cursor{ID: bots[len(bots)-1].Bot.String()}.Token()
		out.NextPageToken = &next
	}
	named := make([]grn.GRN, len(bots))
	for i, b := range bots {
		named[i] = b.Bot
	}
	names, err := s.emailRecipients.PartyNames(r.Context(), o, named)
	if err != nil {
		writeError(w, err)
		return
	}
	for _, b := range bots {
		out.Bots = append(out.Bots, apigen.UnownedEmail{Bot: emailParty(b.Bot, names), Addresses: emailAddresses(b.Addresses)})
	}
	writeJSON(w, http.StatusOK, out)
}

func emailAddresses(addresses []agentemail.Address) *[]apigen.EmailAddress {
	out := make([]apigen.EmailAddress, 0, len(addresses))
	for _, a := range addresses {
		kind := apigen.EmailAddressKind(a.Kind)
		out = append(out, apigen.EmailAddress{Id: uuid.UUID(a.ID).String(), Address: a.Address, Kind: &kind})
	}
	return &out
}
