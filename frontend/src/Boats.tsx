import { useEffect, useRef, useState, type FormEvent } from 'react'
import QRCode from 'react-qr-code'
import { Download, Printer, Copy, Plus, ExternalLink } from 'lucide-react'
import { api, Brand, type Boat } from './shared'

// QR içeriği: backend'in mutlak booking_url'i (PUBLIC_BASE_URL ya da isteğin adresi).
// Eski backend'lerde alan yoksa panelin adresine geri düşülür.
function bookingUrl(boat: Boat) {
  return boat.booking_url || window.location.origin + boat.booking_path
}

// Basılabilir QR: sitenin canlı https adresi (ör. https://boatbi.space/book/...).
// localhost, IP adresi veya .local içeren QR başka bir telefonda açılmaz.
function isPrintableUrl(url: string) {
  try {
    const { protocol, hostname } = new URL(url)
    return (
      protocol === 'https:' &&
      hostname.includes('.') &&
      !/^[\d.]+$/.test(hostname) &&
      !hostname.startsWith('[') &&
      !/\.(local|localhost)$/.test(hostname)
    )
  } catch {
    return false
  }
}

function Pass({ boat, operatorName }: { boat: Boat; operatorName?: string }) {
  const card = useRef<HTMLElement>(null)
  const qr = useRef<HTMLDivElement>(null)
  const [note, setNote] = useState('')
  const url = bookingUrl(boat)
  useEffect(() => {
    const el = card.current
    return () => el?.classList.remove('printing')
  }, [])
  function save() {
    const svg = qr.current!.querySelector('svg')!.cloneNode(true) as SVGElement
    svg.setAttribute('xmlns', 'http://www.w3.org/2000/svg')
    const [, , width, height] = svg.getAttribute('viewBox')!.split(' ').map(Number)
    svg.setAttribute('viewBox', [-4, -4, width + 8, height + 8].join(' '))
    svg.setAttribute('width', '512')
    svg.setAttribute('height', '512')
    const background = document.createElementNS('http://www.w3.org/2000/svg', 'rect')
    for (const [key, val] of Object.entries({
      x: -4,
      y: -4,
      width: width + 8,
      height: height + 8,
      fill: 'white',
    }))
      background.setAttribute(key, String(val))
    svg.prepend(background)
    const a = document.createElement('a')
    a.href = URL.createObjectURL(new Blob([svg.outerHTML], { type: 'image/svg+xml' }))
    a.download = boat.slug + '.svg'
    a.click()
    setTimeout(() => URL.revokeObjectURL(a.href), 1000)
  }
  function print() {
    const item = card.current
    if (!item) return
    document.querySelectorAll('.pass.printing').forEach((el) => el.classList.remove('printing'))
    item.classList.add('printing')
    window.addEventListener('afterprint', () => item.classList.remove('printing'), { once: true })
    window.print()
  }
  return (
    <article className="pass" ref={card}>
      {/* Yalnız yazdırırken görünen A4 afiş: tekne başına tek sayfa. */}
      <div className="poster">
        <Brand variant="guest" />
        <h2>{boat.name}</h2>
        {operatorName && <p className="poster-operator">{operatorName}</p>}
        <div className="poster-qr">
          {/* Ortadaki amblem modüllerin bir kısmını örter; H düzeltme seviyesi bunu tolere eder. */}
          <QRCode value={url} size={512} level="H" />
          <img className="poster-qr-logo" src="/qr-emblem.png" alt="" width={600} height={600} />
        </div>
        <p className="poster-cta">
          Telefonunuzun kamerasıyla okutun · Tur tarihini seçin · Rezervasyonunuzu oluşturun
        </p>
        <p className="poster-url">{url}</p>
      </div>
      <div className="qr" ref={qr}>
        <QRCode value={url} size={128} level="M" title={boat.name + ' rezervasyon kodu'} />
      </div>
      <div className="pass-info">
        <h2>{boat.name}</h2>
        <p className="muted">
          {boat.capacity} kişi · {boat.is_active ? 'Rezervasyona açık' : 'Pasif'}
        </p>
        <a href={url} target="_blank" rel="noopener">
          {url} <ExternalLink size={14} />
        </a>
        <div className="row">
          <button
            onClick={async () => {
              try {
                await navigator.clipboard.writeText(url)
                setNote('Bağlantı kopyalandı.')
              } catch {
                setNote('Yukarıdaki bağlantıyı seçip kopyalayın.')
              }
            }}
          >
            <Copy />
            Kopyala
          </button>
          <button onClick={save}>
            <Download />
            QR indir
          </button>
          <button onClick={print}>
            <Printer />
            Yazdır
          </button>
        </div>
        <small role="status">{note}</small>
      </div>
    </article>
  )
}
export function Boats({
  boats,
  reload,
  setBoatId,
  operatorName,
}: {
  boats: Boat[]
  reload: () => void
  setBoatId: (id: string) => void
  operatorName?: string
}) {
  const draftQr = boats.find((boat) => !isPrintableUrl(bookingUrl(boat)))
  const [show, setShow] = useState(false),
    [error, setError] = useState(''),
    [busy, setBusy] = useState(false)
  async function add(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    if (busy) return
    const f = new FormData(e.currentTarget)
    setBusy(true)
    setError('')
    try {
      const b = await api<Boat>('/admin/boats', {
        name: String(f.get('name')).trim(),
        capacity: Number(f.get('capacity')),
      })
      setBoatId(b.id)
      setShow(false)
      setBusy(false)
      reload()
    } catch (e) {
      setError((e as Error).message)
      setBusy(false)
    }
  }
  return (
    <div className="stack">
      <div className="page-head">
        <h1>Tekneler</h1>
        <button className="primary" onClick={() => setShow(!show)}>
          {show ? (
            'Vazgeç'
          ) : (
            <>
              <Plus />
              Tekne ekle
            </>
          )}
        </button>
      </div>
      {show && (
        <form className="panel filters new-boat" onSubmit={add}>
          <label>
            Tekne adı
            <input name="name" minLength={2} maxLength={80} required />
          </label>
          <label>
            Kapasite
            <input type="number" name="capacity" min={1} max={500} required />
          </label>
          <button className="primary" disabled={busy}>
            Kaydet
          </button>
          {error && (
            <div className="error" role="alert">
              {error}
            </div>
          )}
        </form>
      )}
      {draftQr && (
        <div className="error qr-warning" role="alert">
          <strong>Bu QR kodları basılmaya hazır değil.</strong> QR şu an{' '}
          <code>{new URL(bookingUrl(draftQr)).origin}</code> adresini gösteriyor; telefonlar bu adrese
          ulaşamaz. Sunucuda <code>PUBLIC_BASE_URL</code> sitenin canlı adresine (ör.{' '}
          <code>https://boatbi.space</code>) ayarlanınca QR'lar kalıcı canlı adresi gösterir.
        </div>
      )}
      <section className="panel">
        {!boats.length && <p>Rezervasyon bağlantısı oluşturmak için ilk teknenizi ekleyin.</p>}
        {boats.map((b) => (
          <Pass boat={b} operatorName={operatorName} key={b.id} />
        ))}
      </section>
    </div>
  )
}
