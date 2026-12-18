import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { Check, ChevronLeft, ChevronRight, Plus, X } from 'lucide-react'
import { api, dateLabel, money, query, today, useData, type Boat } from './shared'
import './operations.css'

type Props = { boats: Boat[]; boatId: string; setBoatId: (id: string) => void }
const tripStates = { scheduled: 'Planlandı', completed: 'Tamamlandı', cancelled: 'İptal edildi' }
const bookingStates = {
  confirmed: 'Onaylandı',
  completed: 'Katıldı',
  no_show: 'Gelmedi',
  cancelled: 'İptal edildi',
}
const sources = { qr: 'QR kod', phone: 'Telefon', walk_in: 'İskele', historical: 'Geçmiş kayıt' }
const kinds = {
  weekday_discount: 'Hafta içi',
  early_booking: 'Erken rezervasyon',
  group: 'Grup',
  other: 'Diğer',
}
const costs = { fuel_kurus: 'Yakıt', food_kurus: 'Yemek', staff_kurus: 'Personel', other_kurus: 'Diğer' }
type Campaign = {
  id: string
  boat_id: string
  name: string
  kind: keyof typeof kinds
  discount_percent: number
  start_date: string
  end_date: string
}
type Trip = {
  id: string
  boat_id: string
  boat_name: string
  trip_date: string
  status: keyof typeof tripStates
  capacity: number
  reserved_passengers: number
  remaining: number
  attended_passengers: number | null
  unit_price_kurus: number
  booked_amount_kurus: number
  campaign: Pick<Campaign, 'id' | 'name' | 'discount_percent'> | null
  costs: Record<keyof typeof costs | 'total_kurus', number> | null
}
type Booking = {
  id: string
  boat_id: string
  boat_name: string
  trip_date: string
  reference: string
  status: keyof typeof bookingStates
  source: keyof typeof sources
  created_at: string
  passenger_count: number
  attended_count: number | null
  unit_price_kurus: number
  total_price_kurus: number
}

function shift(day: string, n: number) {
  const d = new Date(day + 'T00:00:00Z')
  if (!Number.isFinite(d.getTime())) return ''
  d.setUTCDate(d.getUTCDate() + n)
  return d.toISOString().slice(0, 10)
}

function Options({ values }: { values: Record<string, string> }) {
  return Object.entries(values).map(([value, label]) => (
    <option key={value} value={value}>
      {label}
    </option>
  ))
}

function BoatField({ boats, boatId, setBoatId, all }: Props & { all?: boolean }) {
  return (
    <label>
      Tekne
      <select required={!all} value={boatId} onChange={(e) => setBoatId(e.target.value)}>
        {all && <option value="">Tüm tekneler</option>}
        {boats.map((b) => (
          <option key={b.id} value={b.id}>
            {b.name}
          </option>
        ))}
      </select>
    </label>
  )
}

function useFilters(props: Props, states: Record<string, string>) {
  const [params] = useSearchParams()
  function dateParam(key: string) {
    const value = params.get(key)
    return value && /^\d{4}-\d{2}-\d{2}$/.test(value) && shift(value, 0) === value ? value : ''
  }
  const day = dateParam('date')
  const [from, setFrom] = useState(dateParam('from') || day || today())
  const [to, setTo] = useState(dateParam('to') || day || shift(today(), 29))
  const statusParam = params.get('status') || ''
  const [status, setStatus] = useState(Object.hasOwn(states, statusParam) ? statusParam : '')
  const [offset, setOffset] = useState(0)
  const [notice, setNotice] = useState('')
  const { setBoatId } = props
  const initialBoat = props.boats.find((b) => b.id === params.get('boat_id'))?.id
  useEffect(() => {
    if (initialBoat) setBoatId(initialBoat)
  }, [initialBoat, setBoatId])

  function update(changes: Partial<{ boat_id: string; from: string; to: string; status: string }>) {
    if (changes.boat_id !== undefined) setBoatId(changes.boat_id)
    if (changes.from !== undefined) setFrom(changes.from)
    if (changes.to !== undefined) setTo(changes.to)
    if (changes.status !== undefined) setStatus(changes.status)
    setOffset(0)
    setNotice('')
  }
  const error =
    !from || !to
      ? 'Başlangıç ve bitiş tarihlerini seçin.'
      : from > to
        ? 'Bitiş tarihi başlangıçtan önce olamaz.'
        : ''
  const filters = (
    <>
      <div className="filters op-filters">
        <BoatField {...props} all setBoatId={(boat_id) => update({ boat_id })} />
        <label>
          Başlangıç
          <input type="date" required value={from} onChange={(e) => update({ from: e.target.value })} />
        </label>
        <label>
          Bitiş
          <input type="date" required value={to} onChange={(e) => update({ to: e.target.value })} />
        </label>
        <label>
          Durum
          <select value={status} onChange={(e) => update({ status: e.target.value })}>
            <option value="">Tümü</option>
            <Options values={states} />
          </select>
        </label>
        <button onClick={() => update({ from: today(), to: shift(today(), 29), status: '' })}>
          Gelecek 30 gün
        </button>
      </div>
      {notice && (
        <div role="status" className="op-notice">
          <Check size={18} /> {notice}
          <button aria-label="Bildirimi kapat" onClick={() => setNotice('')}>
            <X size={17} />
          </button>
        </div>
      )}
    </>
  )
  return {
    filters,
    error,
    args: { boat_id: props.boatId, from, to, status },
    offset,
    setOffset,
    update,
    setNotice,
  }
}

