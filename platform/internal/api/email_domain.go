package api

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// emailDomainPage is the most domains one page of the list holds.
const emailDomainPage = 100

// lookWait is how long a domain waits between two looks a person asks
// for (garam's ADR-0482 decision 3).
const lookWait = time.Minute

// WithAgentEmail gives the server bots' email (ADR-0476): recipients
// keeps who has which address, and domains connects domains at the mail
// service, nil where the deployment has none.
func (s *Server) WithAgentEmail(recipients *agentemail.Recipients, domains *agentemail.Service) *Server {
	s.emailRecipients, s.emailDomains = recipients, domains
	return s
}

// emailAdministrator authorizes a person's session to manage the
// organization's email.
func (s *Server) emailAdministrator(r *http.Request, orgSlug apigen.Org) (grn.GRN, error) {
	u, err := s.currentUser(r)
	if err != nil {
		return grn.GRN{}, err
	}
	o := orgGRN(orgSlug)
	if err := s.authorize(r, o, u, org.ActionEmailDomainManage); err != nil {
		return grn.GRN{}, err
	}
	if s.emailRecipients == nil {
		return grn.GRN{}, agentemail.ErrUnconfigured
	}
	return o, nil
}

// emailDomainOf authorizes as emailAdministrator does and reads the
// domain the path names.
func (s *Server) emailDomainOf(r *http.Request, orgSlug apigen.Org, id apigen.EmailDomainId) (agentemail.Domain, error) {
	o, err := s.emailAdministrator(r, orgSlug)
	if err != nil {
		return agentemail.Domain{}, err
	}
	if s.emailDomains == nil {
		return agentemail.Domain{}, agentemail.ErrUnconfigured
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return agentemail.Domain{}, agentemail.ErrNotFound
	}
	return s.emailDomains.Get(r.Context(), o, parsed)
}

// ListEmailDomains lists an organization's domains, the newest first. An
// empty page says none was connected, never that there is no mail service.
func (s *Server) ListEmailDomains(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListEmailDomainsParams) {
	o, err := s.emailAdministrator(r, orgSlug)
	if err == nil && s.emailDomains == nil {
		err = agentemail.ErrUnconfigured
	}
	if err != nil {
		writeError(w, err)
		return
	}
	page, err := listfilter.ParsePage(params.PageSize, params.PageToken, emailDomainPage)
	if err != nil {
		writeError(w, err)
		return
	}
	var after uuid.UUID
	if page.After.ID != "" {
		if after, err = uuid.Parse(page.After.ID); err != nil {
			writeError(w, listfilter.ErrToken)
			return
		}
	}
	// One more than the page says whether another follows.
	domains, err := s.emailDomains.List(r.Context(), o, after, page.Size+1)
	if errors.Is(err, agentemail.ErrNotFound) {
		err = listfilter.ErrToken
	}
	if err != nil {
		writeError(w, err)
		return
	}
	stopped, err := s.sendingStopped(r.Context(), o)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.EmailDomainPage{Domains: []apigen.EmailDomain{}, SendingStopped: stopped}
	if len(domains) > page.Size {
		domains = domains[:page.Size]
		next := listfilter.Cursor{ID: domains[len(domains)-1].ID.String()}.Token()
		out.NextPageToken = &next
	}
	for _, d := range domains {
		out.Domains = append(out.Domains, emailDomainToAPI(d))
	}
	writeJSON(w, http.StatusOK, out)
}

// ConnectEmailDomain starts the connecting of a domain.
func (s *Server) ConnectEmailDomain(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	o, err := s.emailAdministrator(r, orgSlug)
	var by *user.User
	if err == nil {
		by, err = s.currentUser(r)
	}
	if err == nil && s.emailDomains == nil {
		err = agentemail.ErrUnconfigured
	}
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.EmailDomainRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	d, err := s.emailDomains.Connect(r.Context(), o, by.GRN, body.Name, body.Receives)
	if err != nil {
		writeError(w, err)
		return
	}
	s.recordChange(r, o.String(), "organization", d.Name)
	writeJSON(w, http.StatusCreated, emailDomainToAPI(d))
}

