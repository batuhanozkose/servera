package model

import "testing"

func TestSlugifyFoldsAccents(t *testing.T) {
	for in, want := range map[string]string{
		"Kültür Türk":             "kultur-turk",
		"Çağrı Şöför İşleri":    "cagri-sofor-isleri",
		"Café Müller":           "cafe-muller",
		"api.example-shop.com": "api-example-shop-com",
	} {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}
