package importer

import (
	"os"
	"strings"
	"testing"
)

func TestParseEmbeddedDataset(t *testing.T) {
	f, err := os.Open("../seed/data/bootiq_sentetik_2025_2026.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) < 250 || len(rows) > 300 {
		t.Fatalf("satır sayısı %d, 250–300 bekleniyordu", len(rows))
	}
	years := map[int]int{}
	campaigns := map[string]bool{}
	for _, r := range rows {
		years[r.Date.Year()]++
		if r.Campaign != "" {
			campaigns[r.Campaign] = true
		}
		if !r.Synthetic {
			t.Fatalf("satır %d sentetik olarak etiketlenmemiş", r.Line)
		}
		if r.Costs == nil || r.Costs.Staff <= 0 {
			t.Fatalf("satır %d personel gideri eksik", r.Line)
		}
		if r.Weather == nil {
			t.Fatalf("satır %d hava kategorisi eksik", r.Line)
		}
	}
	if years[2025] == 0 || years[2026] == 0 {
		t.Fatalf("iki sezon bekleniyordu: %v", years)
	}
	if len(campaigns) < 3 {
		t.Fatalf("en az 3 kampanya türü bekleniyordu: %v", campaigns)
	}
}

func TestParseValidation(t *testing.T) {
	const header = "Tarih,Tekne_Kapasitesi,Satilan_Bilet,Bilet_Fiyati_TL,Hava_Kategorisi\n"
	cases := map[string]string{
		"eksik kolon":     "Tarih,Satilan_Bilet,Bilet_Fiyati_TL\n2026-05-01,10,1000\n",
		"kapasite aşımı":  header + "2026-05-01,20,21,1000,Güneşli\n",
		"bozuk tarih":     header + "01.05.2026,20,10,1000,Güneşli\n",
		"negatif fiyat":   header + "2026-05-01,20,10,-5,Güneşli\n",
		"bilinmeyen hava": header + "2026-05-01,20,10,1000,Fırtınalı\n",
		"tekrarlanan gün": header + "2026-05-01,20,10,1000,Güneşli\n2026-05-01,20,8,900,Güneşli\n",
		"veri satırı yok": header,
	}
	for name, in := range cases {
		if _, err := Parse(strings.NewReader(in)); err == nil {
			t.Errorf("%s: hata bekleniyordu", name)
		}
	}
}

func TestParseOptionalColumnsAndBOM(t *testing.T) {
	in := "\ufeffTarih,Tekne_Kapasitesi,Satilan_Bilet,Bilet_Fiyati_TL,Kampanya\n" +
		"2026-05-19,20,12,1050.50,Yok\n"
	rows, err := Parse(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	r := rows[0]
	if r.PriceKurus != 105050 {
		t.Errorf("fiyat %d kuruş, 105050 bekleniyordu", r.PriceKurus)
	}
	if r.Campaign != "" {
		t.Errorf("'Yok' kampanyasız sayılmalı, %q geldi", r.Campaign)
	}
	if r.Costs != nil {
		t.Error("gider kolonları yokken gider bilinmiyor (nil) olmalı, sıfır değil")
	}
	if !r.Holiday {
		t.Error("Resmi_Tatil kolonu yokken 19 Mayıs tatil takviminden bulunmalı")
	}
	if r.Synthetic {
		t.Error("Veri_Turu yokken kayıt gerçek veri sayılmalı")
	}
}
