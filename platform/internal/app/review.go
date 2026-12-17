package app

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ReasonMaxLength bounds a rejection's reason, in characters.
const ReasonMaxLength = 1000

// The sentinels of registration and review.
var (
	// ErrSlugTaken refuses a slug any app has held, a deleted one's
	// included.
	ErrSlugTaken = errorx.New(errorx.KindAlreadyExists, "the slug is taken")
	// ErrInstalledElsewhere refuses making private a public app another
	// organization holds an installation of.
	ErrInstalledElsewhere = errorx.New(errorx.KindFailedPrecondition,
		"another organization holds an installation of the app")
	// ErrNoSubmission refuses deciding a review where none is pending.
	ErrNoSubmission = errorx.New(errorx.KindNotFound, "the app has no pending review")
	// ErrSubmissionChanged refuses deciding a submission the owner has
	// since replaced.
	ErrSubmissionChanged = errorx.New(errorx.KindFailedPrecondition,
		"the pending review is another submission")
	// ErrPlatformApp refuses a command or a route changing an app the
	// platform registered, which only the deployment writes.
	ErrPlatformApp = errorx.New(errorx.KindPermissionDenied, "the platform's own app is not changed here")
)

// Submission is what waits for the platform's decision: the request
// publication, or a public app's change, asks for.
type Submission struct {
	Number             int
	RequestedActions   []string
	RequestsBotHosting bool
}

// Registration is what an organization says registering an app.
type Registration struct {
	Slug               string
	Name               string
	Description        string
	RequestedActions   []string
	RequestsBotHosting bool
	Instances          Instances
}

// Change is what an update says, each field nil where it says nothing.
type Change struct {
	Name               *string
	Description        *string
	Visibility         *Visibility
	RequestedActions   *[]string
	RequestsBotHosting *bool
	Instances          *Instances
}

// NewApp registers a private app of orgGRN. declared is as Requestable
// reads it. Every refusal is of the kind invalid argument.
func NewApp(orgGRN grn.GRN, r Registration, declared []grn.ActionInfo) (*App, error) {
	g, err := AppGRN(orgGRN.Identifier, r.Slug)
	if err != nil {
		return nil, err
	}
	if !isSlug(r.Slug) {
		return nil, errorx.New(errorx.KindInvalidArgument,
			"a slug is 3 to 39 lowercase letters, digits and '-'")
	}
	if r.Slug == platformSlug || strings.HasPrefix(r.Slug, platformSlug+"-") {
		return nil, errorx.New(errorx.KindInvalidArgument,
			"the slug 'garam' and slugs starting 'garam-' are the platform's")
	}
	a := &App{GRN: g, Slug: r.Slug, Visibility: VisibilityPrivate, Delivery: DeliveryPull}
	bot := r.RequestsBotHosting
	actions := r.RequestedActions
	instances := r.Instances
	err = a.Apply(Change{Name: &r.Name, Description: &r.Description, RequestedActions: &actions,
		RequestsBotHosting: &bot, Instances: &instances}, declared)
	if err != nil {
		return nil, err
	}
	return a, nil
}

// platformSlug heads the slugs no organization registers, so a
// platform app seeded later finds its own free.
const platformSlug = "garam"

func isSlug(s string) bool {
	if len(s) < 3 || len(s) > 39 {
		return false
	}
	return strings.IndexFunc(s, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-'
	}) < 0
}

// Apply changes the app as its owner asks (ADR-0192 decision 3). The
// name, description and instance setting take effect at once. A public
// app's dropped actions and bot-hosting request leave its approved
// request at once (ADR-0192 decision 4) and what it adds is held as a
// pending submission; a private app's take effect, and asking for
// public holds them as one. It reports no refusal for another
// organization's installations, which the store holds.
func (a *App) Apply(c Change, declared []grn.ActionInfo) error {
	if err := a.applyDetails(c); err != nil {
		return err
	}
	actions, bot := a.RequestedActions, a.RequestsBotHosting
	if a.Review != nil {
		actions, bot = a.Review.RequestedActions, a.Review.RequestsBotHosting
	}
	if c.RequestedActions != nil {
		parsed, err := requestedActions(*c.RequestedActions, declared)
		if err != nil {
			return err
		}
		actions = parsed
	}
	if c.RequestsBotHosting != nil {
		bot = *c.RequestsBotHosting
	}
	want := a.Visibility
	if a.Review != nil {
		want = VisibilityPublic
	}
	if c.Visibility != nil {
		if *c.Visibility != VisibilityPrivate && *c.Visibility != VisibilityPublic {
			return errorx.New(errorx.KindInvalidArgument, "visibility is private or public")
		}
		want = *c.Visibility
	}
	switch {
	case want == VisibilityPrivate:
		a.Visibility, a.RequestedActions, a.RequestsBotHosting, a.Review = want, actions, bot, nil
	case a.Visibility == VisibilityPublic:
		kept := []string{}
		for _, action := range a.RequestedActions {
			if slices.Contains(actions, action) {
				kept = append(kept, action)
			}
		}
		a.RequestedActions, a.RequestsBotHosting = kept, a.RequestsBotHosting && bot
		if sameSet(actions, a.RequestedActions) && bot == a.RequestsBotHosting {
			a.Review = nil
			return nil
		}
		a.submit(actions, bot)
	default:
		// Pending publication: the record is what its own organization
		// installs, and the submission is the same request.
		a.RequestedActions, a.RequestsBotHosting = actions, bot
		a.submit(actions, bot)
	}
	return nil
}

