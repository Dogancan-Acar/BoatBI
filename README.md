<div align="center">

<img src="frontend/public/logo-full.png" alt="Boat BI logo" width="170" />

# Boat BI

---

**Decision support and QR booking for day-tour boats.**

Every boat gets a permanent QR code. Customers book from their phone, the owner sees occupancy,<br />
revenue and net profit in one panel — and compares price scenarios built from past trips.

<p>
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.27" />
  <img src="https://img.shields.io/badge/Gin-REST%20API-008ECF?style=flat-square&logo=gin&logoColor=white" alt="Gin" />
  <img src="https://img.shields.io/badge/React-19-149ECA?style=flat-square&logo=react&logoColor=white" alt="React 19" />
  <img src="https://img.shields.io/badge/TypeScript-5.9-3178C6?style=flat-square&logo=typescript&logoColor=white" alt="TypeScript" />
  <img src="https://img.shields.io/badge/Vite-7-646CFF?style=flat-square&logo=vite&logoColor=white" alt="Vite 7" />
  <img src="https://img.shields.io/badge/PostgreSQL-17-4169E1?style=flat-square&logo=postgresql&logoColor=white" alt="PostgreSQL 17" />
</p>
<p>
  <img src="https://img.shields.io/badge/Docker%20Compose-2496ED?style=flat-square&logo=docker&logoColor=white" alt="Docker Compose" />
  <img src="https://img.shields.io/badge/Nginx-009639?style=flat-square&logo=nginx&logoColor=white" alt="Nginx" />
  <img src="https://img.shields.io/badge/Terraform-7B42BC?style=flat-square&logo=terraform&logoColor=white" alt="Terraform" />
  <img src="https://img.shields.io/badge/AWS%20EC2-arm64-FF9900?style=flat-square&logo=amazonwebservices&logoColor=white" alt="AWS EC2" />
  <img src="https://img.shields.io/badge/GitHub%20Actions-CI%2FCD-2088FF?style=flat-square&logo=githubactions&logoColor=white" alt="GitHub Actions" />
  <img src="https://img.shields.io/badge/Gemini-AI%20commentary-8E75B2?style=flat-square&logo=googlegemini&logoColor=white" alt="Gemini" />
</p>

