#!/usr/bin/env python3
"""BootIQ sentetik tur veri setlerini üretir (işletme başına tek tekne, 2025 ve 2026 sezonları).

Deterministiktir: aynı profil ve tohumla her çalıştırmada aynı CSV oluşur.
Kullanım:
  python3 scripts/generate_synthetic_dataset.py [--profile prenses|kaya] [çıktı.csv]
  python3 scripts/generate_synthetic_dataset.py --all      # tüm profilleri varsayılan yollara yazar

Profiller:
- prenses: "Prenses Miraç" (24 kişi), Fethiye Demo Tekne İşletmesi. Canlı demo verisidir; değiştirmeyin.
- kaya:    "Deniz Yıldızı" (18 kişi), Kaya Denizcilik. Daha az kampanya (yalnız erken rezervasyon),
           farklı fiyat seviyesi ve gider yapısı.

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

ORIGIN = "SENTETIK - GERCEK ISLETME VERISI DEGIL"
DATA_DIR = Path(__file__).resolve().parent.parent / "backend/internal/seed/data"

WEEKDAYS = ["Pazartesi", "Salı", "Çarşamba", "Perşembe", "Cuma", "Cumartesi", "Pazar"]

SEASON_OF_MONTH = {3: "Düşük sezon", 4: "Düşük sezon", 11: "Düşük sezon",
                   5: "Ara sezon", 10: "Ara sezon",
                   6: "Yüksek sezon", 7: "Yüksek sezon", 8: "Yüksek sezon", 9: "Yüksek sezon"}

MONTH_ADJ = {3: -0.04, 4: 0.0, 11: -0.03, 5: 0.0, 10: 0.0, 6: -0.02, 7: 0.04, 8: 0.04, 9: -0.02}
YEAR_ADJ = {2025: 0.0, 2026: 0.02}
# Varsayılan fiyat esnekliği: doluluk ∝ (fiyat / referans) ^ -e. Profil kendi değerini verebilir.
ELASTICITY = {"Düşük sezon": 1.2, "Ara sezon": 0.9, "Yüksek sezon": 0.55}
DEMAND_NOISE = 0.09  # doluluk gürültüsünün standart sapması

WEATHER = {  # (kategori, olasılık, doluluk etkisi)
    "Düşük sezon": [("Güneşli", .45, 0), ("Parçalı bulutlu", .30, -.06), ("Rüzgarlı", .15, -.16), ("Yağmurlu", .10, -.22)],
    "Ara sezon": [("Güneşli", .60, 0), ("Parçalı bulutlu", .25, -.06), ("Rüzgarlı", .12, -.16), ("Yağmurlu", .03, -.22)],
    "Yüksek sezon": [("Güneşli", .74, 0), ("Parçalı bulutlu", .14, -.04), ("Rüzgarlı", .12, -.14)],
}

CAMPAIGN_AWARENESS = 0.03  # kampanya duyurusunun fiyattan bağımsız küçük etkisi

# Kampanyasız günlerde işletmenin denediği fiyat çarpanları (±%20 aralığı).
PRICE_STEPS = [0.85, 0.90, 0.95, 1.00, 1.00, 1.05, 1.10, 1.15, 1.20]

PROFILES = {
    # İlk demo işletmesi. Değerler değişirse canlı demo CSV'si değişir.
    "prenses": {
        "seed": 20261218,
        "id_prefix": "BIQ",
        "boat": "Prenses Miraç",
        "tour_type": "Tam gün koy turu",
        "capacity": 24,
        "output": "bootiq_sentetik_2025_2026.csv",
        # Ay başına çalışılan tur sayısı (Mart–Kasım).
        "trips_per_month": {3: 8, 4: 11, 5: 15, 6: 19, 7: 23, 8: 23, 9: 19, 10: 14, 11: 7},
        # Hafta içi referans liste fiyatı (TL); hafta sonu + weekend_premium.
        "ref_price": {
            2025: {"Düşük sezon": 850, "Ara sezon": 950, "Yüksek sezon": 1100},
            2026: {"Düşük sezon": 1050, "Ara sezon": 1200, "Yüksek sezon": 1350},
        },
        "weekend_premium": 100,
        # Referans fiyattaki temel doluluk (hafta içi, hafta sonu).
        "base_occ": {"Düşük sezon": (0.38, 0.52), "Ara sezon": (0.50, 0.64), "Yüksek sezon": (0.76, 0.86)},
        # Kampanyalar: (ad, indirim %, uygun mu?, olasılık)
        "campaigns": [
            ("Erken rezervasyon", 10, lambda d, season, weekend: d.month in (4, 5, 6), 0.30),
            ("Hafta içi indirimi", 15, lambda d, season, weekend: not weekend and season != "Yüksek sezon", 0.45),
            ("Grup indirimi", 20, lambda d, season, weekend: not weekend and d.month in (9, 10), 0.35),
        ],
        "costs": {  # yakıt, yemek/kişi, personel, diğer (TL)
            2025: {"fuel": 3700, "food_pp": 150, "staff": 2800, "other": (500, 1050)},
            2026: {"fuel": 4700, "food_pp": 190, "staff": 3600, "other": (600, 1300)},
        },
    },
    # İkinci demo işletmesi: daha küçük tekne, kampanyayı nadiren kullanır.
    "kaya": {
        "seed": 20261219,
        "id_prefix": "KYD",
        "boat": "Deniz Yıldızı",
        "tour_type": "Tam gün koy turu",
        "capacity": 18,
        "output": "kaya_denizcilik_sentetik_2025_2026.csv",
        "trips_per_month": {3: 7, 4: 10, 5: 15, 6: 19, 7: 22, 8: 22, 9: 18, 10: 13, 11: 6},
        "ref_price": {
            2025: {"Düşük sezon": 800, "Ara sezon": 900, "Yüksek sezon": 1050},
            2026: {"Düşük sezon": 1000, "Ara sezon": 1150, "Yüksek sezon": 1300},
        },
        "weekend_premium": 100,
        "base_occ": {"Düşük sezon": (0.40, 0.55), "Ara sezon": (0.52, 0.66), "Yüksek sezon": (0.74, 0.85)},
        # Fiyata daha duyarlı, daha istikrarlı bir müşteri kitlesi.
        "elasticity": {"Düşük sezon": 1.4, "Ara sezon": 1.1, "Yüksek sezon": 0.8},
        "noise": 0.08,
        "campaigns": [
            ("Erken rezervasyon", 10, lambda d, season, weekend: d.month in (4, 5, 6) and not weekend, 0.28),
        ],
        "costs": {
            2025: {"fuel": 3100, "food_pp": 140, "staff": 2300, "other": (400, 900)},
            2026: {"fuel": 3950, "food_pp": 175, "staff": 3000, "other": (500, 1100)},
        },
    },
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


def generate(p: dict) -> list:
    rng = random.Random(p["seed"])
    capacity = p["capacity"]
    rows = []
    for year in (2025, 2026):
        n = 0
        for month in sorted(p["trips_per_month"]):
            for d in pick_days(rng, year, month, p["trips_per_month"][month]):
                n += 1
                season = SEASON_OF_MONTH[month]
                weekend = d.weekday() >= 5
                holiday = is_holiday(d)
                ref = p["ref_price"][year][season] + (p["weekend_premium"] if weekend else 0)

                campaign, discount = "Yok", 0
                for name, pct, eligible, prob in p["campaigns"]:
                    if eligible(d, season, weekend) and rng.random() < prob:
                        campaign, discount = name, pct
                        break
                if campaign == "Yok":
                    price = round_to(ref * rng.choice(PRICE_STEPS), 50)
                else:
                    price = round_to(ref * (1 - discount / 100), 50)

                weather, _, weather_adj = weighted_choice(rng, WEATHER[season])
                occ = p["base_occ"][season][1 if weekend else 0] + MONTH_ADJ[month] + YEAR_ADJ[year]
                occ += 0.12 if holiday else 0.0
                occ += weather_adj
                occ *= (price / ref) ** (-p.get("elasticity", ELASTICITY)[season])
                occ += CAMPAIGN_AWARENESS if campaign != "Yok" else 0.0
                occ += rng.gauss(0, p.get("noise", DEMAND_NOISE))
                sold = max(2, min(capacity, round(occ * capacity)))

                c = p["costs"][year]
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
                    "Tur_ID": f"{p['id_prefix']}-{year}-{n:03d}",
                    "Tarih": d.isoformat(),
                    "Hafta_Gunu": WEEKDAYS[d.weekday()],
                    "Hafta_Sonu": "Evet" if weekend else "Hayır",
                    "Ay": month,
                    "Sezon": season,
                    "Resmi_Tatil": "Evet" if holiday else "Hayır",
                    "Tekne_Adi": p["boat"],
                    "Tur_Turu": p["tour_type"],
                    "Tekne_Kapasitesi": capacity,
                    "Satilan_Bilet": sold,
                    "Doluluk_Orani": f"{sold / capacity:.4f}",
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


def _corr(xs: list, ys: list) -> float:
    n = len(xs)
    mx, my = sum(xs) / n, sum(ys) / n
    sxy = sum((x - mx) * (y - my) for x, y in zip(xs, ys))
    sx = math.sqrt(sum((x - mx) ** 2 for x in xs))
    sy = math.sqrt(sum((y - my) ** 2 for y in ys))
    return sxy / (sx * sy) if sx and sy else 0.0


def check(rows: list) -> None:
    """Tutarlılığı doğrular ve özet istatistikleri yazdırır."""
    for r in rows:
        assert r["Gelir_TL"] == r["Satilan_Bilet"] * r["Bilet_Fiyati_TL"], r["Tur_ID"]
        costs = r["Yakit_Gideri_TL"] + r["Yemek_Gideri_TL"] + r["Personel_Gideri_TL"] + r["Diger_Gider_TL"]
        assert r["Toplam_Gider_TL"] == costs, r["Tur_ID"]
        assert r["Tahmini_Tur_Kari_TL"] == r["Gelir_TL"] - r["Toplam_Gider_TL"], r["Tur_ID"]
        assert 0 < r["Satilan_Bilet"] <= r["Tekne_Kapasitesi"], r["Tur_ID"]
        assert r["Veri_Turu"] == ORIGIN, r["Tur_ID"]
    campaigns = {}
    for r in rows:
        campaigns[r["Kampanya"]] = campaigns.get(r["Kampanya"], 0) + 1
    with_campaign = len(rows) - campaigns.get("Yok", 0)
    print(f"  tur: {len(rows)}  kampanyalı: {with_campaign} (%{100 * with_campaign / len(rows):.1f})  {campaigns}")
    print(f"  gelir: {sum(r['Gelir_TL'] for r in rows)} TL  gider: {sum(r['Toplam_Gider_TL'] for r in rows)} TL"
          f"  kâr: {sum(r['Tahmini_Tur_Kari_TL'] for r in rows)} TL"
          f"  ort. doluluk: {sum(float(r['Doluluk_Orani']) for r in rows) / len(rows):.3f}")
    weighted, total = 0.0, 0
    for year in (2025, 2026):
        for season in ("Düşük sezon", "Ara sezon", "Yüksek sezon"):
            group = [r for r in rows if r["Tarih"].startswith(str(year)) and r["Sezon"] == season]
            c = _corr([r["Bilet_Fiyati_TL"] for r in group], [float(r["Doluluk_Orani"]) for r in group])
            weighted, total = weighted + c * len(group), total + len(group)
            print(f"  {year} {season}: n={len(group)} fiyat–doluluk r={c:+.3f}")
    print(f"  sezon içi ağırlıklı ortalama r={weighted / total:+.3f}")


def write(rows: list, out: Path) -> None:
    out.parent.mkdir(parents=True, exist_ok=True)
    with out.open("w", encoding="utf-8-sig", newline="") as f:
        w = csv.DictWriter(f, fieldnames=list(rows[0].keys()))
        w.writeheader()
        w.writerows(rows)
    print(f"{len(rows)} tur yazıldı: {out}")


def main() -> None:
    args = sys.argv[1:]
    if args == ["--all"]:
        targets = [(name, DATA_DIR / p["output"]) for name, p in PROFILES.items()]
    else:
        name = "prenses"
        if len(args) >= 2 and args[0] == "--profile":
            name, args = args[1], args[2:]
        if name not in PROFILES or len(args) > 1 or (args and args[0].startswith("--")):
            sys.exit("kullanım: generate_synthetic_dataset.py [--profile prenses|kaya] [çıktı.csv] | --all")
        targets = [(name, Path(args[0]) if args else DATA_DIR / PROFILES[name]["output"])]
    for name, out in targets:
        rows = generate(PROFILES[name])
        check(rows)
        write(rows, out)


if __name__ == "__main__":
    main()
