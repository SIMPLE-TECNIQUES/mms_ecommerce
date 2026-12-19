package httpapi

import (
	"crypto/subtle"
	"encoding/xml"
	"errors"
	"net/http"
	"os"
	"strings"

	"mms-backend-api/internal/store"
)

// optionalSession returns the signed-in user behind a valid bearer token, or nil for guests.
// An invalid or expired token is treated as a guest so checkout never fails because of it.
func (s *Server) optionalSession(r *http.Request) *store.SessionUser {
	bearer := bearerToken(r)
	if bearer == "" {
		return nil
	}
	session, err := s.store.SessionUser(r.Context(), bearer)
	if err != nil {
		return nil
	}
	return &session
}

func sessionUserID(session *store.SessionUser) *int64 {
	if session == nil {
		return nil
	}
	id := session.User.ID
	return &id
}

// requireVerifiedCustomer returns the session for customer history endpoints. History is only
// shown to Google sign-ins: local name/email login does not prove the email belongs to the
// person, so it must not reveal orders placed under that email.
func (s *Server) requireVerifiedCustomer(w http.ResponseWriter, r *http.Request) (store.SessionUser, bool) {
	bearer := bearerToken(r)
	if bearer == "" {
		writeError(w, http.StatusUnauthorized, "sign in to see your orders and service requests")
		return store.SessionUser{}, false
	}
	session, err := s.store.SessionUser(r.Context(), bearer)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusUnauthorized, "session is invalid or expired; please sign in again")
			return store.SessionUser{}, false
		}
		writeError(w, http.StatusInternalServerError, "could not check session")
		return store.SessionUser{}, false
	}
	if session.SessionProvider != "google" {
		writeError(w, http.StatusForbidden, "order history needs Google sign-in so we know the email address is yours")
		return store.SessionUser{}, false
	}
	return session, true
}

func (s *Server) myOrders(w http.ResponseWriter, r *http.Request) {
	session, ok := s.requireVerifiedCustomer(w, r)
	if !ok {
		return
	}
	orders, err := s.store.CustomerOrders(r.Context(), session.User.ID, session.User.Email)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load your orders")
		return
	}
	writeJSON(w, http.StatusOK, orders)
}

func (s *Server) myServiceRequests(w http.ResponseWriter, r *http.Request) {
	session, ok := s.requireVerifiedCustomer(w, r)
	if !ok {
		return
	}
	requests, err := s.store.CustomerServiceRequests(r.Context(), session.User.ID, session.User.Email)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load your service requests")
		return
	}
	writeJSON(w, http.StatusOK, requests)
}

// cartSessionHeader carries the browser's private cart session id. Carts are only readable and
// changeable with the session id they were created with, so cart ids cannot be enumerated.
const cartSessionHeader = "X-Cart-Session"

// ownCart loads the cart and checks the caller's cart session. Foreign carts look not found.
func (s *Server) ownCart(w http.ResponseWriter, r *http.Request, cartID int64) (store.Cart, bool) {
	cart, err := s.store.Cart(r.Context(), cartID)
	if err != nil {
		writeStoreError(w, err, "could not load cart")
		return store.Cart{}, false
	}
	sent := strings.TrimSpace(r.Header.Get(cartSessionHeader))
	if sent == "" || cart.SessionID == "" ||
		subtle.ConstantTimeCompare([]byte(sent), []byte(cart.SessionID)) != 1 {
		writeError(w, http.StatusNotFound, "not found")
		return store.Cart{}, false
	}
	return cart, true
}

func (s *Server) product(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "product id is required")
		return
	}
	product, err := s.store.ProductByID(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "could not load product")
		return
	}
	writeJSON(w, http.StatusOK, product)
}

// siteOrigin is the public storefront origin used in sitemap URLs (PUBLIC_SITE_ORIGIN).
func siteOrigin() string {
	origin := strings.TrimRight(strings.TrimSpace(os.Getenv("PUBLIC_SITE_ORIGIN")), "/")
	if origin == "" {
		return "https://www.vijayelectronicsonline.com"
	}
	return origin
}

type sitemapURLSet struct {
	XMLName    xml.Name     `xml:"urlset"`
	Xmlns      string       `xml:"xmlns,attr"`
	XmlnsImage string       `xml:"xmlns:image,attr"`
	URLs       []sitemapURL `xml:"url"`
}

type sitemapURL struct {
	Loc        string         `xml:"loc"`
	ChangeFreq string         `xml:"changefreq,omitempty"`
	Priority   string         `xml:"priority,omitempty"`
	Images     []sitemapImage `xml:"image:image,omitempty"`
}

type sitemapImage struct {
	Loc string `xml:"image:loc"`
}

// productSitemap serves every active product page, with its photo, as an image sitemap.
// robots.txt lists it next to the static sitemap. Behind the nginx example it is reachable at
// https://<site>/api/sitemap-products.xml.
func (s *Server) productSitemap(w http.ResponseWriter, r *http.Request) {
	products, err := s.store.Products(r.Context(), "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not build sitemap")
		return
	}

	origin := siteOrigin()
	set := sitemapURLSet{
		Xmlns:      "http://www.sitemaps.org/schemas/sitemap/0.9",
		XmlnsImage: "http://www.google.com/schemas/sitemap-image/1.1",
		URLs:       make([]sitemapURL, 0, len(products)),
	}
	for _, product := range products {
		entry := sitemapURL{
			Loc:        origin + "/products/" + product.ID,
			ChangeFreq: "weekly",
			Priority:   "0.8",
		}
		if image := absoluteURL(origin, product.ImageURL); image != "" {
			entry.Images = []sitemapImage{{Loc: image}}
		}
		set.URLs = append(set.URLs, entry)
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(xml.Header))
	encoder := xml.NewEncoder(w)
	encoder.Indent("", "  ")
	_ = encoder.Encode(set)
}

func absoluteURL(origin, value string) string {
	value = strings.TrimSpace(value)
	switch {
	case value == "":
		return ""
	case strings.HasPrefix(value, "https://") || strings.HasPrefix(value, "http://"):
		return value
	case strings.HasPrefix(value, "/"):
		return origin + value
	default:
		return ""
	}
}

// validImageURL accepts an absolute http(s) URL or a site path such as /assets/products/x.jpg.
func validImageURL(value string) bool {
	if value == "" {
		return true
	}
	if strings.ContainsAny(value, " \"'<>") || len(value) > 1000 {
		return false
	}
	return strings.HasPrefix(value, "https://") || strings.HasPrefix(value, "http://") ||
		(strings.HasPrefix(value, "/") && !strings.HasPrefix(value, "//"))
}