function Load({ error, loading, reload }: { error: string; loading: boolean; reload?: () => void }) {
  if (error)
    return (
      <div role="alert" className="error">
        {error}{' '}
        {reload && (
          <button type="button" onClick={reload}>
            Tekrar dene
          </button>
        )}
      </div>
    )
  if (loading)
    return (
      <div role="status" className="muted">
        Yükleniyor…
      </div>
    )
  return null
}

function State({ value, label }: { value: string; label: string }) {
  return <span className={'op-state op-' + value}>{label}</span>
}

function Modal({
  title,
  action,
  disabled,
  danger,
  onClose,
  save,
  children,
}: {
  title: string
  action: string
  disabled?: boolean
  danger?: boolean
  onClose: () => void
  save: (form: FormData) => Promise<void>
  children: ReactNode
}) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    const el = dialog.current!
    el.showModal()
    return () => el.close()
  }, [])
  return (
    <dialog
      className="op-modal"
      ref={dialog}
      aria-labelledby="op-title"
      onCancel={(e) => {
        e.preventDefault()
        if (!busy) onClose()
      }}
    >
      <form
        onSubmit={async (e) => {
          e.preventDefault()
          if (busy || disabled) return
          setBusy(true)
          setError('')
          try {
            await save(new FormData(e.currentTarget))
            onClose()
          } catch (err) {
            setError(err instanceof Error ? err.message : 'Kaydedilemedi. Lütfen tekrar deneyin.')
            setBusy(false)
          }
        }}
      >
        <header>
          <h2 id="op-title">{title}</h2>
          <button type="button" disabled={busy} aria-label="Kapat" onClick={onClose}>
            <X size={19} />
          </button>
        </header>
        <fieldset disabled={busy}>{children}</fieldset>
        {error && (
          <div role="alert" className="error">
            {error}
          </div>
        )}
        <footer>
          <button type="button" disabled={busy} onClick={onClose}>
            Vazgeç
          </button>
          <button type="submit" disabled={disabled || busy} className={danger ? 'op-danger' : 'primary'}>
            {busy ? 'Kaydediliyor…' : action}
          </button>
        </footer>
      </form>
    </dialog>
  )
}

type EditorProps<T> = { close: () => void; done: (item: T) => void }

function tl(form: FormData, key: string) {
  const kurus = Math.round(Number(form.get(key)) * 100)
  if (!Number.isSafeInteger(kurus) || kurus < 0) throw new Error('Lütfen geçerli bir tutar girin.')
  return kurus
}