// GetEmailDomain reads a domain, with the bots that have an address on
// it.
func (s *Server) GetEmailDomain(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.EmailDomainId) {
	d, err := s.emailDomainOf(r, orgSlug, id)
	if err != nil {
		writeError(w, err)
		return
	}
	bots, err := s.emailDomains.BotsOn(r.Context(), d.Org, d.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	names, err := s.emailRecipients.PartyNames(r.Context(), d.Org, bots)
	if err != nil {
		writeError(w, err)
		return
	}
	out := emailDomainToAPI(d)
	count := len(bots)
	out.BotCount = &count
	parties := make([]apigen.EmailParty, 0, min(count, 100))
	for _, bot := range bots[:min(count, 100)] {
		parties = append(parties, emailParty(bot, names))
	}
	out.Bots = &parties
	writeJSON(w, http.StatusOK, out)
}

// RemoveEmailDomain disconnects a domain.
func (s *Server) RemoveEmailDomain(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.EmailDomainId) {
	d, err := s.emailDomainOf(r, orgSlug, id)
	if err != nil {
		writeError(w, err)
		return
	}
	if d.State != agentemail.StateEnded {
		if err := s.emailDomains.Disconnect(r.Context(), d.Org, d.ID); err != nil {
			writeError(w, err)
			return
		}
		s.recordChange(r, d.Org.String(), "organization", d.Name)
	}
	w.WriteHeader(http.StatusNoContent)
}

// CheckEmailDomain looks at a domain's records now.
func (s *Server) CheckEmailDomain(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.EmailDomainId) {
	d, err := s.emailDomainOf(r, orgSlug, id)
	if err != nil {
		writeError(w, err)
		return
	}
	looked, err := s.emailDomains.Press(r.Context(), d.Org, d.ID)
	if errors.Is(err, agentemail.ErrLookedRecently) {
		wait := lookWait - time.Since(d.PressedAt)
		w.Header().Set("Retry-After", strconv.Itoa(min(int(lookWait.Seconds()), max(1, int(math.Ceil(wait.Seconds()))))))
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, emailDomainToAPI(looked))
}

// emailDomainToAPI is a domain with its records.
func emailDomainToAPI(d agentemail.Domain) apigen.EmailDomain {
	out := apigen.EmailDomain{Id: d.ID.String(), Name: d.Name, State: apigen.EmailDomainState(d.State), Receives: &d.Receives}
	records := []apigen.EmailRecord{}
	add := func(purpose apigen.EmailRecordPurpose, list ...agentemail.Record) {
		for _, record := range list {
			one := apigen.EmailRecord{Type: record.Type, Name: record.Name, Value: record.Value, Purpose: &purpose}
			if record.Priority != 0 {
				one.Priority = &record.Priority
			}
			if d.Found != nil {
				if found, seen := d.Found.Look(record); found != "" {
					how := apigen.EmailRecordFound(found)
					one.Found = &how
					if len(seen) > 0 {
						one.Seen = &seen
					}
				}
			}
			records = append(records, one)
		}
	}
	add(apigen.EmailRecordProof, d.ProofRecord())
	add(apigen.EmailRecordSigning, d.Records.Signing...)
	add(apigen.EmailRecordReceiving, d.Records.Receiving...)
	out.Records = &records
	if !d.LookedAt.IsZero() {
		out.LookedAt = &d.LookedAt
	}
	if n := len(d.Changes); n > 0 {
		out.ChangedAt = &d.Changes[n-1].At
	}
	if ends := d.EndsAt(); !ends.IsZero() {
		out.EndsAt = &ends
	}
	if d.Held() {
		held := apigen.EmailDomainOtherValue
		out.BlockedBy = &held
	}
	return out
}

// emailParty is a person, a team or a bot, named where a name is known.
func emailParty(g grn.GRN, names map[grn.GRN]string) apigen.EmailParty {
	out := apigen.EmailParty{Grn: g.String()}
	if name := names[g]; name != "" {
		out.Name = &name
	}
	return out
}
