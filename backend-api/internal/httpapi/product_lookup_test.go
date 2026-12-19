package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProductLookupOnlyImportsVerifiedMatches(t *testing.T) {
	clearAdminEnv(t)
	t.Setenv("ICECAT_API_TOKEN", "")
	t.Setenv("ICECAT_USERNAME", "")
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("shopname") != "openicecat-live" {
			t.Error("expected Open Icecat account")
		}
		if r.URL.Query().Get("ProductCode") == "Restricted" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"StatusCode":9}`)
			return
		}
		_, _ = io.WriteString(w, `{"msg":"OK","data":{
			"GeneralInfo":{"IcecatId":56195846,"Title":"Dell G5","Brand":"DELL","BrandPartCode":"5587-9709","GTIN":["5397184119709"],"Category":{"Name":{"Value":"Laptops"}},"Description":{"LongProductName":"16 GB, 256 GB SSD"}},
			"Image":{"Pic500x500":"https://images.icecat.biz/photo.jpg"},
			"FeaturesGroups":[{"Features":[{"PresentationValue":"16 GB","Feature":{"Name":{"Value":"Memory"}}}]}]}}`)
	}))
	defer provider.Close()
	fake := &fakeStore{}
	server := NewServer(fake)
	server.icecatEndpoint = provider.URL
	admin := adminSession(fake)
	const path = "/api/admin/products/lookup?"
	if got := serve(server, http.MethodGet, path+"gtin=5397184119709", "", nil).Code; got != http.StatusUnauthorized {
		t.Fatalf("anonymous lookup returned %d", got)
	}
	for query, status := range map[string]int{
		"gtin=5397184119709":             http.StatusOK,
		"brand=Dell&partCode=5587-9709":  http.StatusOK,
		"gtin=5397184119708":             http.StatusBadRequest,
		"brand=Dell&partCode=Other":      http.StatusNotFound,
		"brand=Dell&partCode=Restricted": http.StatusForbidden,
	} {
		response := serve(server, http.MethodGet, path+query, "", admin)
		if response.Code != status {
			t.Fatalf("%s returned %d: %s", query, response.Code, response.Body.String())
		}
		if status == http.StatusOK {
			var draft catalogDraft
			if err := json.Unmarshal(response.Body.Bytes(), &draft); err != nil || draft.Catalog.PartCode != "5587-9709" || draft.ImageURL == "" || len(draft.Specs) != 1 {
				t.Fatalf("bad draft for %s: %+v, %v", query, draft, err)
			}
		}
	}
}
