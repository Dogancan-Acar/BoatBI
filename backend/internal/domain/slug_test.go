package domain

import "testing"

func TestSlugify(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"Prenses Miraç", "prenses-mirac"},
		{"Mavi Yolcu", "mavi-yolcu"},
		{"Çeşme & Işık — ĞÜŞÖİ", "cesme-isik-gusoi"},
		{"   !!!   ", "tekne"},
		{"A   B---C", "a-b-c"},
	}
	for _, tc := range cases {
		if got := Slugify(tc.in); got != tc.want {
			t.Errorf("Slugify(%q) = %q, beklenen %q", tc.in, got, tc.want)
		}
	}
}