function CampaignEditor({
  boats,
  initial,
  close,
  done,
}: EditorProps<Campaign> & { boats: Boat[]; initial: string }) {
  const [boatId, setBoatId] = useState(initial)
  const [start, setStart] = useState(today())
  return (
    <Modal
      title="Yeni kampanya"
      action="Kampanya ekle"
      onClose={close}
      save={async (f) => {
        done(
          await api<Campaign>('/admin/campaigns', {
            boat_id: boatId,
            name: String(f.get('name')).trim(),
            kind: f.get('kind'),
            discount_percent: Number(f.get('discount')),
            start_date: start,
            end_date: f.get('end'),
          }),
        )
      }}
    >
      <BoatField boats={boats} boatId={boatId} setBoatId={setBoatId} />
      <label>
        Kampanya adı
        <input name="name" required minLength={2} maxLength={80} />
      </label>
      <div className="op-pair">
        <label>
          Tür
          <select name="kind">
            <Options values={kinds} />
          </select>
        </label>
        <label>
          İndirim (%)
          <input type="number" inputMode="numeric" name="discount" required min={0} max={100} />
        </label>
        <label>
          Başlangıç
          <input type="date" value={start} required onChange={(e) => setStart(e.target.value)} />
        </label>
        <label>
          Bitiş
          <input type="date" name="end" required min={start} />
        </label>
      </div>
      <p className="muted">Kampanyayı tura eklerken indirimli kişi başı fiyatı ayrıca girin.</p>
    </Modal>
  )
}

function TripEditor({
  boats,
  initial,
  trip,
  close,
  done,
}: EditorProps<Trip> & { boats: Boat[]; initial: string; trip?: Trip }) {
  const [boatId, setBoatId] = useState(trip?.boat_id ?? initial)
  const [date, setDate] = useState(trip?.trip_date ?? today())
  const [status, setStatus] = useState(trip?.status ?? 'scheduled')
  const [campaign, setCampaign] = useState(trip?.campaign?.id || '')
  const list = useData<Campaign[]>('/admin/campaigns' + query({ boat_id: boatId }))
  const available = (list.data ?? []).filter(
    (c) => c.boat_id === boatId && c.start_date <= date && date <= c.end_date,
  )
  const capacity = boats.find((b) => b.id === boatId)?.capacity
  const cancelling = status === 'cancelled' && trip?.status !== status
  return (
    <Modal
      title={trip ? 'Turu düzenle' : 'Yeni tur'}
      onClose={close}
      action={cancelling ? 'Turu iptal et' : trip ? 'Kaydet' : 'Tur ekle'}
      danger={cancelling}
      disabled={list.loading || !!list.error}
      save={async (f) => {
        const unit_price_kurus = tl(f, 'price')
        const campaign_id = campaign || null
        if (trip) {
          const changes = {
            ...(trip.status !== status && { status }),
            ...(trip.unit_price_kurus !== unit_price_kurus && { unit_price_kurus }),
            ...((trip.campaign?.id ?? null) !== campaign_id && { campaign_id }),
          }
          if (Object.keys(changes).length)
            done(await api<Trip>('/admin/trips/' + trip.id, changes, 'PATCH'))
        } else {
          done(
            await api<Trip>('/admin/trips', {
              boat_id: boatId,
              trip_date: date,
              capacity: Number(f.get('capacity')),
              unit_price_kurus,
              campaign_id,
            }),
          )
        }
      }}
    >
      {trip ? (
        <>
          <strong>
            {trip.boat_name} · {dateLabel(date)} · {trip.capacity} kişilik
          </strong>
          <label>
            Tur durumu
            <select value={status} onChange={(e) => setStatus(e.target.value as Trip['status'])}>
              <Options values={tripStates} />
            </select>
          </label>
        </>
      ) : (
        <>
          <BoatField
            boats={boats}
            boatId={boatId}
            setBoatId={(id) => {
              setBoatId(id)
              setCampaign('')
            }}
          />
          <div className="op-pair">
            <label>
              Tur tarihi
              <input
                type="date"
                min={today()}
                required
                value={date}
                onChange={(e) => {
                  setDate(e.target.value)
                  setCampaign('')
                }}
              />
            </label>
            <label>
              Kapasite
              <input
                type="number"
                inputMode="numeric"
                name="capacity"
                required
                min={1}
                max={capacity}
                key={boatId}
                defaultValue={capacity}
              />
            </label>
          </div>
        </>
      )}
      <Load {...list} />
      <label>
        Kampanya
        <select value={campaign} onChange={(e) => setCampaign(e.target.value)}>
          <option value="">Kampanyasız</option>
          {trip?.campaign && !available.some((c) => c.id === trip.campaign?.id) && (
            <option value={trip.campaign.id}>{trip.campaign.name}</option>
          )}
          {available.map((c) => (
            <option key={c.id} value={c.id}>
              {c.name} · %{c.discount_percent}
            </option>
          ))}
        </select>
      </label>
      <label>
        Kişi başı son fiyat (TL)
        <input
          name="price"
          type="number"
          inputMode="decimal"
          required
          min="0.01"
          step="0.01"
          defaultValue={trip ? trip.unit_price_kurus / 100 : undefined}
        />
      </label>
      <p className="muted">
        {campaign && 'İndirimi fiyata dahil edin. '}
        {trip && 'Mevcut rezervasyonların fiyatı değişmez.'}
      </p>
      {cancelling && (
        <label className="op-check">
          <input required type="checkbox" /> Turu iptal etmeyi onaylıyorum.
        </label>
      )}
    </Modal>
  )
}

