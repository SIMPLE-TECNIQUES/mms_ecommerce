package httpapi

import (
	"strings"
	"testing"
)

func TestSamsungPhoneMatchKeepsExactVariants(t *testing.T) {
	const prefix = "https://www.samsung.com/in/smartphones/galaxy-f/"
	blue := prefix + "galaxy-f70e-5g-spotlight-blue-128gb-sm-e076bdbains/"
	green := prefix + "galaxy-f70e-5g-limelight-green-128gb-sm-e076blgains/"
	links := []string{blue, green, blue + "buy/", prefix + "galaxy-f70-5g-128gb-sm-e075ains/", strings.Replace(blue, "www.samsung.com", "example.com", 1)}
	if matches, more := matchSamsungPhones(links, "f70e"); len(matches) != 2 || more {
		t.Fatalf("unexpected model matches: %v, %t", matches, more)
	}
	if matches, more := matchSamsungPhones(links, "f70e blue"); len(matches) != 1 || matches[0] != blue || more {
		t.Fatalf("wrong variant: %v, %t", matches, more)
	}
}

func TestParseSamsungPhoneImportsProductImageAndSpecs(t *testing.T) {
	data := `<meta property="og:title" content="Galaxy F70e 5G 4GB/128GB - Blue - Specs &amp; Features | Samsung India">
	<script data-object-type="Product" type="application/ld+json">{"name":"Galaxy F70e 5G","sku":"SM-E076BDBA","description":"Samsung smartphone","image":"https://images.samsung.com/phone.jpg"}</script>
	<ul><li class="pdd32-product-spec__content-item"><p class="pdd32-product-spec__content-item-title">CPU Speed</p><p class="pdd32-product-spec__content-item-desc">2.4 GHz, 2 GHz</p></li></ul>`
	draft := parseSamsungPhone(strings.NewReader(data), "https://www.samsung.com/in/smartphones/galaxy-f/galaxy-f70e-5g-spotlight-blue-128gb-sm-e076bdbains/")
	if draft.Name != "Galaxy F70e 5G 4GB/128GB - Blue" || draft.ImageURL != "https://images.samsung.com/phone.jpg" ||
		draft.Catalog.PartCode != "SM-E076BDBA" || draft.Catalog.ModelCode != "SM-E076BDBAINS" ||
		len(draft.Specs) != 1 || draft.Specs[0] != "CPU Speed: 2.4 GHz, 2 GHz" {
		t.Fatalf("wrong product draft: %+v", draft)
	}
}
