import { useEffect, useState } from 'react'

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
  const [active, setActive] = useState<NavId>('my-work')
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
        <div className="build">
          {version ? `v${version.version} · ${version.commit.slice(0, 7)}` : apiDown ? 'API erişilemiyor' : '…'}
        </div>
      </aside>
      <main className="content">
        <header className="topbar">
          <h1>{current.label}</h1>
          <kbd title="Komut paleti (yakında)">Ctrl K</kbd>
        </header>
        <section className="placeholder">
          <p>Bu ekran henüz geliştirilmedi. Kapsam ve öncelik için gereksinim dokümanına bakın.</p>
        </section>
      </main>
    </div>
  )
}