function CostEditor({ trip, close, done }: EditorProps<Trip> & { trip: Trip }) {
  return (
    <Modal
      title={trip.costs ? 'Giderleri düzenle' : 'Gider ekle'}
      action="Giderleri kaydet"
      onClose={close}
      save={async (f) => {
        const values = Object.fromEntries(Object.keys(costs).map((key) => [key, tl(f, key)]))
        done(await api<Trip>('/admin/trips/' + trip.id, { costs: values }, 'PATCH'))
      }}
    >
      <strong>
        {trip.boat_name} · {dateLabel(trip.trip_date)}
      </strong>
      <div className="op-pair">
        {(Object.keys(costs) as (keyof typeof costs)[]).map((key) => (
          <label key={key}>
            {costs[key]} (TL)
            <input
              name={key}
              type="number"
              min={0}
              step="0.01"
              inputMode="decimal"
              required
              defaultValue={trip.costs ? trip.costs[key] / 100 : undefined}
            />
          </label>
        ))}
      </div>
      <p className="muted">
        Harcama yapmadığınız kalemlere 0 girin. Tutarları henüz bilmiyorsanız kaydı daha sonra
        tamamlayın.
      </p>
    </Modal>
  )
}

function activeBoats({ boats, boatId }: Props) {
  const active = boats.filter((b) => b.is_active)
  return { boats: active, initial: active.find((b) => b.id === boatId)?.id ?? active[0]?.id ?? '' }
}

const pageSize = 25
function Pager({
  total,
  offset,
  setOffset,
}: {
  total: number
  offset: number
  setOffset: (value: number) => void
}) {
  if (!offset && total <= pageSize) return null
  return (
    <div className="op-pages">
      <span>
        {offset < total && offset + 1 + '–' + Math.min(offset + pageSize, total) + ' / '}
        {total} kayıt
      </span>
      <button
        aria-label="Önceki sayfa"
        onClick={() => setOffset(Math.max(0, offset - pageSize))}
        disabled={!offset}
      >
        <ChevronLeft size={18} />
      </button>
      <button
        aria-label="Sonraki sayfa"
        onClick={() => setOffset(offset + pageSize)}
        disabled={offset + pageSize >= total}
      >
        <ChevronRight size={18} />
      </button>
    </div>
  )
}

