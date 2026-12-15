import { useEffect, useState } from 'react'
import { api, ApiError, type Me } from './api'
import Login from './Login'
import Projects from './Projects'

type Version = { version: string; commit: string }

// Navigation mirrors the requirements doc ("UI ekranları ve kullanım yerleri").
const NAV = [
  { id: 'my-work', label: 'İşlerim' },
  { id: 'projects', label: 'Projeler' },
  { id: 'portfolio', label: 'Portföy' },
  { id: 'resources', label: 'Kaynaklar' },
  { id: 'reports', label: 'Raporlar' },
  { id: 'settings', label: 'Ayarlar' },
] as const

type NavId = (typeof NAV)[number]['id']

export default function App() {
  // undefined = still checking the session; null = signed out.
  const [me, setMe] = useState<Me | null | undefined>(undefined)

  useEffect(() => {
    api<Me>('GET', '/auth/me')
      .then(setMe)
      .catch((e: unknown) => {
        // 503 = server without a database (dev): show the shell without sign-in.
        if (e instanceof ApiError && e.status === 503) setMe({ user: { id: '', email: '', display_name: '', role: '' }, tenant: { id: '', slug: '', name: '', base_currency: '', reporting_currency: '' } })
        else setMe(null)
      })
  }, [])

  if (me === undefined) return null
  if (me === null) return <Login onSignedIn={setMe} />
  return <Shell me={me} onSignedOut={() => setMe(null)} />
}

function Shell({ me, onSignedOut }: { me: Me; onSignedOut: () => void }) {
  const [active, setActive] = useState<NavId>('projects')
  const [version, setVersion] = useState<Version | null>(null)
  const [apiDown, setApiDown] = useState(false)

  useEffect(() => {
    const ctrl = new AbortController()
    fetch('/api/v1/version', { signal: ctrl.signal })
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error(String(r.status)))))
      .then(setVersion)
      .catch((e: unknown) => {
        if (!(e instanceof DOMException && e.name === 'AbortError')) setApiDown(true)
      })
    return () => ctrl.abort()
  }, [])

  const current = NAV.find((n) => n.id === active)!

  return (
    <div className="shell">
      <aside className="sidebar">
        <div className="brand">Hybrid PM</div>
        <nav>
          {NAV.map((n) => (
            <button
              key={n.id}
              className={n.id === active ? 'nav-item active' : 'nav-item'}
              aria-current={n.id === active ? 'page' : undefined}
              onClick={() => setActive(n.id)}
            >
              {n.label}
            </button>
          ))}
        </nav>
        {me.user.id && (
          <div className="user">
            <span>
              {me.user.display_name} · {me.tenant.name}
            </span>
            <button className="link" onClick={() => api('POST', '/auth/logout', {}).finally(onSignedOut)}>
              Çıkış yap
            </button>
          </div>
        )}
        <div className="build">
          {version ? `v${version.version} · ${version.commit.slice(0, 7)}` : apiDown ? 'API erişilemiyor' : '…'}
        </div>
      </aside>
      <main className="content">
        <header className="topbar">
          <h1>{current.label}</h1>
          <kbd title="Komut paleti (yakında)">Ctrl K</kbd>
        </header>
        {active === 'projects' && me.user.id ? (
          <Projects />
        ) : (
          <section className="placeholder">
            <p>Bu ekran henüz geliştirilmedi. Kapsam ve öncelik için gereksinim dokümanına bakın.</p>
          </section>
        )}
      </main>
    </div>
  )
}
