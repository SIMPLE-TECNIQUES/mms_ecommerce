package httpapi

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/mail"
	"os"
	"strings"

	"mms-backend-api/internal/store"
)

// Admin access model
//
//   - ADMIN_TOKEN (optional): a shared secret for explicit loopback-only local development.
//   - Role-based access: staff send "Authorization: Bearer <session token>" from /api/auth/login.
//     Only sessions created by a verified Google login count, because local login does not prove
//     email ownership. The user's role (users.role) decides what they may do.
//   - ADMIN_EMAILS / STAFF_EMAILS (comma separated): verified Google logins for these addresses
//     are promoted to admin / staff. Admins can change roles later via /api/admin/users.

const (
	roleAdmin = "admin"
	roleStaff = "staff"
)

var (
	adminOnlyRoles = []string{roleAdmin}
	staffRoles     = []string{roleAdmin, roleStaff}
)

func appMode() string {
	mode := strings.TrimSpace(os.Getenv("APP_ENV"))
	if mode == "" {
		return "production"
	}
	return mode
}

func isLoopbackAddress(address string) bool {
	host, _, err := net.SplitHostPort(address)
	return err == nil && net.ParseIP(host).IsLoopback()
}

// ValidateAdminConfig checks the startup settings before the API opens a listener.
func ValidateAdminConfig(address string) error {
	switch appMode() {
	case "local":
		if !isLoopbackAddress(address) {
			return errors.New("APP_ENV=local requires HTTP_ADDR on a loopback IP such as 127.0.0.1")
		}
	case "production":
		if strings.TrimSpace(os.Getenv("ADMIN_TOKEN")) != "" {
			return errors.New("ADMIN_TOKEN is only allowed with APP_ENV=local")
		}
		if strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID")) == "" {
			return errors.New("GOOGLE_CLIENT_ID is required in production")
		}
		if len(emailSet("ADMIN_EMAILS")) == 0 {
			return errors.New("ADMIN_EMAILS must contain at least one named administrator in production")
		}
	default:
		return errors.New("APP_ENV must be local or production")
	}
	for _, name := range []string{"ADMIN_EMAILS", "STAFF_EMAILS"} {
		for email := range emailSet(name) {
			parsed, err := mail.ParseAddress(email)
			if err != nil || parsed.Address != email {
				return fmt.Errorf("%s must contain comma-separated email addresses", name)
			}
		}
	}
	return nil
}

func localAdminToken() string {
	if appMode() != "local" || len(emailSet("ADMIN_EMAILS")) > 0 {
		return ""
	}
	return strings.TrimSpace(os.Getenv("ADMIN_TOKEN"))
}

func (s *Server) hasLocalAdminToken(r *http.Request) bool {
	token := s.localAdminToken
	return token != "" && isLoopbackAddress(r.RemoteAddr) &&
		subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Admin-Token")), []byte(token)) == 1
}

func emailSet(key string) map[string]bool {
	set := map[string]bool{}
	for _, part := range strings.Split(os.Getenv(key), ",") {
		email := strings.ToLower(strings.TrimSpace(part))
		if email != "" {
			set[email] = true
		}
	}
	return set
}

// roleForVerifiedEmail returns the role an email is promoted to on verified Google login.
func roleForVerifiedEmail(email string) string {
	email = strings.ToLower(strings.TrimSpace(email))
	if emailSet("ADMIN_EMAILS")[email] {
		return roleAdmin
	}
	if emailSet("STAFF_EMAILS")[email] {
		return roleStaff
	}
	return ""
}

func bearerToken(r *http.Request) string {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(header) > 7 && strings.EqualFold(header[:7], "bearer ") {
		return strings.TrimSpace(header[7:])
	}
	return ""
}

// With named local owners, stale database grants cannot bypass the launcher list.
// Keep /auth/me and API permissions consistent without modifying stored roles.
func sessionRole(session store.SessionUser) string {
	role := session.User.Role
	if appMode() == "local" && len(emailSet("ADMIN_EMAILS")) > 0 && (role == roleAdmin || role == roleStaff) {
		if roleForVerifiedEmail(session.User.Email) != role || session.SessionProvider != "google" {
			return "customer"
		}
	}
	return role
}

// requireRole allows a verified Google session with the required role or the local development token.
func (s *Server) requireRole(allowed []string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.hasLocalAdminToken(r) {
			next(w, r)
			return
		}

		bearer := bearerToken(r)
		if bearer == "" {
			writeError(w, http.StatusUnauthorized, "admin sign-in is required")
			return
		}

		session, err := s.store.SessionUser(r.Context(), bearer)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeError(w, http.StatusUnauthorized, "session is invalid or expired; please sign in again")
				return
			}
			writeError(w, http.StatusInternalServerError, "could not check session")
			return
		}
		if session.SessionProvider != "google" {
			writeError(w, http.StatusForbidden, "staff access requires signing in with Google")
			return
		}
		for _, role := range allowed {
			if sessionRole(session) == role {
				next(w, r)
				return
			}
		}

		writeError(w, http.StatusForbidden, "your account does not have permission for this admin action")
	}
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	bearer := bearerToken(r)
	if bearer == "" {
		writeError(w, http.StatusUnauthorized, "sign-in is required")
		return
	}

	session, err := s.store.SessionUser(r.Context(), bearer)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusUnauthorized, "session is invalid or expired; please sign in again")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not check session")
		return
	}

	session.User.Role = sessionRole(session)
	writeJSON(w, http.StatusOK, map[string]any{
		"user":            session.User,
		"sessionProvider": session.SessionProvider,
	})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if bearer := bearerToken(r); bearer != "" {
		if err := s.store.DeleteSession(r.Context(), bearer); err != nil {
			writeError(w, http.StatusInternalServerError, "could not sign out")
			return
		}
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) users(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.Users(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load users")
		return
	}

	writeJSON(w, http.StatusOK, users)
}

func (s *Server) updateUserRole(w http.ResponseWriter, r *http.Request) {
	id, ok := readPathID(w, r)
	if !ok {
		return
	}

	var input store.RoleInput
	if !decodeJSON(w, r, &input, "invalid role json") {
		return
	}
	role := strings.TrimSpace(input.Role)
	if !store.ValidUserRole(role) {
		writeError(w, http.StatusBadRequest, "role must be one of: "+strings.Join(store.UserRoles, ", "))
		return
	}

	user, err := s.store.UpdateUserRole(r.Context(), id, role)
	if err != nil {
		writeStoreError(w, err, "could not update user role")
		return
	}

	writeJSON(w, http.StatusOK, user)
}