export function Trips(props: Props) {
  const { filters, args, error, update, setNotice, offset, setOffset } = useFilters(props, tripStates)
  const [edit, setEdit] = useState<
    { type: 'trip'; trip?: Trip } | { type: 'cost'; trip: Trip } | { type: 'campaign' }
  >()
  const trips = useData<Trip[]>(error ? null : '/admin/trips' + query(args))
  const campaigns = useData<Campaign[]>('/admin/campaigns' + query({ boat_id: props.boatId }))
  const active = activeBoats(props)
  const close = () => setEdit(undefined)
  function done(t: Trip) {
    if (edit?.type === 'trip' && !edit.trip) {
      update({ boat_id: t.boat_id, from: t.trip_date, to: shift(t.trip_date, 29), status: '' })
    } else if (args.status && args.status !== t.status && offset && trips.data?.length === offset + 1) {
      setOffset(offset - pageSize)
    }
    setNotice(t.boat_name + ' · ' + dateLabel(t.trip_date) + ' turu kaydedildi.')
    trips.reload()
  }

  return (
    <div className="stack op-page">
      <div className="page-head">
        <h1>Turlar</h1>
        {active.initial ? (
          <div className="row">
            <button onClick={() => setEdit({ type: 'campaign' })}>Kampanya ekle</button>
            <button className="primary" onClick={() => setEdit({ type: 'trip' })}>
              <Plus size={17} />
              Tur ekle
            </button>
          </div>
        ) : (
          <Link to="/admin/boats">Önce tekne ekleyin</Link>
        )}
      </div>
      {filters}
      <section className="panel op-list">
        <Load
          error={error || trips.error}
          loading={trips.loading}
          reload={error ? undefined : trips.reload}
        />
        {!error && !trips.error && !trips.loading && (
          <>
            {!trips.data?.length ? (
              <p className="muted">
                Bu aralıkta tur bulunamadı. Tarihleri değiştirin veya yeni bir tur ekleyin.
              </p>
            ) : (
              <div className="table-wrap">
                <table aria-label="Turlar">
                  <thead>
                    <tr>
                      <th>Tur tarihi</th>
                      <th>Durum</th>
                      <th>Ayrılan / Kapasite</th>
                      <th>Kişi başı</th>
                      <th>Gider</th>
                      <th>İşlem</th>
                    </tr>
                  </thead>
                  <tbody>
                    {trips.data.slice(offset, offset + pageSize).map((t) => (
                      <tr key={t.id}>
                        <td>
                          <strong>{dateLabel(t.trip_date)}</strong>
                          <small>{t.boat_name}</small>
                        </td>
                        <td>
                          <State value={t.status} label={tripStates[t.status]} />
                        </td>
                        <td data-label="Ayrılan / Kapasite">
                          <Link
                            title="Rezervasyonları gör"
                            to={'/admin/reservations' + query({ boat_id: t.boat_id, date: t.trip_date })}
                          >
                            {t.reserved_passengers} / {t.capacity}
                          </Link>
                          {t.status === 'scheduled' && (
                            <small>{t.remaining ? t.remaining + ' boş yer' : 'Dolu'}</small>
                          )}
                          {t.status === 'completed' && (
                            <small>
                              {t.attended_passengers == null
                                ? 'Katılım girilmedi'
                                : t.attended_passengers + ' katıldı'}
                            </small>
                          )}
                        </td>
                        <td data-label="Kişi başı">
                          {money(t.unit_price_kurus)}
                          {t.campaign && <small>{t.campaign.name}</small>}
                        </td>
                        <td data-label="Gider">
                          <button className="op-link" onClick={() => setEdit({ type: 'cost', trip: t })}>
                            {t.costs ? money(t.costs.total_kurus) : 'Gider ekle'}
                          </button>
                        </td>
                        <td>
                          <button onClick={() => setEdit({ type: 'trip', trip: t })}>Düzenle</button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            <Pager offset={offset} setOffset={setOffset} total={trips.data?.length ?? 0} />
          </>
        )}
      </section>
      <section className="panel op-campaigns">
        <h2>Kampanyalar</h2>
        <Load {...campaigns} />
        {!campaigns.error &&
          !campaigns.loading &&
          (campaigns.data?.length ? (
            campaigns.data.map((c) => (
              <div key={c.id}>
                <span>
                  <strong>{c.name}</strong>
                  <small>
                    {props.boats.find((b) => b.id === c.boat_id)?.name} · {kinds[c.kind]}
                  </small>
                </span>
                <span>
                  {dateLabel(c.start_date)} – {dateLabel(c.end_date)}
                </span>
                <strong>%{c.discount_percent}</strong>
              </div>
            ))
          ) : (
            <p className="muted">
              Henüz kampanya yok. Kampanya ekledikten sonra turu düzenleyerek seçebilirsiniz.
            </p>
          ))}
      </section>
      {edit?.type === 'campaign' && (
        <CampaignEditor
          {...active}
          close={close}
          done={(c) => {
            update({ boat_id: c.boat_id })
            setNotice(c.name + ' kaydedildi. Uygulamak için turu düzenleyin.')
            campaigns.reload()
          }}
        />
      )}
      {edit?.type === 'trip' && <TripEditor {...active} trip={edit.trip} done={done} close={close} />}
      {edit?.type === 'cost' && <CostEditor trip={edit.trip} done={done} close={close} />}
    </div>
  )
}

function NewBooking({
  boats,
  initial,
  start,
  close,
  done,
}: EditorProps<Booking> & {
  boats: Boat[]
  initial: string
  start: string
}) {
  const [boatId, setBoatId] = useState(initial)
  const [from, setFrom] = useState(start >= today() ? start : today())
  const [tripId, setTripId] = useState('')
  const [count, setCount] = useState('1')
  const to = from ? shift(from, 30) : ''
  const trips = useData<Trip[]>(
    from ? '/admin/trips' + query({ boat_id: boatId, from, to, status: 'scheduled' }) : null,
  )
  const options = trips.data ?? []
  const trip = tripId ? options.find((t) => t.id === tripId) : options.find((t) => t.remaining > 0)
  return (
    <Modal
      title="Yeni rezervasyon"
      action="Rezervasyon ekle"
      onClose={close}
      disabled={!trip?.remaining}
      save={async (f) => {
        if (!trip) return
        try {
          done(
            await api<Booking>('/admin/reservations', {
              trip_id: trip.id,
              passenger_count: Number(count),
              source: f.get('source'),
            }),
          )
        } catch (error) {
          setTripId(trip.id)
          trips.reload()
          throw error
        }
      }}
    >
      <div className="op-pair">
        <BoatField
          boats={boats}
          boatId={boatId}
          setBoatId={(v) => {
            setBoatId(v)
            setTripId('')
          }}
        />
        <label>
          İlk tarih
          <input
            type="date"
            value={from}
            min={today()}
            required
            onChange={(e) => {
              setFrom(e.target.value)
              setTripId('')
            }}
          />
        </label>
      </div>
      <Load {...trips} />
      {from &&
        !trips.loading &&
        !trips.error &&
        (options.length ? (
          <label>
            Tur tarihi
            <select required value={trip?.id || ''} onChange={(e) => setTripId(e.target.value)}>
              <option value="" disabled>
                Tur seçin
              </option>
              {options.map((t) => (
                <option key={t.id} value={t.id} disabled={!t.remaining}>
                  {dateLabel(t.trip_date)} · {t.remaining ? t.remaining + ' boş yer' : 'Dolu'} ·{' '}
                  {money(t.unit_price_kurus)}
                </option>
              ))}
            </select>
          </label>
        ) : (
          <p className="muted">
            {dateLabel(to)} tarihine kadar planlanmış tur yok. Başka bir tarih veya tekne seçin.
          </p>
        ))}
      <div className="op-pair">
        <label>
          Kaynak
          <select name="source">
            <option value="phone">Telefon</option>
            <option value="walk_in">İskele</option>
          </select>
        </label>
        <label>
          Kişi sayısı
          <input
            type="number"
            value={count}
            min={1}
            max={Math.min(20, trip?.remaining ?? 20)}
            required
            inputMode="numeric"
            onChange={(e) => setCount(e.target.value)}
          />
        </label>
      </div>
      {trip && (
        <div className="op-summary">
          <span>
            {money(trip.unit_price_kurus)} × {count || '…'} kişi
          </span>
          <strong>{Number(count) > 0 && money(trip.unit_price_kurus * Number(count))}</strong>
        </div>
      )}
      <p className="muted">Kayıt anındaki tur fiyatı geçerlidir. Ödeme alınmaz.</p>
    </Modal>
  )
}

function BookingEditor({ booking: b, close, done }: EditorProps<Booking> & { booking: Booking }) {
  const [cancel, setCancel] = useState(false)
  const [attended, setAttended] = useState(String(b.attended_count ?? b.passenger_count))
  const created = new Date(b.created_at).toLocaleString('tr-TR', {
    timeZone: 'Europe/Istanbul',
    dateStyle: 'medium',
    timeStyle: 'short',
  })
  return (
    <Modal
      title={b.reference}
      onClose={close}
      action={cancel ? 'İptali onayla' : 'Katılımı kaydet'}
      danger={cancel}
      save={async () => {
        done(
          await api<Booking>(
            '/admin/reservations/' + b.id,
            cancel ? { status: 'cancelled' } : { attended_count: Number(attended) },
            'PATCH',
          ),
        )
      }}
    >
      <div>
        <strong>
          {b.boat_name} · {dateLabel(b.trip_date)}
        </strong>
        <small>
          Kaydedildi · {created} · {sources[b.source]}
        </small>
      </div>
      <div className="op-summary">
        <span>
          {money(b.unit_price_kurus)} × {b.passenger_count} kişi
        </span>
        <strong>{money(b.total_price_kurus)}</strong>
      </div>
      {cancel ? (
        <>
          <p>
            Rezervasyon iptal edilecek ve {b.passenger_count} kişilik yer açılacak. Bu işlem geri
            alınamaz.
          </p>
          <button type="button" onClick={() => setCancel(false)}>
            Katılım bilgisine dön
          </button>
        </>
      ) : (
        <>
          <label>
            Katılan kişi sayısı
            <input
              type="number"
              inputMode="numeric"
              min={0}
              max={b.passenger_count}
              required
              value={attended}
              onChange={(e) => setAttended(e.target.value)}
            />
          </label>
          <p className="muted">Hiç kimse katılmadıysa 0 girin. Bu kayıt “Gelmedi” olarak işaretlenir.</p>
          {b.status === 'confirmed' && (
            <button type="button" className="op-cancel" onClick={() => setCancel(true)}>
              Rezervasyonu iptal et
            </button>
          )}
        </>
      )}
    </Modal>
  )
}

export function Reservations(props: Props) {
  const { filters, args, error, update, setNotice, offset, setOffset } = useFilters(props, bookingStates)
  const [edit, setEdit] = useState<Booking | 'new'>()
  const bookings = useData<Booking[]>(
    error
      ? null
      : '/admin/reservations' +
          query({
            ...args,
            limit: String(pageSize),
            offset: String(offset),
          }),
  )
  const active = activeBoats(props)
  const close = () => setEdit(undefined)
  function done(b: Booking) {
    if (edit === 'new') update({ from: b.trip_date, to: b.trip_date, boat_id: b.boat_id, status: '' })
    else if (args.status && b.status !== args.status && offset && bookings.data?.length === 1)
      setOffset(offset - pageSize)
    setNotice(
      b.reference +
        ' · ' +
        bookingStates[b.status] +
        ' · ' +
        b.boat_name +
        ' · ' +
        dateLabel(b.trip_date),
    )
    bookings.reload()
  }
  return (
    <div className="stack op-page">
      <div className="page-head">
        <h1>Rezervasyonlar</h1>
        {active.initial ? (
          <button className="primary" onClick={() => setEdit('new')}>
            <Plus size={17} />
            Rezervasyon ekle
          </button>
        ) : (
          <Link to="/admin/boats">Önce tekne ekleyin</Link>
        )}
      </div>
      {filters}
      <section className="panel op-list">
        <Load
          error={error || bookings.error}
          loading={bookings.loading}
          reload={error ? undefined : bookings.reload}
        />
        {!error && !bookings.error && !bookings.loading && (
          <>
            {!bookings.data?.length ? (
              <p className="muted">
                Bu filtrelerle rezervasyon bulunamadı. Tur tarihlerini değiştirin veya rezervasyon
                ekleyin.
              </p>
            ) : (
              <div className="table-wrap">
                <table aria-label="Rezervasyonlar">
                  <thead>
                    <tr>
                      <th>Tur tarihi</th>
                      <th>Rezervasyon</th>
                      <th>Kişi</th>
                      <th>Katılım</th>
                      <th>Tutar</th>
                      <th>Durum</th>
                      <th>İşlem</th>
                    </tr>
                  </thead>
                  <tbody>
                    {bookings.data.map((b) => (
                      <tr key={b.id}>
                        <td>
                          <strong>{dateLabel(b.trip_date)}</strong>
                          <small>{b.boat_name}</small>
                        </td>
                        <td>
                          <code>{b.reference}</code>
                          <small>{sources[b.source]}</small>
                        </td>
                        <td data-label="Kişi">{b.passenger_count}</td>
                        <td data-label="Katılım">
                          {b.status === 'cancelled' ? '—' : (b.attended_count ?? 'Girilmedi')}
                        </td>
                        <td data-label="Tutar">{money(b.total_price_kurus)}</td>
                        <td>
                          <State value={b.status} label={bookingStates[b.status]} />
                        </td>
                        <td>
                          {b.status !== 'cancelled' && <button onClick={() => setEdit(b)}>Yönet</button>}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            <Pager
              offset={offset}
              setOffset={setOffset}
              total={bookings.meta?.total ?? bookings.data?.length ?? 0}
            />
          </>
        )}
      </section>
      {edit === 'new' ? (
        <NewBooking {...active} start={args.from} done={done} close={close} />
      ) : (
        edit && <BookingEditor booking={edit} done={done} close={close} />
      )}
    </div>
  )
}
