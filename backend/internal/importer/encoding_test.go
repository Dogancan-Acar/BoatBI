package importer

import (
	"bytes"
	"testing"
)

func TestToUTF8Windows1254(t *testing.T) {
	// "Güneşli;Hayır;İndirim" Windows-1254 ile.
	in := []byte{'G', 0xFC, 'n', 'e', 0xFE, 'l', 'i', ';', 'H', 'a', 'y', 0xFD, 'r', ';', 0xDD, 'n', 'd', 'i', 'r', 'i', 'm'}
	if got := string(ToUTF8(in)); got != "Güneşli;Hayır;İndirim" {
		t.Fatalf("çevrim yanlış: %q", got)
	}
	utf := []byte("Güneşli")
	if got := ToUTF8(utf); !bytes.Equal(got, utf) {
		t.Fatalf("UTF-8 içerik değişmemeli: %q", got)
	}
}

func TestParseWindows1254File(t *testing.T) {
	in := append([]byte("Tarih;Tekne_Kapasitesi;Satilan_Bilet;Bilet_Fiyati_TL;Hava_Kategorisi;Resmi_Tatil\r\n2024-06-01;24;20;1050,5;G"),
		0xFC, 'n', 'e', 0xFE, 'l', 'i', ';', 'H', 'a', 'y', 0xFD, 'r', '\r', '\n')
	rows, err := Parse(bytes.NewReader(ToUTF8(in)))
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Weather == nil || *rows[0].Weather != "sunny" || rows[0].Holiday || rows[0].PriceKurus != 105050 {
		t.Fatalf("satır yanlış okundu: %+v", rows[0])
	}
}
