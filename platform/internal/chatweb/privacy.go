package chatweb

import (
	"net/http"
	"net/url"
)

// privacyPaths are the privacy policy's, in each language the page says.
var privacyPaths = []string{"/privacy", "/privacy/ko"}

// privacy sends a browser to the policy at path where the sign-in page is:
// the site that serves both. The chat's origin holds no copy of it.
func (s *server) privacy(path string) http.Handler {
	to := s.cfg.SignInURL.ResolveReference(&url.URL{Path: path}).String()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, to, http.StatusSeeOther)
	})
}
