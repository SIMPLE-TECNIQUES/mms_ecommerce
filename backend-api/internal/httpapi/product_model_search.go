package httpapi

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
	"mms-backend-api/internal/store"
)

const samsungPhoneIndex = "https://www.samsung.com/in/im-sitemap.xml"

var samsungPhonePath = regexp.MustCompile(`^/in/smartphones/[^/]+/([a-z0-9-]+)-(sm-[a-z0-9]+)/?$`)

var samsungIndex = struct {
	sync.Mutex
	urls    []string
	expires time.Time
}{}

func (s *Server) searchProductModel(w http.ResponseWriter, r *http.Request) {
	model := strings.TrimSpace(r.URL.Query().Get("model"))
	if model == "" || len(model) > 100 {
		writeError(w, http.StatusBadRequest, "enter a model name up to 100 characters")
		return
	}
	model = strings.ToLower(strings.Join(strings.Fields(model), " "))
	first, rest, _ := strings.Cut(model, " ")
	if first == "samsung" || first == "galaxy" {
		model = rest
	} else if !strings.ContainsAny(first, "0123456789") {
		writeError(w, http.StatusBadRequest, "model-name search currently supports Samsung phones; use barcode or exact part number for other brands")
		return
	}
	model = strings.TrimPrefix(model, "galaxy ")
	if len(model) < 3 {
		writeError(w, http.StatusBadRequest, "enter a specific Samsung model such as Galaxy F70e")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	urls, err := samsungPhoneURLs(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Samsung's product index is unavailable; try again")
		return
	}
	matches, more := matchSamsungPhones(urls, model)
	suggestion := ""
	if len(matches) == 0 && model == "g70e" {
		matches, more = matchSamsungPhones(urls, "f70e")
		if len(matches) != 0 {
			suggestion = "Samsung lists this model as Galaxy F70e. Choose a variant to continue."
		}
	}
	if more {
		writeError(w, http.StatusBadRequest, "several models match; add the exact model and, if known, the colour or capacity")
		return
	}
	if len(matches) == 0 {
		writeError(w, http.StatusNotFound, "no matching Samsung India phone was found; check the model or try its barcode")
		return
	}
	drafts := make([]catalogDraft, len(matches))
	var pending sync.WaitGroup
	for index, link := range matches {
		pending.Go(func() {
			body, err := fetchSamsungPage(ctx, link)
			if err == nil {
				draft := parseSamsungPhone(body, link)
				body.Close()
				if draft.Name != "" && draft.ImageURL == "" {
					draft.ImageURL = samsungPurchaseImage(ctx, link)
				}
				drafts[index] = draft
			}
		})
	}
	pending.Wait()
	// Require every candidate so partial availability cannot silently select the wrong variant.
	for _, draft := range drafts {
		if draft.Name == "" || draft.ImageURL == "" {
			writeError(w, http.StatusBadGateway, "Samsung's product details could not be loaded; try again")
			return
		}
	}
	writeJSON(w, http.StatusOK, struct {
		Matches    []catalogDraft `json:"matches"`
		Suggestion string         `json:"suggestion,omitempty"`
	}{drafts, suggestion})
}

func samsungPhoneURLs(ctx context.Context) ([]string, error) {
	samsungIndex.Lock()
	defer samsungIndex.Unlock()
	if time.Now().Before(samsungIndex.expires) {
		return samsungIndex.urls, nil
	}
	body, err := fetchSamsungPage(ctx, samsungPhoneIndex)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	var index struct {
		URLs []string `xml:"url>loc"`
	}
	if err := xml.NewDecoder(io.LimitReader(body, 4<<20)).Decode(&index); err != nil {
		return nil, err
	}
	if len(index.URLs) == 0 {
		return nil, errors.New("Samsung sitemap is empty")
	}
	samsungIndex.urls = index.URLs
	samsungIndex.expires = time.Now().Add(time.Hour)
	return index.URLs, nil
}

func fetchSamsungPage(ctx context.Context, link string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	res, err := productLookupClient.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, errors.New("Samsung page unavailable")
	}
	return res.Body, nil
}

func matchSamsungPhones(links []string, model string) ([]string, bool) {
	var matches []string
	seen := map[string]bool{}
	words := strings.Fields(strings.ReplaceAll(model, "-", " "))
	for _, link := range links {
		page, err := url.Parse(link)
		if err != nil || page.Scheme != "https" || page.Host != "www.samsung.com" || page.User != nil || page.RawQuery != "" || page.Fragment != "" {
			continue
		}
		parts := samsungPhonePath.FindStringSubmatch(page.Path)
		if parts == nil || seen[parts[2]] {
			continue
		}
		slug := " " + strings.ReplaceAll(parts[1]+"-"+parts[2], "-", " ") + " "
		matched := true
		for _, word := range words {
			if !strings.Contains(slug, " "+word+" ") {
				matched = false
				break
			}
		}
		if matched {
			if len(matches) == 6 {
				return nil, true
			}
			seen[parts[2]] = true
			matches = append(matches, link)
		}
	}
	return matches, false
}

