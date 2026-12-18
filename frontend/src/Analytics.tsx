import { useState, type ReactNode } from 'react'
import { Download } from 'lucide-react'
import { Link, useSearchParams } from 'react-router-dom'
import {
  Bar,
  BarChart,
  CartesianGrid,
  ReferenceLine,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { api, dateLabel, money, query, today, useData, type Boat } from './shared'
import './analytics.css'

type Filters = { boats: Boat[]; boatId: string; setBoatId: (id: string) => void }
type Value = number | null
type Day = 'weekday' | 'weekend'
type Weather = 'sunny' | 'partly_cloudy' | 'cloudy' | 'windy' | 'rainy'
type Group = { trip_count: number; avg_occupancy_pct: Value }
type NextTrip = {
  boat_id: string
  boat_name: string
  trip_date: string
  capacity: number
  reserved_passengers: number
  remaining: number
  occupancy_pct: number
  unit_price_kurus: number
}
type Month = {
  month: string
  trip_count: number
  passengers: Value
  capacity: number
  occupancy_pct: Value
  revenue_kurus: Value
  cost_kurus: Value
  profit_kurus: Value
}
type Overview = {
  next_trip: NextTrip | null
  range: { from: string; to: string }
  data_origin: 'synthetic' | 'mixed' | 'real'
  upcoming: {
    trip_count: number
    capacity: number
    reserved_passengers: number
    expected_occupancy_pct: Value
    booked_amount_kurus: Value
  }
  completed: {
    trip_count: number
    capacity: number
    attended_passengers: Value
    realized_occupancy_pct: Value
    revenue_kurus: Value
    cost_kurus: Value
    profit_kurus: Value
    trips_missing_costs: number
    trips_missing_attendance: number
  }
  monthly: Month[]
  day_types: (Group & {
    day_type: Day
    avg_unit_price_kurus: Value
    revenue_kurus: Value
    profit_kurus: Value
  })[]
  campaigns: (Group & { name: string; avg_unit_price_kurus: Value; avg_profit_kurus: Value })[]
  weather: (Group & { category: Weather })[]
  price_bands: (Group & { min_kurus: number; max_kurus: number; avg_revenue_kurus: Value })[]
  warnings: string[]
}
type Scenario = {
  label: string
  is_current: boolean
  sample_size: number
  unit_price_kurus: number
  expected_passengers: Value
  expected_passengers_p25: Value
  expected_passengers_p75: Value
  expected_occupancy_pct: Value
  expected_revenue_kurus: Value
  expected_cost_kurus: Value
  expected_profit_kurus: Value
}
type Projection = {
  boat_name: string
  trip_date: string
  capacity: number
  reserved_passengers: number
  current_unit_price_kurus: number
  day_type: Day
  confidence: 'insufficient' | 'low' | 'medium' | 'high'
  sample_size: number
  band_widened: boolean
  matching_criteria: string[]
  scenarios: Scenario[]
  best_scenario_label: string | null
  assumptions: string[]
  limitations: string[]
}
type Report = {
  label: string
  cached: boolean
  created_at: string
  boat_id: string
  report: {
    overview: string
    findings: string[]
    limitations: string[]
    recommendations: { title: string; reason: string }[]
  }
}

const dayNames = { weekday: 'Hafta içi', weekend: 'Hafta sonu' }
const weatherNames = {
  sunny: 'Güneşli',
  partly_cloudy: 'Parçalı bulutlu',
  cloudy: 'Bulutlu',
  windy: 'Rüzgârlı',
  rainy: 'Yağmurlu',
}
const confidence = { high: 'Yüksek', medium: 'Orta', low: 'Düşük', insufficient: 'Yetersiz veri' }
const decimal = new Intl.NumberFormat('tr-TR', { maximumFractionDigits: 1 })
const compact = new Intl.NumberFormat('tr-TR', { notation: 'compact', maximumFractionDigits: 1 })
const pct = (n: Value) => (n == null ? 'Bilinmiyor' : '%' + decimal.format(n))
const num = (n: Value) => (n == null ? 'Bilinmiyor' : decimal.format(n))
const shiftDate = (iso: string, days: number) => {
  const d = new Date(iso + 'T00:00:00Z')
  d.setUTCDate(d.getUTCDate() + days)
  return d.toISOString().slice(0, 10)
}
const monthLabel = (month: string) =>
  new Date(month.slice(0, 7) + '-01T12:00:00Z').toLocaleDateString('tr-TR', {
    month: 'short',
    year: '2-digit',
    timeZone: 'Europe/Istanbul',
  })

function BoatFilter({ boats, boatId, setBoatId, all }: Filters & { all?: boolean }) {
  return (
    <label>
      Tekne
      <select aria-label="Tekne" value={boatId} onChange={(e) => setBoatId(e.target.value)}>
        {all && <option value="">Tüm tekneler</option>}
        {boats.map((boat) => (
          <option key={boat.id} value={boat.id}>
            {boat.name}
          </option>
        ))}
      </select>
    </label>
  )
}

function Retry({ error, reload }: { error: string; reload: () => void }) {
  return (
    <div className="row" role="alert">
      <span className="error">{error}</span>
      <button type="button" onClick={reload}>
        Tekrar dene
      </button>
    </div>
  )
}

function Metric({ label, children, profit }: { label: string; children: ReactNode; profit?: Value }) {
  const color = profit == null ? undefined : profit < 0 ? 'var(--red)' : 'var(--green)'
  const wide = typeof children === 'string' && children.length > 12
  return (
    <div className={wide ? 'an-wide' : undefined}>
      <dt>{label}</dt>
      <dd style={{ color }}>{children}</dd>
    </div>
  )
}

function Meter({ value }: { value: Value }) {
  return (
    <span className="an-meter" aria-hidden="true">
      {value != null && <span style={{ width: Math.max(0, Math.min(100, value)) + '%' }} />}
    </span>
  )
}

function Upcoming({ next, totals }: { next: NextTrip | null; totals: Overview['upcoming'] }) {
  if (!next)
    return (
      <section className="panel an-space">
        <h2>Bu dönemde yaklaşan tur yok</h2>
        <Link to="/admin/trips">Tur planla</Link>
      </section>
    )
  const params = query({ boat_id: next.boat_id, date: next.trip_date })
  return (
    <section className="panel an-upcoming">
      <div>
        <div className="an-space">
          <h2>{next.boat_name}</h2>
          <span className="muted">{dateLabel(next.trip_date)}</span>
        </div>
        <div className="an-next">
          <strong>
            {num(next.reserved_passengers)} / {num(next.capacity)} kişi
          </strong>
          <Link to={'/admin/reservations' + params}>
            {next.remaining ? num(next.remaining) + ' boş yer' : 'Tur dolu'}
          </Link>
        </div>
        <Meter value={next.occupancy_pct} />
        <div className="an-space muted">
          <span>{pct(next.occupancy_pct)} dolu</span>
          <span>Kişi başı {money(next.unit_price_kurus)}</span>
        </div>
      </div>
      <div>
        <div className="an-space">
          <h2>
            Yaklaşan turlar <span>· {num(totals.trip_count)} tur</span>
          </h2>
          <span className="an-tag an-tag-expected">Beklenen · Rezervasyon</span>
        </div>
        <dl className="an-metrics">
          <Metric label="Rezervasyonlu kişi">
            {num(totals.reserved_passengers)} <small>/ {num(totals.capacity)}</small>
          </Metric>
          <Metric label="Beklenen doluluk">{pct(totals.expected_occupancy_pct)}</Metric>
          <Metric label="Rezervasyon tutarı">{money(totals.booked_amount_kurus)}</Metric>
        </dl>
        <div className="an-inline-action">
          <Link to={'/admin/forecast' + params}>Fiyat senaryolarını karşılaştır →</Link>
        </div>
      </div>
    </section>
  )
}

function Monthly({ months }: { months: Month[] }) {
  const [occupancy, setOccupancy] = useState(false)
  const colors = { revenue: '#153c62', profit: '#168174', occupancy: '#0b6fa4' }
  return (
    <div className="an-trend">
      <div className="an-space">
        <h3>Aylık değişim</h3>
        <div className="an-toggle" role="group" aria-label="Grafik ölçütü">
          <button aria-pressed={!occupancy} onClick={() => setOccupancy(false)}>
            Gelir ve kâr
          </button>
          <button aria-pressed={occupancy} onClick={() => setOccupancy(true)}>
            Doluluk
          </button>
        </div>
      </div>
      {months.length === 0 ? (
        <p>Aylık veri bulunamadı.</p>
      ) : (
        <>
          <div className="an-key">
            {occupancy ? (
              <span>Gerçekleşen doluluk (%)</span>
            ) : (
              <>
                <span>
                  <i style={{ background: colors.revenue }} />
                  Gelir (₺)
                </span>
                <span>
                  <i style={{ background: colors.profit }} />
                  Net kâr (₺)
                </span>
              </>
            )}
          </div>
          <div className="an-plot">
            <ResponsiveContainer width="100%" height="100%">
              <BarChart data={months} margin={{ top: 8, bottom: 0, left: 0, right: 4 }} barGap={3}>
                <CartesianGrid vertical={false} stroke="var(--line)" strokeDasharray="4 4" />
                <XAxis
                  dataKey="month"
                  axisLine={false}
                  tickLine={false}
                  tickFormatter={monthLabel}
                  tickMargin={10}
                />
                <YAxis
                  width={62}
                  tickLine={false}
                  axisLine={false}
                  domain={occupancy ? [0, 100] : [(min: number) => Math.min(0, min), 'auto']}
                  tickFormatter={(n: number) => (occupancy ? pct(n) : compact.format(n / 100))}
                />
                <ReferenceLine y={0} stroke="var(--line)" />
                <Tooltip
                  cursor={{ fill: '#eef4f8' }}
                  filterNull={false}
                  labelFormatter={(value) => monthLabel(String(value))}
                  formatter={(value) => (occupancy ? pct(value as Value) : money(value as Value))}
                />
                {occupancy ? (
                  <Bar
                    dataKey="occupancy_pct"
                    name="Doluluk"
                    fill={colors.occupancy}
                    radius={[4, 4, 0, 0]}
                    maxBarSize={54}
                    isAnimationActive={false}
                  />
                ) : (
                  <>
                    <Bar
                      dataKey="revenue_kurus"
                      name="Gelir"
                      fill={colors.revenue}
                      radius={[4, 4, 0, 0]}
                      maxBarSize={38}
                      isAnimationActive={false}
                    />
                    <Bar
                      dataKey="profit_kurus"
                      name="Net kâr"
                      fill={colors.profit}
                      radius={[4, 4, 0, 0]}
                      maxBarSize={38}
                      isAnimationActive={false}
                    />
                  </>
                )}
              </BarChart>
            </ResponsiveContainer>
          </div>
          <details>
            <summary>Aylık tablo</summary>
            <div className="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>Ay</th>
                    <th>Tur</th>
                    <th>Katılım</th>
                    <th>Doluluk</th>
                    <th>Gelir</th>
                    <th>Gider</th>
                    <th>Net kâr</th>
                  </tr>
                </thead>
                <tbody>
                  {months.map((m) => (
                    <tr key={m.month}>
                      <td>{monthLabel(m.month)}</td>
                      <td>{num(m.trip_count)}</td>
                      <td>
                        {num(m.passengers)} / {num(m.capacity)}
                      </td>
                      <td>{pct(m.occupancy_pct)}</td>
                      <td>{money(m.revenue_kurus)}</td>
                      <td>{money(m.cost_kurus)}</td>
                      <td>{money(m.profit_kurus)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </details>
        </>
      )}
    </div>
  )
}

function Comparison({ data }: { data: Overview }) {
  const [type, setType] = useState('campaigns')
  const groups = {
    campaigns: {
      label: 'Kampanya',
      metric: 'Ort. kâr',
      rows: (data.campaigns ?? []).map((c) => ({
        ...c,
        price: c.avg_unit_price_kurus,
        metric: c.avg_profit_kurus,
      })),
    },
    prices: {
      label: 'Fiyat aralığı',
      metric: 'Ort. gelir',
      rows: (data.price_bands ?? []).map((p) => ({
        ...p,
        name: money(p.min_kurus) + ' – ' + money(p.max_kurus),
        metric: p.avg_revenue_kurus,
      })),
    },
    weather: {
      label: 'Hava durumu',
      metric: '',
      rows: (data.weather ?? []).map((w) => ({ ...w, name: weatherNames[w.category] ?? w.category })),
    },
  }
  const group = groups[type as keyof typeof groups]
  const weekdays = data.day_types ?? []
  return (
    <section className="panel an-columns">
      <div>
        <h2>Günlere göre doluluk</h2>
        {!weekdays.length && <p className="muted">Gün verisi yok.</p>}
        {weekdays.map((d) => (
          <div className="an-day" key={d.day_type}>
            <div className="an-space">
              <strong>{dayNames[d.day_type]}</strong>
              <strong>{pct(d.avg_occupancy_pct)}</strong>
            </div>
            <Meter value={d.avg_occupancy_pct} />
            <div className="an-space muted">
              <span>{num(d.trip_count)} tur</span>
              <span>Ort. fiyat {money(d.avg_unit_price_kurus)}</span>
            </div>
            {(d.revenue_kurus != null || d.profit_kurus != null) && (
              <div className="an-day-fin muted">
                <span>Gelir {money(d.revenue_kurus)}</span>
                <span>
                  Net kâr{' '}
                  <strong
                    style={{
                      color:
                        d.profit_kurus == null
                          ? undefined
                          : d.profit_kurus < 0
                            ? 'var(--red)'
                            : 'var(--green)',
                    }}
                  >
                    {money(d.profit_kurus)}
                  </strong>
                </span>
              </div>
            )}
          </div>
        ))}
      </div>
      <div>
        <div className="an-space">
          <h2>Tur karşılaştırması</h2>
          <div className="an-toggle" role="group" aria-label="Karşılaştırma ölçütü">
            {Object.entries(groups).map(([id, g]) => (
              <button key={id} type="button" aria-pressed={type === id} onClick={() => setType(id)}>
                {g.label}
              </button>
            ))}
          </div>
        </div>
        {!group.rows.length ? (
          <p className="muted">Bu ölçüte ait kayıt yok.</p>
        ) : (
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>{group.label}</th>
                  <th>Tur</th>
                  <th>Ort. doluluk</th>
                  {type === 'campaigns' && <th>Ort. fiyat</th>}
                  {group.metric && <th>{group.metric}</th>}
                </tr>
              </thead>
              <tbody>
                {group.rows.map((row, i) => (
                  <tr key={i}>
                    <td>{row.name}</td>
                    <td>{num(row.trip_count)}</td>
                    <td>
                      <div className="an-cell">
                        <Meter value={row.avg_occupancy_pct} />
                        {pct(row.avg_occupancy_pct)}
                      </div>
                    </td>
                    {'price' in row && <td>{money(row.price)}</td>}
                    {'metric' in row && <td>{money(row.metric)}</td>}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </section>
  )
}

function Notes({ notes }: { notes: string[] }) {
  return notes?.length ? (
    <ul>
      {notes.map((n, i) => (
        <li key={i}>{n}</li>
      ))}
    </ul>
  ) : null
}

function ReportView({ data, latest }: { data: Report; latest?: boolean }) {
  const report = data.report
  const timestamp = new Date(data.created_at).toLocaleString('tr-TR', {
    dateStyle: 'medium',
    timeStyle: 'short',
    timeZone: 'Europe/Istanbul',
  })
  return (
    <div className="an-report">
      <div className="an-report-head">
        <span className="an-source">{data.label}</span>
        <span className="muted">
          {timestamp}
          {data.cached && ' · Önbellekten'}
        </span>
      </div>
      <p className="an-overview">{report.overview}</p>
      {latest ? (
        !!report.findings?.length && (
          <ul className="an-brief-findings">
            {report.findings.slice(0, 2).map((item, i) => (
              <li key={i}>{item}</li>
            ))}
          </ul>
        )
      ) : (
        <>
          {!!report.findings?.length && (
            <>
              <h3>Temel bulgular</h3>
              <Notes notes={report.findings} />
            </>
          )}
          {!!report.recommendations?.length && (
            <>
              <h3>Öneriler</h3>
              <div className="an-recs">
                {report.recommendations.map((r, i) => (
                  <div className="an-rec" key={i}>
                    <strong>{r.title}</strong>
                    <p>{r.reason}</p>
                  </div>
                ))}
              </div>
            </>
          )}
          {!!report.limitations?.length && (
            <>
              <h3>Sınırlamalar</h3>
              <Notes notes={report.limitations} />
            </>
          )}
        </>
      )}
    </div>
  )
}

function Latest({ boatId, boats }: { boatId: string; boats: Boat[] }) {
  const { data, error, loading, reload } = useData<Report | null>(
    '/admin/ai/reports/latest' + query({ boat_id: boatId }),
  )
  const reportBoat = data ? boats.find((b) => b.id === data.boat_id)?.name : undefined
  return (
    <aside className="an-latest">
      <div className="an-space">
        <h3>Son tekne analizi</h3>
        {!boatId && reportBoat && <span className="muted">{reportBoat}</span>}
      </div>
      {error ? (
        <Retry error={error} reload={reload} />
      ) : loading ? (
        <p role="status">Analiz yükleniyor…</p>
      ) : data ? (
        <>
          <ReportView data={data} latest />
          <p className="muted">Son rapor farklı bir dönemi kapsayabilir.</p>
        </>
      ) : (
        <p>
          Bu tekne için henüz rapor oluşturulmadı. Geçmiş turları kullanarak farklı fiyatları
          karşılaştırabilirsiniz.
        </p>
      )}
      <Link to={'/admin/forecast' + query({ boat_id: boatId })}>Tahmin ve analiz →</Link>
    </aside>
  )
}

export function Dashboard(props: Filters) {
  const [range, setRange] = useState<{ from: string; to: string }>()
  const invalid = range && (!range.from || !range.to || range.from > range.to)
  const params = query({ boat_id: props.boatId, ...range })
  const { data, error, loading, reload } = useData<Overview>(
    invalid ? null : '/admin/analytics/overview' + params,
    30000,
  )
  const dates = range ?? data?.range ?? { from: '', to: '' }
  const completed = data?.completed
  const dateParams = { boat_id: props.boatId, ...dates }
  const margin =
    completed?.revenue_kurus != null && completed.revenue_kurus > 0 && completed.profit_kurus != null
      ? (completed.profit_kurus / completed.revenue_kurus) * 100
      : null
  const presets = [
    { label: '2026 Sezonu', from: '2026-03-01', to: '2026-11-30' },
    { label: '2025 Sezonu', from: '2025-03-01', to: '2025-11-30' },
  ]
  return (
    <div className="stack an">
      <div className="page-head">
        <h1>Genel bakış</h1>
        {!invalid && data && (
          <a
            className="an-download"
            href={'/api/v1/admin/export/trips.csv' + query(dateParams)}
            download
          >
            <Download size={18} aria-hidden="true" />
            CSV indir
          </a>
        )}
      </div>
      <div className="filters">
        <BoatFilter {...props} all />
        <label>
          Başlangıç
          <input
            type="date"
            value={dates.from}
            onChange={(e) => setRange({ ...dates, from: e.target.value })}
          />
        </label>
        <label>
          Bitiş
          <input
            type="date"
            value={dates.to}
            onChange={(e) => setRange({ ...dates, to: e.target.value })}
          />
        </label>
        <div className="an-presets" role="group" aria-label="Hızlı dönem seçimi">
          {presets.map((p) => {
            const active = range?.from === p.from && range?.to === p.to
            return (
              <button
                key={p.label}
                type="button"
                aria-pressed={active}
                onClick={() => setRange({ from: p.from, to: p.to })}
              >
                {p.label}
              </button>
            )
          })}
          {range && (
            <button type="button" onClick={() => setRange(undefined)}>
              Sıfırla
            </button>
          )}
        </div>
      </div>
      {invalid ? (
        <p role="alert" className="error">
          Geçerli bir tarih aralığı seçin.
        </p>
      ) : error ? (
        <Retry error={error} reload={reload} />
      ) : loading || !data || !completed ? (
        <p role="status">Tur verileri yükleniyor…</p>
      ) : (
        <>
          <Upcoming next={data.next_trip} totals={data.upcoming} />
          <section className="panel">
            <div className="an-space">
              <h2>
                Tamamlanan turlar <span>· {num(completed.trip_count)} tur</span>
              </h2>
              <span className="an-tag an-tag-realized">Gerçekleşen · Katılım</span>
            </div>
            {!completed.trip_count ? (
              <p>Bu dönemde tamamlanan tur yok. Geçmiş bir tarih aralığı seçin.</p>
            ) : (
              <>
                <dl className="an-metrics">
                  <Metric label="Katılan kişi">
                    {num(completed.attended_passengers)} <small>/ {num(completed.capacity)}</small>
                  </Metric>
                  <Metric label="Gerçekleşen doluluk">{pct(completed.realized_occupancy_pct)}</Metric>
                  <Metric label="Gelir">{money(completed.revenue_kurus)}</Metric>
                  <Metric label="Gider">{money(completed.cost_kurus)}</Metric>
                  <Metric label="Net kâr" profit={completed.profit_kurus}>
                    {money(completed.profit_kurus)}
                    {margin != null && <small> ({pct(margin)} marj)</small>}
                  </Metric>
                </dl>
                {completed.trips_missing_costs > 0 && (
                  <p>
                    {completed.trips_missing_costs} tur için gider girilmedi.{' '}
                    <Link to={'/admin/trips' + query({ ...dateParams, status: 'completed' })}>
                      Gider ekle
                    </Link>
                  </p>
                )}
                {completed.trips_missing_attendance > 0 && (
                  <p>
                    {completed.trips_missing_attendance} turda katılım eksik.{' '}
                    <Link to={'/admin/reservations' + query(dateParams)}>Katılımı güncelle</Link>
                  </p>
                )}
                <div className="an-columns an-history">
                  <Monthly months={data.monthly ?? []} />
                  <Latest boatId={props.boatId} boats={props.boats} />
                </div>
              </>
            )}
          </section>
          {completed.trip_count > 0 && <Comparison data={data} />}
          <div className="muted an-foot">
            {data.data_origin === 'mixed' && 'Gerçek ve sentetik veriler birlikte gösteriliyor.'}
            {data.data_origin === 'synthetic' && !data.warnings?.length && 'Geçmiş veriler sentetiktir.'}
            <Notes notes={data.warnings} />
          </div>
        </>
      )}
    </div>
  )
}

function Scenarios({ data }: { data: Projection }) {
  const best = data.scenarios?.find((s) => s.label === data.best_scenario_label)
  const current = data.scenarios?.find((s) => s.is_current)
  const insufficient = data.confidence === 'insufficient' || !data.scenarios?.length
  const hasProfit = data.scenarios?.some((s) => s.expected_profit_kurus != null)
  const clampedAtReserved =
    !insufficient &&
    data.reserved_passengers > 0 &&
    data.scenarios.every((s) => s.expected_passengers === data.reserved_passengers)
  const profitDiff =
    best?.expected_profit_kurus != null && current?.expected_profit_kurus != null
      ? best.expected_profit_kurus - current.expected_profit_kurus
      : null
  return (
    <section className="panel">
      <div className="an-space">
        <h2>
          {data.boat_name}{' '}
          <span>
            · {dateLabel(data.trip_date)} · {dayNames[data.day_type]}
          </span>
        </h2>
        <span
          className={data.confidence === 'high' ? 'an-tag an-tag-realized' : 'an-tag an-tag-caution'}
        >
          Güven düzeyi · {confidence[data.confidence]}
        </span>
      </div>
      <dl className="an-metrics">
        <Metric label="Mevcut kişi başı fiyat">{money(data.current_unit_price_kurus)}</Metric>
        <Metric label="Rezervasyonlu kişi">
          {num(data.reserved_passengers)} <small>/ {num(data.capacity)}</small>
        </Metric>
        <Metric label="Benzer tur">{num(data.sample_size)}</Metric>
        {!insufficient && best && best.expected_profit_kurus != null && (
          <Metric label="En yüksek beklenen kâr" profit={best.expected_profit_kurus}>
            {money(best.expected_profit_kurus)}{' '}
            <small>
              ({best.label}
              {profitDiff != null && profitDiff > 0 ? ' · +' + money(profitDiff) : ''})
            </small>
          </Metric>
        )}
      </dl>
      {data.band_widened && (
        <p className="an-caution">Yeterli örnek bulmak için karşılaştırma aralığı genişletildi.</p>
      )}
      {clampedAtReserved && (
        <p className="an-info" role="status">
          Bu tur şimdiden {num(data.reserved_passengers)} / {num(data.capacity)} rezervasyona ulaştığı
          için benzer geçmiş günlerin beklenen talebini karşılıyor; bu nedenle tüm senaryolar mevcut
          rezervasyon tabanında sabitlendi. Farklı fiyatların etkisini incelemek için yukarıdan daha
          ileri bir tarih veya yaz sezonu günü seçebilirsiniz.
        </p>
      )}
      {insufficient ? (
        <p>Benzer tur sayısı tahmin için yetersiz. Farklı bir tarih veya tekne seçin.</p>
      ) : (
        <>
          <div className="an-history">
            <div className="an-space">
              <h3>Fiyat senaryoları</h3>
              <span className="muted">Beklenen değerler · Tur fiyatı otomatik değişmez</span>
            </div>
            <div className="an-key">
              <span>
                <i style={{ background: '#153c62' }} />
                Beklenen gelir (₺)
              </span>
              {hasProfit && (
                <span>
                  <i style={{ background: '#168174' }} />
                  Beklenen net kâr (₺)
                </span>
              )}
            </div>
            <div className="an-plot an-plot-sm">
              <ResponsiveContainer width="100%" height="100%">
                <BarChart
                  data={data.scenarios}
                  margin={{ top: 8, bottom: 0, left: 0, right: 4 }}
                  barGap={4}
                >
                  <CartesianGrid vertical={false} stroke="var(--line)" strokeDasharray="4 4" />
                  <XAxis dataKey="label" axisLine={false} tickLine={false} tickMargin={8} />
                  <YAxis
                    width={62}
                    tickLine={false}
                    axisLine={false}
                    domain={[(min: number) => Math.min(0, min), 'auto']}
                    tickFormatter={(n: number) => compact.format(n / 100)}
                  />
                  <ReferenceLine y={0} stroke="var(--line)" />
                  <Tooltip cursor={{ fill: '#eef4f8' }} formatter={(value) => money(value as Value)} />
                  <Bar
                    dataKey="expected_revenue_kurus"
                    name="Beklenen gelir"
                    fill="#153c62"
                    radius={[4, 4, 0, 0]}
                    maxBarSize={42}
                    isAnimationActive={false}
                  />
                  {hasProfit && (
                    <Bar
                      dataKey="expected_profit_kurus"
                      name="Beklenen net kâr"
                      fill="#168174"
                      radius={[4, 4, 0, 0]}
                      maxBarSize={42}
                      isAnimationActive={false}
                    />
                  )}
                </BarChart>
              </ResponsiveContainer>
            </div>
          </div>
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>Değişim</th>
                  <th>Kişi başı</th>
                  <th>Yolcu</th>
                  <th>Doluluk</th>
                  <th>Gelir</th>
                  <th>Gider</th>
                  <th>Net kâr</th>
                  <th>Örnek</th>
                </tr>
              </thead>
              <tbody>
                {data.scenarios.map((s) => (
                  <tr
                    key={s.label}
                    className={s.is_current ? 'an-current' : s === best ? 'an-best-row' : undefined}
                  >
                    <td>
                      {s.label}
                      {s === best && <span className="an-best-pill">Önerilen</span>}
                    </td>
                    <td>{money(s.unit_price_kurus)}</td>
                    <td>
                      {num(s.expected_passengers)}
                      {s.expected_passengers_p25 != null && s.expected_passengers_p75 != null && (
                        <span className="muted">
                          {' '}
                          ({num(s.expected_passengers_p25)}–{num(s.expected_passengers_p75)})
                        </span>
                      )}
                    </td>
                    <td>
                      <div className="an-cell">
                        <Meter value={s.expected_occupancy_pct} />
                        {pct(s.expected_occupancy_pct)}
                      </div>
                    </td>
                    <td>{money(s.expected_revenue_kurus)}</td>
                    <td>{money(s.expected_cost_kurus)}</td>
                    <td>
                      {s === best ? (
                        <strong>{money(s.expected_profit_kurus)}</strong>
                      ) : (
                        money(s.expected_profit_kurus)
                      )}
                    </td>
                    <td>{num(s.sample_size)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {data.scenarios.some(
            (s) => s.expected_passengers_p25 != null && s.expected_passengers_p75 != null,
          ) && (
            <p className="muted">
              Parantezde, benzer turlardaki yolcu sayılarının ortadaki %50’si gösterilir (P25–P75).
            </p>
          )}
        </>
      )}
      {!!data.matching_criteria?.length && (
        <p>
          <strong>Eşleştirme ölçütleri</strong> · {data.matching_criteria.join(' · ')}
        </p>
      )}
      <Notes notes={data.limitations} />
      {!!data.assumptions?.length && (
        <details>
          <summary>Hesaplama varsayımları</summary>
          <Notes notes={data.assumptions} />
        </details>
      )}
    </section>
  )
}

function AnalysisRequest({ boat, date }: { boat: string; date: string }) {
  const [report, setReport] = useState<Report>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  async function generate() {
    if (busy) return
    setBusy(true)
    setError('')
    try {
      setReport(await api<Report>('/admin/ai/reports', { boat_id: boat, forecast_date: date }))
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Analiz oluşturulamadı.')
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className="panel">
      <div className="an-space">
        <h2>Tur analizi</h2>
        <button className="primary" disabled={busy} onClick={generate}>
          {busy ? 'Analiz hazırlanıyor…' : 'AI analizi oluştur'}
        </button>
      </div>
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      <div aria-live="polite">
        {report ? (
          <ReportView data={report} />
        ) : (
          <p className="muted">
            Gemini yalnızca anonim tur özetlerini yorumlar. Erişim sağlanamazsa kurallı analiz
            gösterilir.
          </p>
        )}
      </div>
    </section>
  )
}

export function Forecast({ boats, boatId, setBoatId }: Filters) {
  const [search, setSearch] = useSearchParams()
  const id = boats.find((b) => b.id === search.get('boat_id'))?.id || boatId || boats[0]?.id || ''
  const minDate = today()
  const date = search.get('date') ?? minDate
  const valid = /^\d{4}-\d{2}-\d{2}$/.test(date) && date >= minDate
  const params = { boat_id: id, date }
  const nextSummerYear =
    minDate.slice(5) >= '08-01' ? Number(minDate.slice(0, 4)) + 1 : Number(minDate.slice(0, 4))
  const julyMid = `${nextSummerYear}-07-14`
  const julyEnd = `${nextSummerYear}-07-17`
  const datePresets = [
    { label: 'Bugün', value: minDate },
    { label: '+10 gün', value: shiftDate(minDate, 10) },
    { label: `Yaz hafta içi (${nextSummerYear})`, value: julyMid },
    { label: `Yaz hafta sonu (${nextSummerYear})`, value: julyEnd },
  ].filter((p) => p.value >= minDate)
  const { data, error, loading, reload } = useData<Projection>(
    id && valid ? '/admin/analytics/forecast' + query(params) : null,
  )
  return (
    <div className="stack an">
      <div className="page-head">
        <h1>Fiyat tahmini</h1>
      </div>
      {!boats.length ? (
        <p>
          Önce <Link to="/admin/boats">tekne ekleyin</Link>.
        </p>
      ) : (
        <>
          <div className="filters">
            <BoatFilter
              boats={boats}
              boatId={id}
              setBoatId={(boat) => {
                setBoatId(boat)
                setSearch({ ...params, boat_id: boat }, { replace: true })
              }}
            />
            <label>
              Tur tarihi
              <input
                type="date"
                min={minDate}
                value={date}
                onChange={(e) => setSearch({ ...params, date: e.target.value }, { replace: true })}
              />
            </label>
            <div className="an-presets" role="group" aria-label="Hızlı tarih seçimi">
              {datePresets.map((p) => (
                <button
                  key={p.label}
                  type="button"
                  aria-pressed={date === p.value}
                  onClick={() => setSearch({ ...params, date: p.value }, { replace: true })}
                >
                  {p.label}
                </button>
              ))}
            </div>
          </div>
          {!valid ? (
            <p role="alert" className="error">
              Bugün veya ileri bir tarih seçin.
            </p>
          ) : error ? (
            <div className="panel">
              <Retry error={error} reload={reload} />
              <Link to={'/admin/trips' + query(params)}>Turları kontrol et</Link>
            </div>
          ) : loading || !data ? (
            <p role="status">Fiyat senaryoları hesaplanıyor…</p>
          ) : (
            <>
              <Scenarios data={data} />
              <AnalysisRequest key={id + date} boat={id} date={date} />
            </>
          )}
        </>
      )}
    </div>
  )
}
