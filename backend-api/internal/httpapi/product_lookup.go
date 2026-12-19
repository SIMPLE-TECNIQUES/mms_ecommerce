package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"mms-backend-api/internal/store"
)

type icecatProduct struct {
	GeneralInfo struct {
		IcecatID      int64 `json:"IcecatId"`
		Title         string
		Brand         string
		BrandPartCode string
		GTIN          []string
		Category      struct{ Name struct{ Value string } }
		Description   struct{ LongProductName string }
	}
	Image          struct{ Pic500x500, HighPic, LowPic string }
	FeaturesGroups []struct {
		Features []struct {
			PresentationValue string
			Feature           struct{ Name struct{ Value string } }
		}
	}
}

func (s *Server) lookupProduct(w http.ResponseWriter, r *http.Request) {
	input := r.URL.Query()
	gtin, brand, partCode := strings.TrimSpace(input.Get("gtin")), strings.TrimSpace(input.Get("brand")), strings.TrimSpace(input.Get("partCode"))
	query := url.Values{"lang": {"EN"}}
	switch {
	case gtin != "" && brand == "" && partCode == "" && validGTIN(gtin):
		query.Set("GTIN", gtin)
	case gtin == "" && brand != "" && len(brand) <= 100 && partCode != "" && len(partCode) <= 100:
		query.Set("Brand", brand)
		query.Set("ProductCode", partCode)
	default:
		writeError(w, http.StatusBadRequest, "enter a valid UPC/EAN/GTIN barcode or the brand and exact part number")
		return
	}

	endpoint := s.icecatEndpoint
	token := strings.TrimSpace(os.Getenv("ICECAT_API_TOKEN"))
	if token == "" {
		username := strings.TrimSpace(os.Getenv("ICECAT_USERNAME"))
		if username == "" {
			username = "openicecat-live"
		}
		query.Set("shopname", username)
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, endpoint+"?"+query.Encode(), nil)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not start the catalog lookup")
		return
	}
	if token != "" {
		req.Header.Set("api-token", token)
		if contentToken := strings.TrimSpace(os.Getenv("ICECAT_CONTENT_TOKEN")); contentToken != "" {
			req.Header.Set("content-token", contentToken)
		}
	}
	response, err := productLookupClient.Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Icecat could not be reached; try again")
		return
	}
	defer response.Body.Close()
	var result struct {
		Msg        string
		StatusCode int
		Data       icecatProduct
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&result); err != nil {
		writeError(w, http.StatusBadGateway, "Icecat returned an unreadable response; try again")
		return
	}
	switch result.StatusCode {
	case 8, 16, 17:
		writeError(w, http.StatusNotFound, "Icecat has no matching datasheet. Check the exact part number or try the barcode")
		return
	case 9, 12, 14, 15:
		writeError(w, http.StatusForbidden, "this product's datasheet is outside your Icecat access; try a supplier datasheet or enter details manually")
		return
	}
	if response.StatusCode != http.StatusOK || !strings.EqualFold(result.Msg, "OK") {
		writeError(w, http.StatusBadGateway, "Icecat declined the lookup; check the catalog configuration and try again")
		return
	}
	info := result.Data.GeneralInfo
	verified := false
	if gtin != "" {
		verified = slices.ContainsFunc(info.GTIN, func(value string) bool {
			return strings.TrimLeft(value, "0") == strings.TrimLeft(gtin, "0")
		})
	} else {
		verified = strings.EqualFold(info.Brand, brand) && strings.EqualFold(info.BrandPartCode, partCode)
	}
	if !verified || info.IcecatID <= 0 || strings.TrimSpace(info.Title) == "" {
		writeError(w, http.StatusNotFound, "Icecat did not return an exact match for this identifier")
		return
	}
	writeJSON(w, http.StatusOK, result.Data.draft())
}

var productLookupClient = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}}

func validGTIN(value string) bool {
	switch len(value) {
	case 8, 12, 13, 14:
	default:
		return false
	}
	sum := 0
	for i := len(value) - 1; i >= 0; i-- {
		digit, err := strconv.Atoi(value[i : i+1])
		if err != nil || digit < 0 || digit > 9 {
			return false
		}
		if (len(value)-1-i)%2 == 1 {
			digit *= 3
		}
		sum += digit
	}
	return sum > 0 && sum%10 == 0
}

type catalogDraft struct {
	Catalog     store.ProductCatalog `json:"catalog"`
	Name        string               `json:"name"`
	UseCase     string               `json:"useCase"`
	Description string               `json:"description"`
	ImageURL    string               `json:"imageUrl"`
	Specs       []string             `json:"specs"`
}

func (product icecatProduct) draft() catalogDraft {
	info := product.GeneralInfo
	draft := catalogDraft{
		Catalog: store.ProductCatalog{IcecatID: info.IcecatID, Brand: info.Brand, PartCode: info.BrandPartCode, GTINs: append([]string{}, info.GTIN...)},
		Name:    strings.TrimSpace(info.Title), UseCase: strings.TrimSpace(info.Category.Name.Value),
		Description: strings.TrimSpace(info.Description.LongProductName), Specs: []string{},
	}
	if draft.Description == "" {
		draft.Description = draft.Name
	}
	if draft.UseCase == "" {
		draft.UseCase = info.Brand
	}
	for _, image := range []string{product.Image.Pic500x500, product.Image.HighPic, product.Image.LowPic} {
		parsed, err := url.Parse(image)
		if err == nil && parsed.Scheme == "https" && parsed.Hostname() == "images.icecat.biz" && parsed.User == nil && validImageURL(image) {
			draft.ImageURL = image
			break
		}
	}
	seen := make(map[string]bool)
	for _, group := range product.FeaturesGroups {
		for _, feature := range group.Features {
			name, value := strings.TrimSpace(feature.Feature.Name.Value), strings.TrimSpace(feature.PresentationValue)
			if name == "" || value == "" || value == "-" {
				continue
			}
			spec := strings.Join(strings.Fields(name+": "+value), " ")
			if !seen[spec] {
				draft.Specs = append(draft.Specs, spec)
				seen[spec] = true
			}
		}
	}
	return draft
}