func parseSamsungPhone(reader io.Reader, link string) catalogDraft {
	doc, err := html.Parse(io.LimitReader(reader, 5<<20))
	if err != nil {
		return catalogDraft{}
	}
	var product struct{ Name, Description, Image, SKU string }
	var pageTitle string
	var specs []string
	seen := map[string]bool{}
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode {
			switch {
			case node.Data == "script" && nodeAttr(node, "data-object-type") == "Product" && node.FirstChild != nil:
				_ = json.Unmarshal([]byte(node.FirstChild.Data), &product)
			case node.Data == "meta" && nodeAttr(node, "property") == "og:title":
				pageTitle, _, _ = strings.Cut(nodeAttr(node, "content"), " - Specs")
			case node.Data == "meta" && nodeAttr(node, "name") == "description" && product.Description == "":
				product.Description = nodeAttr(node, "content")
			case node.Data == "li" && nodeAttr(node, "class") == "pdd32-product-spec__content-item":
				var name, value string
				for child := node.FirstChild; child != nil; child = child.NextSibling {
					switch nodeAttr(child, "class") {
					case "pdd32-product-spec__content-item-title":
						name = nodeText(child)
					case "pdd32-product-spec__content-item-desc":
						value = nodeText(child)
					}
				}
				key := name + ": " + value
				if name != "" && value != "" && !seen[key] {
					specs = append(specs, key)
					seen[key] = true
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)
	if !validSamsungImage(product.Image) {
		product.Image = ""
	}
	if pageTitle == "" {
		pageTitle = product.Name
	}
	modelCode := ""
	if page, err := url.Parse(link); err == nil {
		if path := samsungPhonePath.FindStringSubmatch(page.Path); path != nil {
			modelCode = strings.ToUpper(path[2])
		}
	}
	if product.SKU == "" {
		product.SKU = modelCode
	}
	if pageTitle == "" || product.SKU == "" || len(specs) == 0 {
		return catalogDraft{}
	}
	if product.Description == "" {
		product.Description = pageTitle
	}
	return catalogDraft{
		Catalog: store.ProductCatalog{Brand: "Samsung", PartCode: product.SKU, ModelCode: modelCode, SourceURL: link, GTINs: []string{}},
		Name:    pageTitle, UseCase: "Smartphones", Description: product.Description, ImageURL: product.Image, Specs: specs,
	}
}

func validSamsungImage(link string) bool {
	image, err := url.Parse(link)
	return err == nil && image.Scheme == "https" && image.Host == "images.samsung.com" && image.User == nil && validImageURL(link)
}

// Some Samsung feature pages omit Product JSON; the buy page preloads the exact variant photo.
func samsungPurchaseImage(ctx context.Context, link string) string {
	page, err := url.Parse(link)
	if err != nil {
		return ""
	}
	parts := samsungPhonePath.FindStringSubmatch(page.Path)
	if parts == nil {
		return ""
	}
	body, err := fetchSamsungPage(ctx, strings.TrimRight(link, "/")+"/buy/")
	if err != nil {
		return ""
	}
	defer body.Close()
	tokens := html.NewTokenizer(io.LimitReader(body, 2<<20))
	for {
		switch tokens.Next() {
		case html.ErrorToken:
			return ""
		case html.StartTagToken, html.SelfClosingTagToken:
			token := tokens.Token()
			if token.Data != "link" {
				continue
			}
			node := html.Node{Attr: token.Attr}
			image := nodeAttr(&node, "href")
			if nodeAttr(&node, "rel") == "preload" && nodeAttr(&node, "as") == "image" &&
				strings.Contains(image, "/"+parts[2]+"/gallery/") && validSamsungImage(image) {
				return image
			}
		}
	}
}

func nodeAttr(node *html.Node, name string) string {
	for _, attr := range node.Attr {
		if attr.Key == name {
			return attr.Val
		}
	}
	return ""
}

func nodeText(node *html.Node) string {
	var parts []string
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.TextNode {
			parts = append(parts, child.Data)
		} else if child.Type == html.ElementNode {
			parts = append(parts, nodeText(child))
		}
	}
	return strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
}
