package importer

import (
	"os"
	"strings"
	"testing"
	"time"

	"tekneturu/backend/internal/dates"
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
		"bozuk tarih":     header + "31.04.2026,20,10,1000,Güneşli\n",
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

func TestParseSemicolonDecimalComma(t *testing.T) {
	in := "\ufeffTarih;Tekne_Kapasitesi;Satilan_Bilet;Bilet_Fiyati_TL;Yakit_Gideri_TL;Yemek_Gideri_TL;Personel_Gideri_TL;Diger_Gider_TL;Kampanya\r\n" +
		"2024-06-01;24;20;1050,50;4.200,75;1500;3000;0;Erken rezervasyon\r\n" +
		"2024-06-02;24;18;1100;4000,5;1500,25;3000;100;\r\n"
	rows, err := Parse(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("2 satır bekleniyordu, %d geldi", len(rows))
	}
	if rows[0].PriceKurus != 105050 || rows[0].Costs.Fuel != 420075 {
		t.Errorf("ondalık virgül okunamadı: fiyat %d, yakıt %d", rows[0].PriceKurus, rows[0].Costs.Fuel)
	}
	if rows[1].Costs.Fuel != 400050 || rows[1].Costs.Food != 150025 || rows[1].PriceKurus != 110000 {
		t.Errorf("ikinci satır yanlış: %+v %+v", rows[1], *rows[1].Costs)
	}
	if rows[0].Campaign != "Erken rezervasyon" || rows[1].Campaign != "" {
		t.Errorf("kampanyalar yanlış: %q %q", rows[0].Campaign, rows[1].Campaign)
	}
}

func TestParseCommaFileRejectsDecimalComma(t *testing.T) {
	// Virgüllü dosyada tırnaklı "1050,50" belirsizdir; reddedilmeli.
	in := "Tarih,Tekne_Kapasitesi,Satilan_Bilet,Bilet_Fiyati_TL\n2024-06-01,24,20,\"1050,50\"\n"
	if _, err := Parse(strings.NewReader(in)); err == nil {
		t.Fatal("virgüllü dosyada ondalık virgül reddedilmeli")
	}
}

func TestParseWithBeforeRejectsTodayAndFuture(t *testing.T) {
	const header = "Tarih,Tekne_Kapasitesi,Satilan_Bilet,Bilet_Fiyati_TL\n"
	today := dates.Date(2026, time.December, 18)
	if _, err := ParseWith(strings.NewReader(header+"2026-12-17,24,10,1000\n"), Options{Before: today}); err != nil {
		t.Fatalf("dünkü tur kabul edilmeli: %v", err)
	}
	for _, d := range []string{"2026-12-18", "2027-01-05"} {
		_, err := ParseWith(strings.NewReader(header+"2026-12-10,24,10,1000\n"+d+",24,10,1000\n"), Options{Before: today})
		if err == nil || !strings.Contains(err.Error(), "satır 3") {
			t.Errorf("%s reddedilmeli ve satır 3 belirtilmeli, hata: %v", d, err)
		}
	}
	// Seçenek verilmezse (seed) gelecek satırlar Parse'ta reddedilmez.
	if _, err := Parse(strings.NewReader(header + "2027-01-05,24,10,1000\n")); err != nil {
		t.Fatalf("Parse gelecek tarihi reddetmemeli: %v", err)
	}
}

func TestParseErrorHasLineNumber(t *testing.T) {
	in := "Tarih;Tekne_Kapasitesi;Satilan_Bilet;Bilet_Fiyati_TL\n2024-06-01;24;20;1000\n\n2024-06-02;24;30;1000\n"
	_, err := Parse(strings.NewReader(in))
	if err == nil || !strings.HasPrefix(err.Error(), "satır 4:") {
		t.Fatalf("satır 4 hatası bekleniyordu: %v", err)
	}
}

func TestParseExcelDateAndQuotedHeader(t *testing.T) {
	in := "\ufeff\"Tarih\";Tekne_Kapasitesi;Satilan_Bilet;Bilet_Fiyati_TL;Veri_Turu;\"a,b,c,d,e,f,g\"\r\n" +
		"1.6.2024;24;20;1000,50;Sentetik veri;\"metin\"\r\n"
	rows, err := Parse(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if got := rows[0]; dates.Format(got.Date) != "2024-06-01" || got.PriceKurus != 100050 || !got.Synthetic {
		t.Fatalf("Excel satırı yanlış: %+v", got)
	}
}

func TestParseRowLimit(t *testing.T) {
	in := "Tarih;Tekne_Kapasitesi;Satilan_Bilet;Bilet_Fiyati_TL\n2024-06-01;24;20;1000\n2024-06-02;24;20;1000\n"
	_, err := ParseWith(strings.NewReader(in), Options{MaxRows: 1})
	if err == nil || !strings.Contains(err.Error(), "en fazla 1 satır") {
		t.Fatalf("satır sınırı hatası bekleniyordu: %v", err)
	}
}
