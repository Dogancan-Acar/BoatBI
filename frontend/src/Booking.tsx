import { useEffect, useRef, useState } from 'react'
import { useParams } from 'react-router-dom'
import {
  Check,
  ChevronLeft,
  ChevronRight,
  LoaderCircle,
  Minus,
  Plus,
  Tag,
  UsersRound,
} from 'lucide-react'
import { api, ApiError, Brand, money, useData } from './shared'
import './booking.css'

type PublicBoat = { name: string; slug: string; operator_name: string; capacity: number }
type Trip = {
  trip_id: string
  trip_date: string
  unit_price_kurus: number
  remaining: number
  campaign: { name: string; discount_percent: number } | null
}
type Receipt = {
  reference: string
  boat_name: string
  trip_date: string
  passenger_count: number
  unit_price_kurus: number
  total_price_kurus: number
}

const fullDate = new Intl.DateTimeFormat('tr-TR', { dateStyle: 'full', timeZone: 'UTC' })
const shortDate = new Intl.DateTimeFormat('tr-TR', { day: 'numeric', month: 'short', timeZone: 'UTC' })
const weekday = new Intl.DateTimeFormat('tr-TR', { weekday: 'short', timeZone: 'UTC' })

export function Booking() {
  const { slug = '' } = useParams()
  const [visit, setVisit] = useState(0)
  return (
    <main className="booking">
      <header className="booking-header">
        <Brand variant="guest" />
        <span>Demo rezervasyon</span>
      </header>
      <BookingPage key={slug + '/' + visit} slug={slug} restart={() => setVisit((n) => n + 1)} />
    </main>
  )
}

function BookingPage({ slug, restart }: { slug: string; restart: () => void }) {
  const path = '/public/boats/' + encodeURIComponent(slug)
  const boat = useData<PublicBoat>(path)
  const trips = useData<Trip[]>(path + '/trips')
  const [receipt, setReceipt] = useState<Receipt>()
  if (receipt) return <Confirmation receipt={receipt} restart={restart} />
  if (boat.error || trips.error)
    return (
      <section className="booking-message">
        <h1>Tur bilgileri alınamadı</h1>
        <p role="alert">{boat.error || trips.error}</p>
        <button onClick={restart}>Tekrar dene</button>
      </section>
    )
  if (!boat.data || trips.loading)
    return (
      <p role="status" className="booking-message">
        Turlar yükleniyor…
      </p>
    )

  const { name, operator_name, capacity } = boat.data
  return (
    <div className="booking-layout">
      <section className="booking-boat">
        {slug === 'prenses-mirac' && <img src="/mirac.jpg" alt="" width={702} height={468} />}
        <div>
          <h1>{name}</h1>
          <p>{operator_name}</p>
          <span>
            <UsersRound size={17} aria-hidden /> {capacity} kişilik tekne
          </span>
        </div>
      </section>
      <Reservation initial={trips.data ?? []} onSuccess={setReceipt} restart={restart} />
    </div>
  )
}

