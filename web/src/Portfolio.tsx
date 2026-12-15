import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react'
import { api, ApiError, type Me, type Portfolio as PF, type Project } from './api'
import Gantt from './gantt/Gantt'

// Portfolio screen: the portfolio / program structure (FR-201), which
// project belongs where, and the multi-project Gantt (FR-410) over the
// chosen projects or a whole portfolio or program.
export default function Portfolio({ me }: { me: Me }) {
  const canDefine = me.user.role === 'admin' || me.user.role === 'pmo'
  const [projects, setProjects] = useState<Project[] | null>(null)
  const [portfolios, setPortfolios] = useState<PF[]>([])
  const [chosen, setChosen] = useState<Set<string>>(new Set())
  const [scope, setScope] = useState('') // portfolio id; '' = pick projects
  const [form, setForm] = useState({ kind: 'portfolio' as PF['kind'], name: '', parent_id: '' })
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)

  const load = useCallback((first = false) => {
    api<{ items: Project[] }>('GET', '/projects')
      .then((r) => {
        setProjects(r.items)
        if (first) setChosen(new Set(r.items.filter((p) => p.start_date).slice(0, 50).map((p) => p.key)))
      })
      .catch((e: Error) => setMsg({ ok: false, text: e.message }))
    api<{ items: PF[] }>('GET', '/portfolios')
      .then((r) => setPortfolios(r.items))
      .catch(() => setPortfolios([]))
  }, [])
  useEffect(() => load(true), [load])

  // depth and subtree of every portfolio / program
  const { depth, subtree } = useMemo(() => {
    const depth = new Map<string, number>()
    const kids = new Map<string, string[]>()
    for (const f of portfolios) {
      depth.set(f.id, f.parent_id ? (depth.get(f.parent_id) ?? 0) + 1 : 0)
      if (f.parent_id) kids.set(f.parent_id, [...(kids.get(f.parent_id) ?? []), f.id])
    }
    const subtree = (id: string): Set<string> => {
      const out = new Set([id])
      for (const k of kids.get(id) ?? []) for (const x of subtree(k)) out.add(x)
      return out
    }
    return { depth, subtree }
  }, [portfolios])

  async function run(fn: () => Promise<unknown>, ok: string) {
    setMsg(null)
    try {
      await fn()
      setMsg({ ok: true, text: ok })
      load()
      return true
    } catch (err) {
      if (err instanceof ApiError && err.code === 'portfolio_not_empty') setMsg({ ok: false, text: 'Önce altındaki programları ve projeleri başka yere taşıyın.' })
      else if (err instanceof ApiError && err.field === 'parent_id') setMsg({ ok: false, text: 'Program bir portföyün ya da programın altında olmalı; portföyün üstü olmaz.' })
      else setMsg({ ok: false, text: err instanceof Error ? err.message : String(err) })
      return false
    }
  }

  async function create(e: FormEvent) {
    e.preventDefault()
    const body = { kind: form.kind, name: form.name, parent_id: form.kind === 'program' ? form.parent_id || undefined : undefined }
    if (await run(() => api('POST', '/portfolios', body), `${form.name} eklendi.`)) setForm({ ...form, name: '' })
  }

  if (!projects) return msg ? <p className="error">{msg.text}</p> : <p className="muted">Yükleniyor…</p>

  const inScope = scope ? subtree(scope) : null
  const keys = projects.filter((p) => p.start_date && (inScope ? p.portfolio_id && inScope.has(p.portfolio_id) : chosen.has(p.key))).map((p) => p.key)
  const label = (f: PF) => `${'  '.repeat(depth.get(f.id) ?? 0)}${f.kind === 'program' ? 'Program: ' : ''}${f.name}`
  const toggle = (key: string) => {
    const next = new Set(chosen)
    if (next.has(key)) next.delete(key)
    else next.add(key)
    setChosen(next)
  }

  return (
    <section className="page">
      <h2>Portföy ve programlar</h2>
      {canDefine && (
        <form className="inline-form" onSubmit={create}>
          <select aria-label="Tür" value={form.kind} onChange={(e) => setForm({ ...form, kind: e.target.value as PF['kind'] })}>
            <option value="portfolio">Portföy</option>
            <option value="program">Program</option>
          </select>
          <input aria-label="Ad" placeholder="Ad" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} required />
          {form.kind === 'program' && (
            <select aria-label="Üst" value={form.parent_id} onChange={(e) => setForm({ ...form, parent_id: e.target.value })} required>
              <option value="">Üst portföy / program…</option>
              {portfolios.map((f) => (
                <option key={f.id} value={f.id}>
                  {label(f)}
                </option>
              ))}
            </select>
          )}
          <button className="primary">Ekle</button>
        </form>
      )}
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      {portfolios.length === 0 ? (
        <p className="muted">Henüz portföy tanımlanmadı.</p>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>Ad</th>
              <th>Tür</th>
              <th>Proje</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {portfolios.map((f) => (
              <tr key={f.id}>
                <td style={{ paddingLeft: 8 + (depth.get(f.id) ?? 0) * 16 }}>{f.name}</td>
                <td>{f.kind === 'portfolio' ? 'Portföy' : 'Program'}</td>
                <td>{f.projects}</td>
                <td>
                  {canDefine && (
                    <>
                      <button className="link" onClick={() => { const n = window.prompt('Yeni ad', f.name); if (n && n !== f.name) void run(() => api('PATCH', `/portfolios/${f.id}`, { name: n }), 'Ad değişti.') }}>
                        Yeniden adlandır
                      </button>{' '}
                      <button className="link" onClick={() => void run(() => api('DELETE', `/portfolios/${f.id}`), `${f.name} silindi.`)}>
                        Sil
                      </button>
                    </>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}

      <h3>Projelerin yeri</h3>
      <table className="grid">
        <thead>
          <tr>
            <th>Proje</th>
            <th>Portföy / program</th>
          </tr>
        </thead>
        <tbody>
          {projects.map((p) => (
            <tr key={p.key}>
              <td>
                {p.key} · {p.name}
              </td>
              <td>
                {p.access === 'manage' ? (
                  <select aria-label={`${p.key} portföyü`} value={p.portfolio_id ?? ''} onChange={(e) => void run(() => api('PATCH', `/projects/${p.key}`, { portfolio_id: e.target.value || null }), `${p.key} taşındı.`)}>
                    <option value="">(yok)</option>
                    {portfolios.map((f) => (
                      <option key={f.id} value={f.id}>
                        {label(f)}
                      </option>
                    ))}
                  </select>
                ) : (
                  portfolios.find((f) => f.id === p.portfolio_id)?.name ?? '—'
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>

      <h3>Çok projeli Gantt</h3>
      <div className="inline-form">
        <select aria-label="Kapsam" value={scope} onChange={(e) => setScope(e.target.value)}>
          <option value="">Projeleri seç</option>
          {portfolios.map((f) => (
            <option key={f.id} value={f.id}>
              {label(f)}
            </option>
          ))}
        </select>
        {!scope &&
          projects.map((p) => (
            <label key={p.key} className={chosen.has(p.key) ? 'chip active' : 'chip'} title={p.start_date ? p.name : `${p.name}: başlangıç tarihi yok`}>
              <input type="checkbox" size={1} checked={chosen.has(p.key)} onChange={() => toggle(p.key)} disabled={!p.start_date} /> {p.key}
            </label>
          ))}
      </div>
      <p className="muted small">Her projenin güncel planı kendi satırının altında gösterilir; projeler arası bağlantılar çizilir. Planı değiştirmek için projenin kendi Gantt'ını kullanın.</p>
      {keys.length === 0 ? <p className="muted">Bu kapsamda başlangıç tarihi olan proje yok.</p> : <Gantt projects={keys} canWrite={false} canManage={false} />}
    </section>
  )
}
