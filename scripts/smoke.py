"""End-to-end API test on a seeded local stack. Creates and cancels demo bookings."""
from concurrent.futures import ThreadPoolExecutor
from http.cookiejar import CookieJar
import json
import os
from pathlib import Path
from urllib.error import HTTPError
from urllib.request import build_opener, HTTPCookieProcessor, Request

ORIGIN = "http://localhost:8088"
admin = build_opener(HTTPCookieProcessor(CookieJar()))


def setting(name):
    if name in os.environ:
        return os.environ[name]
    for line in Path(".env").read_text().splitlines():
        if line.startswith(name + "="):
            return line.split("=", 1)[1].strip().strip("'").strip('"')
    raise RuntimeError(name)


def call(path, body=None, method=None, status=200, client=admin):
    req = Request(ORIGIN + "/api/v1/" + path,
                  data=None if body is None else json.dumps(body).encode(),
                  headers={"Origin": ORIGIN, "Content-Type": "application/json"},
                  method=method)
    try:
        response = client.open(req, timeout=15)
    except HTTPError as e:
        response = e
    with response:
        data = json.load(response)
        if response.status not in (status if isinstance(status, tuple) else (status,)):
            raise AssertionError((path, response.status, data.get("error")))
    return data["data"] if response.status < 400 else data["error"]


def run():
    call("admin/me", status=401)
    call("admin/login", {"username": setting("ADMIN_USERNAME"),
                         "password": setting("ADMIN_PASSWORD")})
    boats = call("admin/boats")
    assert len({b["booking_path"] for b in boats}) >= 2
    boat = next(b for b in boats if b["slug"] == "prenses-mirac")
    trips = call("public/boats/prenses-mirac/trips")
    trip = next(t for t in trips if t["remaining"] > 0)
    url = "admin/analytics/overview?boat_id=" + boat["id"]
    before = call(url)
    assert before["completed"]["trip_count"] > 0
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
        rows = call("admin/reservations?trip_id=" + trip["trip_id"] + "&limit=500")
        assert any(r["reference"] == receipt["reference"] for r in rows)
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
    print("Auth, price, booking, KPI, cancellation OK")


if __name__ == "__main__":
    run()
