package api

import (
	"context"
	"net/http"
	"strconv"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// CredentialAudit reads the machine credential events the machine
// listener recorded (ADR-0114). internal/audit/postgres's
// CredentialStore implements it. The browser-facing listener issues no
// machine credential, so it records none (ADR-0117).
type CredentialAudit interface {
	ListCredentials(ctx context.Context, subject grn.GRN, f listfilter.Filter) ([]audit.RecordedCredential, error)
}

// WithCredentialAudit has the server answer listCredentialEvents from
// a, and answers the server. A server without one answers that read
// unavailable.
func (s *Server) WithCredentialAudit(a CredentialAudit) *Server {
	s.credentialAudit = a
	return s
}

// ListCredentialEvents answers the credential events recorded for one
// operator, bot or supervisor of the org, newest first. It is
// authorized on the subject's own read (ADR-0114).
func (s *Server) ListCredentialEvents(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListCredentialEventsParams) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	subject, err := grn.Parse(params.Subject)
	if err != nil {
		writeError(w, errorx.Wrap(err, "subject", errorx.KindInvalidArgument))
		return
	}
	if subject.Organization != orgSlug {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "subject is not of this organization"))
		return
	}
	if err := s.authorizeSubjectRead(r, orgSlug, subject, u); err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, listfilter.MaxPageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.credentialAudit == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "credential events are not recorded by this server"))
		return
	}
	events, err := s.credentialAudit.ListCredentials(r.Context(), subject, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	events, next := listfilter.Cut(events, p, func(e audit.RecordedCredential) listfilter.Cursor {
		return listfilter.At(e.RecordedAt, strconv.FormatInt(e.ID, 10))
	})
	out := apigen.CredentialEventPage{Events: make([]apigen.CredentialEvent, 0, len(events)), NextPageToken: next}
	for _, e := range events {
		out.Events = append(out.Events, credentialEventToAPI(e))
	}
	writeJSON(w, http.StatusOK, out)
}

// supervisorServiceType is the GRN service type of the supervisor a
// standalone host ran its bot under. garam keeps none now, but the
// credential events recorded for one stay readable (garam ADR-0337
// decision 4).
const supervisorServiceType = "supervisor"

// authorizeSubjectRead is the read each kind of subject already has:
// an operator's on the org, a bot's on the bot, and a
// supervisor's, which holds a bot, on the org.
func (s *Server) authorizeSubjectRead(r *http.Request, orgSlug string, subject grn.GRN, u *user.User) error {
	switch subject.ServiceType {
	case operator.ServiceType:
		return s.authorize(r, orgGRN(orgSlug), u, org.ActionOperatorRead)
	case bot.ServiceType:
		return s.authorizeOn(r, orgGRN(orgSlug), subject, u, org.ActionBotRead)
	case supervisorServiceType:
		return s.authorize(r, orgGRN(orgSlug), u, org.ActionBotRead)
	}
	return errorx.New(errorx.KindInvalidArgument, "subject is an operator, a bot or a supervisor")
}

func credentialEventToAPI(e audit.RecordedCredential) apigen.CredentialEvent {
	out := apigen.CredentialEvent{
		SubjectGrn: e.Subject().String(),
		Credential: apigen.CredentialEventCredential(e.Kind()),
		Action:     apigen.CredentialEventAction(e.Action()),
		Outcome:    apigen.CredentialEventOutcome(e.Outcome()),
		Replay:     e.Replay(),
		RecordedAt: e.RecordedAt.UTC(),
	}
	if reason, ok := e.Reason(); ok {
		out.RefusalKind = &reason
	}
	if serial := e.Serial(); serial != "" {
		out.Serial = &serial
	}
	v := e.Validity()
	if !v.NotBefore.IsZero() {
		at := v.NotBefore.UTC()
		out.NotBefore = &at
	}
	if !v.NotAfter.IsZero() {
		at := v.NotAfter.UTC()
		out.NotAfter = &at
	}
	return out
}