function TripDates({
  trips,
  selected,
  choose,
  busy,
}: {
  trips: Trip[]
  selected?: Trip
  choose: (t: Trip) => void
  busy: boolean
}) {
  const rail = useRef<HTMLDivElement>(null)
  const [left, setLeft] = useState(false)
  const [right, setRight] = useState(false)

  function checkScroll() {
    const el = rail.current
    if (!el) return
    setLeft(el.scrollLeft > 1)
    setRight(el.scrollWidth - el.clientWidth - el.scrollLeft > 1)
  }
  useEffect(() => {
    const el = rail.current!
    const active = el.querySelector<HTMLButtonElement>('[aria-pressed="true"]')
    if (active) el.scrollLeft = active.offsetLeft
    const resize = new ResizeObserver(checkScroll)
    resize.observe(el)
    return () => resize.disconnect()
  }, [])
  function move(direction: number) {
    const el = rail.current!
    el.scrollBy({ left: direction * (el.clientWidth - 60) })
  }
  return (
    <>
      <div className="booking-line">
        <h2 id="trip-date">Tur tarihi</h2>
        {(left || right) && (
          <div className="booking-arrows">
            <button aria-label="Önceki günler" disabled={!left} onClick={() => move(-1)}>
              <ChevronLeft />
            </button>
            <button aria-label="Sonraki günler" disabled={!right} onClick={() => move(1)}>
              <ChevronRight />
            </button>
          </div>
        )}
      </div>
      <div
        ref={rail}
        role="group"
        aria-labelledby="trip-date"
        className="booking-dates"
        onScroll={checkScroll}
      >
        {trips.map((t) => {
          const date = new Date(t.trip_date)
          return (
            <button
              key={t.trip_id}
              disabled={busy || !t.remaining}
              aria-pressed={t.trip_id === selected?.trip_id}
              onClick={(e) => {
                choose(t)
                e.currentTarget.scrollIntoView({ block: 'nearest', inline: 'nearest' })
              }}
            >
              {weekday.format(date)}
              <strong>{shortDate.format(date)}</strong>
              <span>{t.remaining ? t.remaining + ' yer' : 'Dolu'}</span>
            </button>
          )
        })}
      </div>
    </>
  )
}