func (a *App) submit(actions []string, bot bool) {
	if r := a.Review; r != nil && sameSet(r.RequestedActions, actions) && r.RequestsBotHosting == bot {
		return
	}
	a.ReviewNumber++
	a.Review = &Submission{Number: a.ReviewNumber, RequestedActions: slices.Clone(actions), RequestsBotHosting: bot}
	a.RejectionReason = ""
}

func (a *App) applyDetails(c Change) error {
	if c.Name != nil {
		n := strings.TrimSpace(*c.Name)
		if !isStorableText(n) || n == "" || utf8.RuneCountInString(n) > NameMaxLength {
			return errorx.New(errorx.KindInvalidArgument, "an app's name is 1 to 100 characters of text")
		}
		a.Name = n
	}
	if c.Description != nil {
		d := strings.TrimSpace(*c.Description)
		if !isStorableText(d) || utf8.RuneCountInString(d) > DescriptionMaxLength {
			return errorx.New(errorx.KindInvalidArgument, "an app's description is at most 1000 characters of text")
		}
		a.Description = d
	}
	if c.Instances != nil {
		switch *c.Instances {
		case InstancesNone, InstancesOne, InstancesMany:
			a.Instances = *c.Instances
		default:
			return errorx.New(errorx.KindInvalidArgument, "instances is none, one or many")
		}
	}
	return nil
}

// requestedActions answers the actions sorted and without repeats, each
// requestable: a group or a wildcard is declared by no manifest.
func requestedActions(actions []string, declared []grn.ActionInfo) ([]string, error) {
	out := slices.Clone(actions)
	slices.Sort(out)
	out = slices.Compact(out)
	for _, action := range out {
		if err := Requestable(action, declared); err != nil {
			return nil, errorx.Wrap(err, "requested actions", errorx.KindInvalidArgument)
		}
	}
	if out == nil {
		out = []string{}
	}
	return out, nil
}

func sameSet(a, b []string) bool {
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

// Approve makes submission number the app's approved request and the
// app public. Approving the submission already approved changes
// nothing, so a command that failed part way is run again.
func (a *App) Approve(number int) error {
	if a.Review == nil {
		if number > 0 && number == a.ApprovedNumber {
			return nil
		}
		return ErrNoSubmission
	}
	if a.Review.Number != number {
		return ErrSubmissionChanged
	}
	a.Visibility = VisibilityPublic
	a.RequestedActions, a.RequestsBotHosting = a.Review.RequestedActions, a.Review.RequestsBotHosting
	a.ApprovedNumber, a.Review, a.RejectionReason = number, nil, ""
	return nil
}

// Reject drops submission number and records reason where the owner
// reads it. The visibility and the approved request stand.
func (a *App) Reject(number int, reason string) error {
	reason = strings.TrimSpace(reason)
	if !isStorableText(reason) || reason == "" || utf8.RuneCountInString(reason) > ReasonMaxLength {
		return errorx.New(errorx.KindInvalidArgument, "a reason is 1 to 1000 characters of text")
	}
	if a.Review == nil {
		return ErrNoSubmission
	}
	if a.Review.Number != number {
		return ErrSubmissionChanged
	}
	a.Review, a.RejectionReason = nil, reason
	return nil
}

// Retire stops every organization, its owner's included, installing
// the app, which its deletion does before it uninstalls it.
func (a *App) Retire() error {
	a.Retiring = true
	return nil
}

// Unpublish makes the app private and drops its pending submission.
func (a *App) Unpublish() {
	a.Visibility, a.Review = VisibilityPrivate, nil
}
