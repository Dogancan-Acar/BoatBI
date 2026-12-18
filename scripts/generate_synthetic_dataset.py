#!/usr/bin/env python3
"""BootIQ sentetik tur veri setini üretir (tek tekne, 2025 ve 2026 sezonları).

Deterministiktir: aynı tohumla her çalıştırmada aynı CSV oluşur.
Kullanım: python3 scripts/generate_synthetic_dataset.py [çıktı.csv]

Model özeti (gerçek işletme verisi DEĞİLDİR):
- Sezon: Düşük (Mart, Nisan, Kasım), Ara (Mayıs, Ekim), Yüksek (Haziran–Eylül).
- Fiyat: sezon ve gün tipine göre referans liste fiyatı; tur bazında ±%20 oynar.
  Kampanyalı turlarda fiyat indirim oranı kadar düşer.
- Talep: sezon, gün tipi, tatil ve hava etkisi + fiyat esnekliği + gürültü.
  Esneklik düşük sezonda yüksek, yüksek sezonda düşüktür. İlişki kusursuz değildir.
- Gider: yakıt, yolcu başı yemek, personel ve diğer giderler.
"""

import csv
import math
import random
import sys
from datetime import date, timedelta
from pathlib import Path

SEED = 20261218
BOAT_NAME = "Prenses Miraç"
TOUR_TYPE = "Tam gün koy turu"
CAPACITY = 24
ORIGIN = "SENTETIK - GERCEK ISLETME VERISI DEGIL"

WEEKDAYS = ["Pazartesi", "Salı", "Çarşamba", "Perşembe", "Cuma", "Cumartesi", "Pazar"]

# Ay başına çalışılan tur sayısı (Mart–Kasım).
TRIPS_PER_MONTH = {3: 8, 4: 11, 5: 15, 6: 19, 7: 23, 8: 23, 9: 19, 10: 14, 11: 7}

SEASON_OF_MONTH = {3: "Düşük sezon", 4: "Düşük sezon", 11: "Düşük sezon",
                   5: "Ara sezon", 10: "Ara sezon",
                   6: "Yüksek sezon", 7: "Yüksek sezon", 8: "Yüksek sezon", 9: "Yüksek sezon"}

# Hafta içi referans liste fiyatı (TL); hafta sonu +100 TL.
REF_PRICE = {
    2025: {"Düşük sezon": 850, "Ara sezon": 950, "Yüksek sezon": 1100},
    2026: {"Düşük sezon": 1050, "Ara sezon": 1200, "Yüksek sezon": 1350},
}
WEEKEND_PREMIUM = 100

# Referans fiyattaki temel doluluk (hafta içi, hafta sonu).
BASE_OCC = {"Düşük sezon": (0.38, 0.52), "Ara sezon": (0.50, 0.64), "Yüksek sezon": (0.76, 0.86)}
MONTH_ADJ = {3: -0.04, 4: 0.0, 11: -0.03, 5: 0.0, 10: 0.0, 6: -0.02, 7: 0.04, 8: 0.04, 9: -0.02}
YEAR_ADJ = {2025: 0.0, 2026: 0.02}
# Fiyat esnekliği: doluluk ∝ (fiyat / referans) ^ -e
ELASTICITY = {"Düşük sezon": 1.2, "Ara sezon": 0.9, "Yüksek sezon": 0.55}

WEATHER = {  # (kategori, olasılık, doluluk etkisi)
    "Düşük sezon": [("Güneşli", .45, 0), ("Parçalı bulutlu", .30, -.06), ("Rüzgarlı", .15, -.16), ("Yağmurlu", .10, -.22)],
    "Ara sezon": [("Güneşli", .60, 0), ("Parçalı bulutlu", .25, -.06), ("Rüzgarlı", .12, -.16), ("Yağmurlu", .03, -.22)],
    "Yüksek sezon": [("Güneşli", .74, 0), ("Parçalı bulutlu", .14, -.04), ("Rüzgarlı", .12, -.14)],
}

# Kampanyalar: (ad, indirim %, uygun mu?, olasılık)
CAMPAIGNS = [
    ("Erken rezervasyon", 10, lambda d, season, weekend: d.month in (4, 5, 6), 0.30),
    ("Hafta içi indirimi", 15, lambda d, season, weekend: not weekend and season != "Yüksek sezon", 0.45),
    ("Grup indirimi", 20, lambda d, season, weekend: not weekend and d.month in (9, 10), 0.35),
]
CAMPAIGN_AWARENESS = 0.03  # kampanya duyurusunun fiyattan bağımsız küçük etkisi

# Kampanyasız günlerde işletmenin denediği fiyat çarpanları (±%20 aralığı).
PRICE_STEPS = [0.85, 0.90, 0.95, 1.00, 1.00, 1.05, 1.10, 1.15, 1.20]

COSTS = {  # yakıt, yemek/kişi, personel, diğer (TL)
    2025: {"fuel": 3700, "food_pp": 150, "staff": 2800, "other": (500, 1050)},
    2026: {"fuel": 4700, "food_pp": 190, "staff": 3600, "other": (600, 1300)},
}