function Reservation({
  initial,
  onSuccess,
  restart,
}: {
  initial: Trip[]
  onSuccess: (receipt: Receipt) => void
  restart: () => void
}) {
  const [trips, setTrips] = useState(initial)
  const [selectedId, setSelectedId] = useState(initial.find((t) => t.remaining > 0)?.trip_id)
  const [count, setCount] = useState(1)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [previousPrice, setPreviousPrice] = useState<number>()
  const trip = trips.find((t) => t.trip_id === selectedId)
  const available = trips.some((t) => t.remaining > 0)
  const changed = previousPrice != null

  function choose(t: Trip) {
    if (t === trip) return
    setSelectedId(t.trip_id)
    setPreviousPrice(undefined)
    setError('')
  }
  function revise(t: Trip, update: Partial<Trip>) {
    setTrips((list) => list.map((item) => (item === t ? { ...item, ...update } : item)))
  }

  async function submit() {
    if (!trip || busy || count > trip.remaining) return
    setBusy(true)
    setError('')
    setPreviousPrice(undefined)
    try {
      const receipt = await api<Receipt>('/public/reservations', {
        trip_id: trip.trip_id,
        passenger_count: count,
        quoted_unit_price_kurus: trip.unit_price_kurus,
      })
      onSuccess(receipt)
    } catch (err) {
      if (err instanceof ApiError && !['network', 'internal'].includes(err.code)) {
        const price = err.details?.current_unit_price_kurus
        const remaining = err.details?.remaining
        if (err.code === 'price_changed' && typeof price === 'number') {
          setPreviousPrice(trip.unit_price_kurus)
          revise(trip, { unit_price_kurus: price, campaign: null })
        } else if (err.code === 'capacity_exceeded' && typeof remaining === 'number' && remaining > 0) {
          revise(trip, { remaining })
        } else if (['capacity_exceeded', 'trip_unavailable', 'not_found'].includes(err.code)) {
          // Never move the booking to another day without the passenger's choice.
          setTrips((list) =>
            err.code === 'capacity_exceeded'
              ? list.map((item) => (item === trip ? { ...item, remaining: 0 } : item))
              : list.filter((item) => item !== trip),
          )
          setSelectedId(undefined)
          setError('Seçtiğiniz gün artık müsait değil.')
        } else {
          setError(err.message)
        }
      } else {
        setError('Rezervasyon doğrulanamadı. Tekrar işlem yapmadan önce işletmeyle görüşün.')
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="booking-form">
      {trips.length > 0 && <TripDates trips={trips} busy={busy} selected={trip} choose={choose} />}
      {!trip ? (
        <div className="booking-empty" role="status">
          {error && <p>{error}</p>}
          <p>
            {available ? 'Lütfen başka bir gün seçin.' : 'Önümüzdeki 14 gün için müsait tur bulunmuyor.'}
          </p>
          <button onClick={restart}>Müsaitliği yenile</button>
        </div>
      ) : (
        <>
          <div className="booking-price">
            <div className="booking-line">
              <span>Kişi başı</span>
              <strong>{money(trip.unit_price_kurus)}</strong>
            </div>
            {trip.campaign && (
              <p>
                <Tag size={15} aria-hidden /> {trip.campaign.name} · %{trip.campaign.discount_percent}{' '}
                indirim dahil
              </p>
            )}
          </div>
          <div className="booking-line booking-count">
            <h2>Kişi sayısı</h2>
            <div>
              <button
                aria-label="Kişi sayısını azalt"
                disabled={busy || count <= 1}
                onClick={() => setCount(count - 1)}
              >
                <Minus />
              </button>
              <output aria-label="Kişi sayısı">{count}</output>
              <button
                aria-label="Kişi sayısını artır"
                disabled={busy || count >= Math.min(20, trip.remaining)}
                onClick={() => setCount(count + 1)}
              >
                <Plus />
              </button>
            </div>
          </div>
          <div className="booking-checkout">
            <div className="booking-line">
              <time dateTime={trip.trip_date}>{fullDate.format(new Date(trip.trip_date))}</time>
              <span>
                {count} × {money(trip.unit_price_kurus)}
              </span>
            </div>
            {changed && (
              <p role="alert">
                Kişi başı fiyat {money(previousPrice)} yerine {money(trip.unit_price_kurus)} oldu. Yeni
                fiyatı onaylıyor musunuz?
              </p>
            )}
            {count > trip.remaining && (
              <p role="alert">
                Yalnızca {trip.remaining} yer kaldı. Kişi sayısını azaltın veya başka bir gün seçin.
              </p>
            )}
            {error && <p role="alert">{error}</p>}
            <button
              className="primary"
              disabled={busy || count > trip.remaining}
              aria-busy={busy}
              onClick={submit}
            >
              {busy && <LoaderCircle size={18} aria-hidden />}
              {changed ? 'Onayla ve rezervasyon yap' : count + ' kişi için rezervasyon yap'} ·{' '}
              {money(trip.unit_price_kurus * count)}
            </button>
            <small>Bu demo rezervasyonda ödeme alınmaz.</small>
          </div>
        </>
      )}
    </section>
  )
}

function Confirmation({ receipt, restart }: { receipt: Receipt; restart: () => void }) {
  const heading = useRef<HTMLHeadingElement>(null)
  useEffect(() => {
    heading.current?.focus()
  }, [])
  return (
    <section className="booking-message booking-confirmed">
      <Check aria-hidden size={38} color="var(--green)" />
      <h1 ref={heading} tabIndex={-1}>
        Rezervasyonunuz onaylandı
      </h1>
      <p>Rezervasyon kodunuzu saklayın.</p>
      <code>{receipt.reference}</code>
      <dl>
        <div>
          <dt>Tekne</dt>
          <dd>{receipt.boat_name}</dd>
        </div>
        <div>
          <dt>Tur tarihi</dt>
          <dd>{fullDate.format(new Date(receipt.trip_date))}</dd>
        </div>
        <div>
          <dt>Kişi sayısı</dt>
          <dd>
            {receipt.passenger_count} × {money(receipt.unit_price_kurus)}
          </dd>
        </div>
        <div>
          <dt>Toplam</dt>
          <dd>{money(receipt.total_price_kurus)}</dd>
        </div>
      </dl>
      <p>Ödeme alınmamıştır.</p>
      <button onClick={restart}>Yeni rezervasyon yap</button>
    </section>
  )
}
