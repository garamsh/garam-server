package api_test

import (
	"context"
	"slices"
	"strings"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam/lib/grn"
)

// The registration half of fakeAppStore, answering as the Postgres
// store does.

func (s *fakeAppStore) CreateApp(_ context.Context, a *app.App) (*app.App, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.slugs[a.Slug] {
		return nil, app.ErrSlugTaken
	}
	for _, other := range s.apps {
		if other.Slug == a.Slug {
			return nil, app.ErrSlugTaken
		}
	}
	stored := *a
	s.apps[a.GRN.String()] = &stored
	s.slugs[a.Slug] = true
	answered := stored
	return &answered, nil
}

func (s *fakeAppStore) ChangeApp(_ context.Context, g grn.GRN, force bool, change func(*app.App) error) (*app.App, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	held, ok := s.apps[g.String()]
	if !ok {
		return nil, app.ErrAppNotFound
	}
	changed := *held
	if err := change(&changed); err != nil {
		return nil, err
	}
	if !force && held.Visibility == app.VisibilityPublic && changed.Visibility == app.VisibilityPrivate {
		for _, i := range s.installations {
			if i.App == g && i.Organization.Identifier != g.Organization {
				return nil, app.ErrInstalledElsewhere
			}
		}
	}
	s.apps[g.String()] = &changed
	answered := changed
	return &answered, nil
}

func (s *fakeAppStore) DeleteApp(_ context.Context, g grn.GRN) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.apps[g.String()]
	if !ok {
		return app.ErrAppNotFound
	}
	s.slugs[a.Slug] = true
	delete(s.apps, g.String())
	delete(s.keys, g.String())
	return nil
}

func (s *fakeAppStore) ListAppInstallations(_ context.Context, g grn.GRN) ([]*app.Installation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*app.Installation
	for _, i := range s.installations {
		if i.App == g {
			answered := *i
			out = append(out, &answered)
		}
	}
	slices.SortFunc(out, func(a, b *app.Installation) int { return strings.Compare(a.GRN.String(), b.GRN.String()) })
	return out, nil
}

func (s *fakeAppStore) SetAcceptedActions(_ context.Context, g grn.GRN, actions []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, ok := s.installations[g.String()]
	if !ok {
		return app.ErrInstallationNotFound
	}
	i.AcceptedActions = slices.Clone(actions)
	return nil
}

func (s *fakeAppStore) AddAppKey(_ context.Context, g grn.GRN, key app.PublicKey) (app.AppKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	held := s.keys[g.String()]
	for _, k := range held {
		if k.KID == key.KID() {
			return app.AppKey{}, app.ErrAppKeyHeld
		}
	}
	if len(held) >= app.MaxAppKeys {
		return app.AppKey{}, app.ErrTooManyAppKeys
	}
	added := app.AppKey{KID: key.KID()}
	s.keys[g.String()] = append(held, added)
	return added, nil
}

func (s *fakeAppStore) ListAppKeys(_ context.Context, g grn.GRN) ([]app.AppKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.keys[g.String()]), nil
}

func (s *fakeAppStore) DeleteAppKey(_ context.Context, g grn.GRN, kid string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	held := s.keys[g.String()]
	n := slices.IndexFunc(held, func(k app.AppKey) bool { return k.KID == kid })
	if n < 0 {
		return app.ErrAppKeyNotFound
	}
	s.keys[g.String()] = slices.Delete(held, n, n+1)
	return nil
}

// reown moves an app and its installations under another owner.
func (s *fakeAppStore) reown(from grn.GRN, a *app.App) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.apps, from.String())
	s.apps[a.GRN.String()] = a
	for _, i := range s.installations {
		if i.App == from {
			i.App = a.GRN
		}
	}
}