FIXED_HOLIDAYS = [(1, 1), (4, 23), (5, 1), (5, 19), (7, 15), (8, 30), (10, 29)]
RELIGIOUS_HOLIDAYS = {
    2025: [(3, 30), (3, 31), (4, 1), (6, 6), (6, 7), (6, 8), (6, 9)],
    2026: [(3, 20), (3, 21), (3, 22), (5, 27), (5, 28), (5, 29), (5, 30)],
}


def is_holiday(d: date) -> bool:
    md = (d.month, d.day)
    return md in FIXED_HOLIDAYS or md in RELIGIOUS_HOLIDAYS.get(d.year, [])


def round_to(value: float, step: int) -> int:
    return int(math.floor(value / step + 0.5) * step)


def pick_days(rng: random.Random, year: int, month: int, n: int) -> list:
    """Hafta sonu ve tatil günleri daha olası olacak şekilde ağırlıklı seçim."""
    d = date(year, month, 1)
    days = []
    while d.month == month:
        days.append(d)
        d += timedelta(days=1)
    weighted = []
    for day in days:
        w = 3.0 if day.weekday() >= 5 or is_holiday(day) else 1.0
        weighted.append((rng.random() ** (1.0 / w), day))
    weighted.sort(reverse=True)
    return sorted(day for _, day in weighted[:n])


def weighted_choice(rng: random.Random, options):
    x, acc = rng.random(), 0.0
    for opt in options:
        acc += opt[1]
        if x <= acc:
            return opt
    return options[-1]


def generate() -> list:
    rng = random.Random(SEED)
    rows = []
    for year in (2025, 2026):
        n = 0
        for month in sorted(TRIPS_PER_MONTH):
            for d in pick_days(rng, year, month, TRIPS_PER_MONTH[month]):
                n += 1
                season = SEASON_OF_MONTH[month]
                weekend = d.weekday() >= 5
                holiday = is_holiday(d)
                ref = REF_PRICE[year][season] + (WEEKEND_PREMIUM if weekend else 0)

                campaign, discount = "Yok", 0
                for name, pct, eligible, prob in CAMPAIGNS:
                    if eligible(d, season, weekend) and rng.random() < prob:
                        campaign, discount = name, pct
                        break
                if campaign == "Yok":
                    price = round_to(ref * rng.choice(PRICE_STEPS), 50)
                else:
                    price = round_to(ref * (1 - discount / 100), 50)

                weather, _, weather_adj = weighted_choice(rng, WEATHER[season])
                occ = BASE_OCC[season][1 if weekend else 0] + MONTH_ADJ[month] + YEAR_ADJ[year]
                occ += 0.12 if holiday else 0.0
                occ += weather_adj
                occ *= (price / ref) ** (-ELASTICITY[season])
                occ += CAMPAIGN_AWARENESS if campaign != "Yok" else 0.0
                occ += rng.gauss(0, 0.09)
                sold = max(2, min(CAPACITY, round(occ * CAPACITY)))

                c = COSTS[year]
                fuel = c["fuel"] * (1 + rng.gauss(0, 0.05))
                if weather == "Rüzgarlı":
                    fuel *= 1.12
                elif weather == "Yağmurlu":
                    fuel *= 1.05
                fuel = round(fuel)
                food = sold * c["food_pp"]
                staff = round(c["staff"] * (1.3 if season == "Yüksek sezon" else 1.0))
                other = rng.randint(*c["other"])
                revenue = sold * price
                total_cost = fuel + food + staff + other

                rows.append({
                    "Tur_ID": f"BIQ-{year}-{n:03d}",
                    "Tarih": d.isoformat(),
                    "Hafta_Gunu": WEEKDAYS[d.weekday()],
                    "Hafta_Sonu": "Evet" if weekend else "Hayır",
                    "Ay": month,
                    "Sezon": season,
                    "Resmi_Tatil": "Evet" if holiday else "Hayır",
                    "Tekne_Adi": BOAT_NAME,
                    "Tur_Turu": TOUR_TYPE,
                    "Tekne_Kapasitesi": CAPACITY,
                    "Satilan_Bilet": sold,
                    "Doluluk_Orani": f"{sold / CAPACITY:.4f}",
                    "Kampanya": campaign,
                    "Kampanya_Indirim_Yuzde": discount,
                    "Bilet_Fiyati_TL": price,
                    "Gelir_TL": revenue,
                    "Hava_Kategorisi": weather,
                    "Yakit_Gideri_TL": fuel,
                    "Yemek_Gideri_TL": food,
                    "Personel_Gideri_TL": staff,
                    "Diger_Gider_TL": other,
                    "Toplam_Gider_TL": total_cost,
                    "Tahmini_Tur_Kari_TL": revenue - total_cost,
                    "Veri_Turu": ORIGIN,
                })
    return rows


def main() -> None:
    default = Path(__file__).resolve().parent.parent / "backend/internal/seed/data/bootiq_sentetik_2025_2026.csv"
    out = Path(sys.argv[1]) if len(sys.argv) > 1 else default
    out.parent.mkdir(parents=True, exist_ok=True)
    rows = generate()
    with out.open("w", encoding="utf-8-sig", newline="") as f:
        w = csv.DictWriter(f, fieldnames=list(rows[0].keys()))
        w.writeheader()
        w.writerows(rows)
    print(f"{len(rows)} tur yazıldı: {out}")


if __name__ == "__main__":
    main()
