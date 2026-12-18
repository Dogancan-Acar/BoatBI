import { lazy, Suspense, useEffect, useState, type FormEvent } from 'react'
import { createRoot } from 'react-dom/client'
import {
  BrowserRouter,
  Routes,
  Route,
  Navigate,
  NavLink,
  useLocation,
  useNavigate,
} from 'react-router-dom'
import { ArrowRight, Building2, Check, Eye, EyeOff, LogOut, Menu, X } from 'lucide-react'
import { api, ApiError, Brand, useData, type Boat } from './shared'
import '@fontsource/ibm-plex-sans/latin-400.css'
import '@fontsource/ibm-plex-sans/latin-ext-400.css'
import '@fontsource/ibm-plex-sans/latin-500.css'
import '@fontsource/ibm-plex-sans/latin-ext-500.css'
import '@fontsource/ibm-plex-sans/latin-600.css'
import '@fontsource/ibm-plex-sans/latin-ext-600.css'
import '@fontsource/ibm-plex-mono/latin-500.css'
import './base.css'
import { Boats } from './Boats'
const Dashboard = lazy(() => import('./Analytics').then((m) => ({ default: m.Dashboard })))
const Forecast = lazy(() => import('./Analytics').then((m) => ({ default: m.Forecast })))
const Trips = lazy(() => import('./Operations').then((m) => ({ default: m.Trips })))
const Reservations = lazy(() => import('./Operations').then((m) => ({ default: m.Reservations })))
const Import = lazy(() => import('./Import').then((m) => ({ default: m.Import })))
const Booking = lazy(() => import('./Booking').then((m) => ({ default: m.Booking })))
const links = [
  ['', 'Genel bakış'],
  ['/boats', 'Tekneler'],
  ['/trips', 'Turlar'],
  ['/reservations', 'Rezervasyonlar'],
  ['/forecast', 'Tahmin'],
  ['/import', 'Veri yükle'],
]
type Session = { username: string; operator: { name: string } }
function Login() {
  const [busy, setBusy] = useState(false),
    [error, setError] = useState(''),
    [show, setShow] = useState(false)
  const nav = useNavigate()
  async function login(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    if (busy) return
    setBusy(true)
    setError('')
    try {
      await api('/admin/login', Object.fromEntries(new FormData(e.currentTarget)))
      nav('/admin', { replace: true })
    } catch (e) {
      setError((e as Error).message)
      setBusy(false)
    }
  }
  return (
    <main className="login">
      <div className="welcome">
        <aside className="welcome-intro">
          <div>
            <span className="welcome-eyebrow">Fethiye · Günlük Tur İşletmeleri</span>
            <h2>Tekne turu karar destek ve QR rezervasyon platformu</h2>
            <p>
              Her işletme kendi teknesini, rezervasyonlarını, giderlerini ve fiyat senaryolarını
              yalıtılmış panelinde yönetir.
            </p>
          </div>
          <ul className="welcome-points">
            <li>
              <Check size={17} aria-hidden="true" />
              <span>Her tekneye kalıcı QR kod ve mobil rezervasyon akışı</span>
            </li>
            <li>
              <Check size={17} aria-hidden="true" />
              <span>Yaklaşan beklenen doluluk ile tamamlanan gelir ve net kâr ayrımı</span>
            </li>
            <li>
              <Check size={17} aria-hidden="true" />
              <span>Geçmiş turlara dayalı fiyat senaryoları ve kurallı / AI analiz</span>
            </li>
          </ul>
          <span className="welcome-foot">BootIQ · Boat Intelligence</span>
        </aside>
        <form onSubmit={login} className="stack">
          <Brand />
          <div>
            <h1>İşletme girişi</h1>
            <p className="muted">İşletme hesabınızla giriş yaparak kendi filonuzu yönetin.</p>
          </div>
          <label>
            Kullanıcı adı
            <input autoComplete="username" name="username" required />
          </label>
          <label>
            Parola
            <span className="secret">
              <input
                autoComplete="current-password"
                name="password"
                type={show ? 'text' : 'password'}
                required
              />
              <button
                type="button"
                aria-label={show ? 'Parolayı gizle' : 'Parolayı göster'}
                onClick={() => setShow(!show)}
              >
                {show ? <EyeOff /> : <Eye />}
              </button>
            </span>
          </label>
          {error && (
            <div role="alert" className="error">
              {error}
            </div>
          )}
          <button className="primary" disabled={busy}>
            {busy ? 'Giriş yapılıyor…' : 'Giriş yap'} <ArrowRight size={18} />
          </button>
          <small className="muted">BootIQ · Demo ortamı · Geçmiş tur verileri sentetiktir.</small>
        </form>
      </div>
    </main>
  )
}
const loading = (
  <div className="pending" role="status">
    Yükleniyor…
  </div>
)
function Admin() {
  const nav = useNavigate(),
    loc = useLocation()
  const [open, setOpen] = useState(false),
    [boatId, setBoatId] = useState(''),
    [error, setError] = useState('')
  useEffect(() => {
    const expire = () => nav('/admin/login', { replace: true })
    window.addEventListener('session-expired', expire)
    return () => window.removeEventListener('session-expired', expire)
  }, [nav])
  useEffect(() => {
    setOpen(false)
    setError('')
    window.scrollTo(0, 0)
  }, [loc.pathname])
  const me = useData<Session>('/admin/me')
  const fleet = useData<Boat[]>(me.data ? '/admin/boats' : null)
  const props = { boats: fleet.data ?? [], boatId, setBoatId }
  async function logout() {
    setError('')
    try {
      await api('/admin/logout', {})
      nav('/admin/login', { replace: true })
    } catch (e) {
      if (e instanceof ApiError && e.code === 'unauthorized') {
        nav('/admin/login', { replace: true })
        return
      }
      setError((e as Error).message)
    }
  }
  return (
    <>
      <header className="top">
        <div className="bar">
          <NavLink to="/admin" className="brand-link" aria-label="BootIQ ana sayfa">
            <Brand />
          </NavLink>
          <nav className={open ? 'visible' : ''} aria-label="Ana menü">
            {links.map(([path, title]) => (
              <NavLink key={path} end to={'/admin' + path} onClick={() => setOpen(false)}>
                {title}
              </NavLink>
            ))}
          </nav>
          <span className="demo">Sentetik veri</span>
          <button className="bare" title="Çıkış yap" aria-label="Çıkış yap" onClick={logout}>
            <LogOut size={19} />
          </button>
          <button
            className="bare toggle"
            aria-expanded={open}
            aria-label="Menü"
            onClick={() => setOpen(!open)}
          >
            {open ? <X /> : <Menu />}
          </button>
        </div>
      </header>
      <main className="workspace">
        {me.data && (
          <div className="operator-banner" role="region" aria-label="Aktif işletme">
            <div className="operator-id">
              <Building2 size={17} aria-hidden="true" />
              <strong>{me.data.operator.name}</strong>
              <span className="muted">· {me.data.username}</span>
            </div>
            {fleet.data && (
              <span className="operator-fleet muted">
                {fleet.data.length
                  ? `${fleet.data.length} tekne · ${fleet.data.map((b) => b.name).join(', ')}`
                  : 'Henüz tekne eklenmedi'}
              </span>
            )}
          </div>
        )}
        {error && (
          <div role="alert" className="error">
            {error}
          </div>
        )}
        {me.error || fleet.error ? (
          <div role="alert" className="panel stack">
            {me.error || fleet.error}
            <button onClick={me.error ? me.reload : fleet.reload}>Tekrar dene</button>
          </div>
        ) : !me.data || fleet.loading ? (
          loading
        ) : (
          <Suspense fallback={loading}>
            <Routes>
              <Route index element={<Dashboard {...props} />} />
              <Route path="boats" element={<Boats {...props} reload={fleet.reload} />} />
              <Route path="trips" element={<Trips {...props} />} />
              <Route path="reservations" element={<Reservations {...props} />} />
              <Route path="forecast" element={<Forecast {...props} />} />
              <Route path="import" element={<Import {...props} />} />
              <Route path="*" element={<Navigate replace to="/admin" />} />
            </Routes>
          </Suspense>
        )}
      </main>
      {me.data && (
        <footer className="operator">
          BootIQ · {me.data.operator.name} · {me.data.username}
        </footer>
      )}
    </>
  )
}
createRoot(document.getElementById('root')!).render(
  <BrowserRouter>
    <Suspense fallback={loading}>
      <Routes>
        <Route path="/admin/login" element={<Login />} />
        <Route path="/admin/*" element={<Admin />} />
        <Route path="/book/:slug" element={<Booking />} />
        <Route path="*" element={<Navigate replace to="/admin" />} />
      </Routes>
    </Suspense>
  </BrowserRouter>,
)
