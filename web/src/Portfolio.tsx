import { useEffect, useState } from 'react'
import { api, type Project } from './api'
import Gantt from './gantt/Gantt'

// Portfolio view: the multi-project Gantt (FR-410) over the projects the
// user can see. Read-only; plans are edited in each project's own Gantt.
export default function Portfolio() {
  const [projects, setProjects] = useState<Project[] | null>(null)
  const [chosen, setChosen] = useState<Set<string>>(new Set())
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    api<{ items: Project[] }>('GET', '/projects')
      .then((r) => {
        setProjects(r.items)
        setChosen(new Set(r.items.filter((p) => p.start_date).slice(0, 50).map((p) => p.key)))
      })
      .catch((e: Error) => setError(e.message))
  }, [])

  if (error) return <p className="error" role="alert">{error}</p>
  if (!projects) return <p className="muted">Yükleniyor…</p>
  if (projects.length === 0) return <p className="muted">Görebildiğiniz proje yok.</p>

  const toggle = (key: string) => {
    const next = new Set(chosen)
    if (next.has(key)) next.delete(key)
    else next.add(key)
    setChosen(next)
  }
  const keys = projects.filter((p) => chosen.has(p.key)).map((p) => p.key)

  return (
    <section className="page">
      <h2>Çok projeli Gantt</h2>
      <div className="inline-form" role="group" aria-label="Projeler">
        {projects.map((p) => (
          <label key={p.key} className={chosen.has(p.key) ? 'chip active' : 'chip'} title={p.start_date ? p.name : `${p.name}: başlangıç tarihi yok`}>
            <input type="checkbox" size={1} checked={chosen.has(p.key)} onChange={() => toggle(p.key)} disabled={!p.start_date} /> {p.key}
          </label>
        ))}
      </div>
      <p className="muted small">Her projenin güncel planı kendi satırının altında gösterilir; projeler arası bağlantılar çizilir. Planı değiştirmek için projenin kendi Gantt'ını kullanın.</p>
      {keys.length === 0 ? <p className="muted">En az bir proje seçin.</p> : <Gantt projects={keys} canWrite={false} canManage={false} />}
    </section>
  )
}