[Features](#features) · [How it works](#how-it-works) · [Getting started](#getting-started) · [Deployment](#deployment) · [Project layout](#project-layout) · [Data and privacy](#data-and-privacy)

**Live demo:** [boatbi.space/book/prenses-mirac](https://boatbi.space/book/prenses-mirac) — the page a customer sees after scanning the QR code (synthetic data)

<br />

<img src="./.github/assets/dashboard.png" alt="Boat BI overview dashboard" width="900" />

</div>

## Why Boat BI

Day-tour boats around Fethiye and Göcek live on thin margins. Bookings arrive by phone, WhatsApp and walk-ins, prices are set by feel, and at the end of the season it is hard to say which days actually made money — the busy weekends, or the half-empty weekdays that still burned a full tank of fuel.

Boat BI turns every booking into data without extra work: the customer scans the boat's QR code and books, and the reservation, price and passenger count land in the database. The owner then sees what the season really looked like — expected versus realized occupancy, revenue, costs and net profit — and can ask the question that matters: *if I lower or raise the price on this kind of day, what happens to profit, not just to ticket sales?*

The numbers are always computed in Go and SQL. AI only explains them, and when it is not available the panel says so and falls back to rule-based analysis.

## Features

<table>
  <tr>
    <td width="50%" valign="top">
      <h3>📱 QR booking per boat</h3>
      Each boat has a permanent booking URL and a printable QR poster. Customers pick a date, see live seats and the per-person price, and book in a few taps. Price and capacity are always decided by the server; the last seat is locked in a transaction, so it can never be sold twice.
    </td>
    <td width="50%" valign="top">
      <h3>🏢 Several businesses, fully isolated</h3>
      Every business has its own login (bcrypt), boats, trips and reservations. Every admin query is scoped to the signed-in business; asking for another business's record by ID simply returns 404.
    </td>
  </tr>
  <tr>
    <td valign="top">
      <h3>📊 Expected vs. realized</h3>
      Upcoming trips show booked passengers, expected occupancy and booked revenue. Completed trips show attendance, realized revenue, costs (fuel, food, staff, other) and net profit with margin. Missing costs stay <i>unknown</i> — never silently zero.
    </td>
    <td valign="top">
      <h3>💸 Price scenarios from similar days</h3>
      For any date, the forecast compares −20%, −10%, current, +10% and +20% prices using past trips of the same boat, season and day type: expected passengers (with a P25–P75 range), revenue, cost, profit, sample size and confidence. It recommends; it never changes a price on its own.
    </td>
  </tr>
  <tr>
    <td valign="top">
      <h3>🤖 AI commentary with an honest fallback</h3>
      Gemini receives only anonymized, aggregated metrics — never customer data — and must answer in a validated JSON shape. Reports are cached per data snapshot and rate limited. If the API is unavailable, the panel shows a clearly labelled rule-based analysis instead.
    </td>
    <td valign="top">
      <h3>📥 CSV in, CSV out</h3>
      Owners can upload their past seasons from Excel — comma or semicolon separated, decimal commas included — preview the import, then load it without duplicating existing days. Trips export back to CSV for Excel or Power BI.
    </td>
  </tr>
  <tr>
    <td valign="top">
      <h3>🖨️ Print-ready QR posters</h3>
      One click prints an A4 poster per boat: logo, a large QR code and the boat name. The QR always encodes the public HTTPS address, so a poster printed today keeps working on any phone, on any network.
    </td>
    <td valign="top">
      <h3>🚀 Push to deploy</h3>
      A push to <code>main</code> runs the tests, cross-compiles ARM64 images and ships them to EC2 over SSH. The server backs up the database, runs migrations, health-checks the new release and rolls back automatically if anything fails.
    </td>
  </tr>
</table>

<table>
  <tr>
    <td width="62%" align="center">
      <img src="./.github/assets/forecast.png" alt="Price scenarios" />
    </td>
    <td width="38%" align="center">
      <img src="./.github/assets/booking-mobile.png" alt="Mobile booking page opened from the QR code" />
    </td>
  </tr>
  <tr>
    <td align="center">Price scenarios for a single trip</td>
    <td align="center">Mobile booking after scanning the QR code</td>
  </tr>
</table>

## How it works

```mermaid
flowchart LR
    C["Customer phone<br/>scans the boat's QR"] --> N
    O["Boat owner<br/>admin panel"] --> N
    N["Nginx<br/>TLS · static React build"] --> R["React SPA<br/>booking · dashboard · forecast"]
    N --> G["Go API (Gin)<br/>auth · bookings · CSV import"]
    G --> P[("PostgreSQL 17")]
    G --> A["Analytics engine<br/>KPIs · similar-day forecast"]
    A --> P
    A --> L["Gemini API<br/>optional commentary"]
    GH["GitHub Actions"] -- "SSH · ARM64 images" --> EC2["AWS EC2<br/>Docker Compose"]
```

| Layer | Technology | Notes |
|---|---|---|
| Frontend | React 19, TypeScript, Vite, plain CSS | Recharts for charts, `react-qr-code` for QR codes, IBM Plex type |
| Backend | Go 1.27, Gin, pgx | REST API under `/api/v1`, money as integer kuruş, dates in Europe/Istanbul |
| Database | PostgreSQL 17 | FK, CHECK and UNIQUE constraints; prices snapshotted on every booking |
| Analytics | Go + SQL | Season-aware similar-day model; correlation is never presented as causation |
| AI | Google Gemini API | Anonymized aggregates only, cached and rate limited, rule-based fallback |
| Runtime | Docker Compose, Nginx, Let's Encrypt | Only ports 80/443 are public; the database is on an internal network |
| Infrastructure | Terraform, AWS EC2 (Graviton, arm64) | Encrypted data volume, Elastic IP, key-only SSH |
| CI/CD | GitHub Actions | Tests on every push to `main`, then automatic deploy with rollback |

### How the price forecast works

1. Completed trips of the same boat are grouped by **season** (low · mid · high) and **day type** (weekday · weekend).
2. Each trip's price is compared with the median price of its own year, season and day type, so a busy high season is not mistaken for a "higher prices sell better" effect.
3. A simple linear model of occupancy against relative price gives the expected passengers for each scenario, bounded by capacity and by seats already booked.
4. Fixed costs and per-passenger food cost come from the same similar trips, giving expected revenue and profit per scenario.
5. With fewer than five similar trips the matching widens step by step, and the confidence label drops accordingly.

## Getting started

**Requirements:** Docker with Compose v2. For running tests outside Docker: Go 1.27+ and Node.js 22+.

```bash
git clone git@github.com:Dogancan-Acar/BoatBI.git
cd BoatBI

sh scripts/init-local.sh                      # creates .env with random local passwords
docker compose up -d --build --wait           # PostgreSQL, migrations, API and Nginx
docker compose --profile demo run --rm seed   # loads two synthetic demo businesses
```

- Admin panel: <http://localhost:8088/admin/login> (credentials are in your `.env`)
- Customer booking page: <http://localhost:8088/book/prenses-mirac>

`PUBLIC_BASE_URL` controls the address printed in QR codes. Leave it empty locally, or set it to your own HTTPS domain. Leave `GEMINI_API_KEY` empty to use the rule-based analysis.

### Tests

```bash
cd backend && go vet ./... && go test ./...                 # unit tests, incl. the forecast on the demo dataset
cd frontend && npm ci && npm run typecheck && npm run build
bash scripts/smoke-test.sh                                  # end-to-end API checks against the local stack
cd terraform && terraform init -backend=false && terraform test
```

## Deployment

The production setup is one small ARM64 EC2 instance running the same Docker Compose stack.

1. **Infrastructure** — copy `terraform/terraform.tfvars.example` to `terraform.tfvars`, then `terraform apply`. It creates the VPC, security group, key pair, EC2 instance, an encrypted data volume and an Elastic IP.
2. **DNS** — point your domain's `A` record to the Elastic IP.
3. **First release** — `bash scripts/ship.sh --init --seed` generates server-side secrets, requests a Let's Encrypt certificate and loads the demo data.
4. **Every release after that** — push to `main`. GitHub Actions tests the commit and runs the same `ship.sh` with a dedicated deploy key stored in repository secrets.

Secrets live only on the server, in a root-only `secrets.env`. They are never committed, baked into images or written to Terraform state.

## Project layout

| Location | Purpose |
|---|---|
| `backend/cmd/api/` | Single binary: `serve`, `migrate`, `seed` and `import` commands |
| `backend/internal/httpapi/` | Routes, auth middleware, origin checks and rate limits |
| `backend/internal/store/` | PostgreSQL queries and booking transactions |
| `backend/internal/analytics/` | KPIs, monthly trends and the similar-day price forecast |
| `backend/internal/ai/` | Gemini client, report validation, caching and rule-based fallback |
| `backend/internal/importer/` | CSV parsing, validation and idempotent loading |
| `backend/internal/seed/` | Embedded synthetic datasets and bookable upcoming trips |
| `backend/migrations/` | SQL schema migrations |
| `frontend/src/` | Booking flow, dashboard, operations, forecast and import screens |
| `nginx/` | Local and production Nginx configuration (TLS, SPA fallback, API proxy) |
| `compose.yaml`, `compose.prod.yaml` | Local and production Docker Compose stacks |
| `terraform/` | AWS infrastructure as code, with plan-only tests |
| `scripts/` | `ship.sh` deploys, `deploy.sh` runs on the server, backups, smoke tests, dataset generator |
| `.github/workflows/` | CI and the reusable deployment workflow |

## Data and privacy

- **All demo data is synthetic** and labelled as such in the panel. The two demo businesses and their seasons are generated by `scripts/generate_synthetic_dataset.py`.
- **No payments are taken.** A booking is a reservation only, and customers are not asked for names or phone numbers.
- **The AI never sees raw data.** Only aggregated metrics are sent, and the API key stays on the server.
- **Nothing secret is in this repository.** Passwords, keys, Terraform state and `.env` files are excluded by a whitelist-style `.gitignore`.
