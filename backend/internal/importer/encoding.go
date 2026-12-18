package importer

import (
	"unicode/utf8"
)

// cp1254High, Windows-1254 (Türkçe) kod sayfasının 0x80–0x9F aralığı.
var cp1254High = [32]rune{
	'€', '�', '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', '�', '�', '�',
	'�', '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', '�', '�', 'Ÿ',
}

// ToUTF8, geçerli UTF-8 içeriği olduğu gibi döndürür. Değilse içeriği Windows-1254 kabul edip
// UTF-8'e çevirir: Türkçe Excel'in "CSV (noktalı virgülle ayrılmış)" kaydı bu kodlamayı kullanır.
func ToUTF8(b []byte) []byte {
	if utf8.Valid(b) {
		return b
	}
	out := make([]rune, 0, len(b))
	for _, c := range b {
		switch {
		case c < 0x80:
			out = append(out, rune(c))
		case c < 0xA0:
			out = append(out, cp1254High[c-0x80])
		case c == 0xD0:
			out = append(out, 'Ğ')
		case c == 0xDD:
			out = append(out, 'İ')
		case c == 0xDE:
			out = append(out, 'Ş')
		case c == 0xF0:
			out = append(out, 'ğ')
		case c == 0xFD:
			out = append(out, 'ı')
		case c == 0xFE:
			out = append(out, 'ş')
		default: // Latin-1 ile aynı
			out = append(out, rune(c))
		}
	}
	return []byte(string(out))
}
