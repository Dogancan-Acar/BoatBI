"""End-to-end API test on a seeded local stack. Creates and cancels demo bookings."""
from concurrent.futures import ThreadPoolExecutor
from http.cookiejar import CookieJar
import json
import os
from pathlib import Path
from urllib.error import HTTPError
from urllib.request import build_opener, HTTPCookieProcessor, Request

ORIGIN = os.getenv("SMOKE_ORIGIN", "http://localhost:8088")
admin = build_opener(HTTPCookieProcessor(CookieJar()))


def setting(name):
    if name in os.environ:
        return os.environ[name]
    for line in Path(".env").read_text().splitlines():
        if line.startswith(name + "="):
            return line.split("=", 1)[1].strip().strip("'").strip('"')
    raise RuntimeError(name)


def raw_call(url, body=None, method=None, headers=None, client=admin):
    hdrs = {"Origin": ORIGIN, "Content-Type": "application/json"}
    if headers:
        hdrs.update(headers)
    req = Request(url,
                  data=None if body is None else json.dumps(body).encode(),
                  headers=hdrs,
                  method=method)
    try:
        response = client.open(req, timeout=20)
    except HTTPError as e:
        response = e
    with response:
        return response.status, response.headers, response.read()


def call(path, body=None, method=None, status=200, client=admin, headers=None):
    code, _, raw = raw_call(ORIGIN + "/api/v1/" + path, body=body, method=method,
                            headers=headers, client=client)
    data = json.loads(raw.decode("utf-8"))
    if code not in (status if isinstance(status, tuple) else (status,)):
        raise AssertionError((path, code, data.get("error")))
    return data["data"] if code < 400 else data["error"]


def run():
    # Healthchecks (root + /api/v1)
    for path in ("/healthz", "/api/v1/healthz"):
        code, _, raw = raw_call(ORIGIN + path, client=build_opener())
        assert code == 200 and json.loads(raw)["data"]["ok"] is True, (path, code)

    # Origin CSRF protection on mutations
    err = call("admin/login", {"username": "x", "password": "y"},
               status=403, headers={"Origin": "https://evil.example"})
    assert err["code"] == "forbidden_origin"

    # Auth guard & login
    call("admin/me", status=401)
    call("admin/login", {"username": setting("ADMIN_USERNAME"),
                         "password": setting("ADMIN_PASSWORD")})
    boats = call("admin/boats")
    # Her teknenin kalıcı ve benzersiz rezervasyon (QR) yolu olmalı.
    assert boats and len({b["booking_path"] for b in boats}) == len(boats)
    boat = next(b for b in boats if b["slug"] == "prenses-mirac")
    trips = call("public/boats/prenses-mirac/trips")
    trip = next(t for t in trips if t["remaining"] > 0)

    # Overview, forecast, AI/rules report (with cache), and CSV export
    url = "admin/analytics/overview?boat_id=" + boat["id"]
    before = call(url)
    assert before["completed"]["trip_count"] > 0
    assert before["data_origin"] in ("synthetic", "mixed", "real")

    fc = call(f"admin/analytics/forecast?boat_id={boat['id']}&date={trip['trip_date']}")
    assert len(fc["scenarios"]) == 5
    assert fc["confidence"] in ("high", "medium", "low")

    rep1 = call("admin/ai/reports", {"boat_id": boat["id"], "forecast_date": trip["trip_date"]})
    assert rep1["source"] in ("llm", "rules")
    assert rep1["report"]["overview"] and rep1["report"]["findings"]
    rep2 = call("admin/ai/reports", {"boat_id": boat["id"], "forecast_date": trip["trip_date"]})
    assert rep2["cached"] is True and rep2["id"] == rep1["id"]
    latest = call("admin/ai/reports/latest?boat_id=" + boat["id"])
    assert latest is not None and latest["id"] == rep1["id"]

    csv_status, csv_headers, csv_bytes = raw_call(
        ORIGIN + "/api/v1/admin/export/trips.csv?boat_id=" + boat["id"]
    )
    assert csv_status == 200
    assert "text/csv" in csv_headers.get("Content-Type", "")
    assert csv_bytes.startswith(b"\xef\xbb\xbftrip_id,boat_id,boat_name,")

    # Public booking: stale price rejected, valid booking persists, snapshot isolated, cancel restores KPI
    public = "public/reservations"
    price = trip["unit_price_kurus"]
    body = dict(trip_id=trip["trip_id"], passenger_count=1,
                quoted_unit_price_kurus=price + 1)
    assert call(public, body, status=409)["code"] == "price_changed"
    body["quoted_unit_price_kurus"] = price
    receipt = call(public, body, status=201)
    try:
        assert receipt["payment_collected"] is False
        assert receipt["total_price_kurus"] == price
        after = call(url)["upcoming"]
        assert after["reserved_passengers"] == before["upcoming"]["reserved_passengers"] + 1
        assert after["booked_amount_kurus"] == before["upcoming"]["booked_amount_kurus"] + price

        # Changing trip price must not alter existing reservation's snapshot price
        call("admin/trips/" + trip["trip_id"], {"unit_price_kurus": price + 5000}, "PATCH")
        try:
            rows = call("admin/reservations?trip_id=" + trip["trip_id"] + "&limit=500")
            mine = next(r for r in rows if r["reference"] == receipt["reference"])
            assert mine["unit_price_kurus"] == price
            assert mine["total_price_kurus"] == price
        finally:
            call("admin/trips/" + trip["trip_id"], {"unit_price_kurus": price}, "PATCH")
    finally:
        call("admin/reservations/" + receipt["reservation_id"], {"status": "cancelled"}, "PATCH")
    assert call(url)["upcoming"] == before["upcoming"]

    if os.getenv("TEST_LAST_SEAT") == "1":
        from uuid import uuid4
        single = call("admin/boats", {"name": "Test " + uuid4().hex[:10], "capacity": 1}, status=201)
        only = call("admin/trips", {"boat_id": single["id"], "trip_date": trip["trip_date"],
                                    "unit_price_kurus": price, "capacity": 1}, status=201)
        body["trip_id"] = only["id"]
        with ThreadPoolExecutor(max_workers=2) as pool:
            results = list(pool.map(lambda _: call(public, body, status=(201, 409),
                                                   client=build_opener()), range(2)))
        assert sum("reservation_id" in r for r in results) == 1
        assert any(r.get("code") == "capacity_exceeded" for r in results)
        print("Last seat OK")

    call("admin/logout", {})
    call("admin/me", status=401)
    print("Health, CSRF, Auth, Forecast, AI/cache, CSV, Price snapshot, Booking, KPI, Cancellation OK")


if __name__ == "__main__":
    run()
