package db

import (
	"net/http"
	"strings"

	"heliosian/internal/auth"
)

func (m *Model) photosMember(viewer string) bool {
	person, ok := m.Table("PERSON").Get(viewer)
	return ok && person["source"] != "guest" && m.effectivelyIn(m.App("photos")["visible_to"], viewer)
}

func RequirePhotos(s *Store, tokens auth.Tokens, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !auth.Public(r) && !strings.HasPrefix(r.URL.Path, "/auth/") && r.URL.Path != auth.OptInPath {
			m := s.Model()
			env, _, ok := caller(w, r, m, tokens)
			if !ok {
				return
			}
			if !m.photosMember(env.Viewer) {
				w.Header().Set("Cache-Control", "private, no-store")
				http.Error(w, "Helios Photos isn’t available to this account.", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
