import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, ApiError, type Calendar, type CalendarDetail, type Me, type Project, type Resource } from './api'

// Working calendars (FR-404, ADR 0024): weekly pattern, hours per day,
// holidays and extra working days, parent calendars, the tenant default and
// which projects / resources use which calendar. Admin and PMO edit.

const WEEKDAYS = ['Pzt', 'Sal', 'Çar', 'Per', 'Cum', 'Cmt', 'Paz']

function explain(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.code === 'calendar_name_taken') return 'Bu adla bir takvim var.'
    if (err.code === 'calendar_in_use') return 'Bu takvimi bir proje, kaynak ya da alt takvim kullanıyor.'
    if (err.field === 'parent_id') return 'Üst takvim döngü oluşturamaz.'
    if (err.field === 'working_days') return 'En az bir çalışma günü seçin.'
    if (err.field) return `${err.field}: ${err.message}`
  }
  return err instanceof Error ? err.message : String(err)
}

export default function Calendars({ me }: { me: Me }) {
  const canManage = me.user.role === 'admin' || me.user.role === 'pmo'
  const [cals, setCals] = useState<Calendar[] | null>(null)
  const [sel, setSel] = useState<string | null>(null)
  const [name, setName] = useState('')
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)

  const load = useCallback(() => {
    api<{ items: Calendar[] }>('GET', '/calendars')
      .then((r) => {
        setCals(r.items)
        setSel((s) => s ?? r.items[0]?.id ?? null)
      })
      .catch((e: unknown) => setMsg({ ok: false, text: explain(e) }))
  }, [])
  useEffect(load, [load])

  async function run(fn: () => Promise<unknown>, ok: string): Promise<boolean> {
    setMsg(null)
    try {
      await fn()
      setMsg({ ok: true, text: ok })
      load()
      return true
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
      return false
    }
  }

  async function create(e: FormEvent) {
    e.preventDefault()
    let id = ''
    const ok = await run(async () => {
      const c = await api<Calendar>('POST', '/calendars', { name, country: 'TR', is_default: (cals ?? []).length === 0 })
      id = c.id
    }, `${name} eklendi.`)
    if (ok) {
      setName('')
      setSel(id)
    }
  }

  if (!cals) return msg ? <p className="error">{msg.text}</p> : <p className="muted">Yükleniyor…</p>
  const current = cals.find((c) => c.id === sel) ?? null

  return (
    <section>
      <p className="muted">
        Takvimi olmayan projeler ve kaynaklar varsayılan takvimi kullanır; varsayılan yoksa Pazartesi–Cuma, günde 8 saat. Alt takvim, üst takvimin tatillerini devralır; aynı gün için kendi kaydı önceliklidir.
      </p>
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      <div className="cal-layout">
        <ul className="cal-list">
          {cals.map((c) => (
            <li key={c.id}>
              <button className={c.id === sel ? 'chip active' : 'chip'} onClick={() => setSel(c.id)}>
                {c.name}
                {c.is_default ? ' ★' : ''}
              </button>
            </li>
          ))}
          {cals.length === 0 && <li className="muted">Henüz takvim yok.</li>}
          {canManage && (
            <li>
              <form className="inline-form" onSubmit={create}>
                <input aria-label="Yeni takvim adı" placeholder="Yeni takvim" value={name} onChange={(e) => setName(e.target.value)} required size={14} />
                <button className="chip">Ekle</button>
              </form>
            </li>
          )}
        </ul>
        {current && <CalendarEditor key={current.id} cal={current} all={cals} canManage={canManage} run={run} onDeleted={() => setSel(null)} />}
      </div>
      {canManage && cals.length > 0 && <Usage cals={cals} run={run} />}
    </section>
  )
}

function CalendarEditor({ cal, all, canManage, run, onDeleted }: { cal: Calendar; all: Calendar[]; canManage: boolean; run: (fn: () => Promise<unknown>, ok: string) => Promise<boolean>; onDeleted: () => void }) {
  const [year, setYear] = useState(() => new Date().getFullYear())
  const [detail, setDetail] = useState<CalendarDetail | null>(null)
  const [day, setDay] = useState({ day: '', working: false, note: '' })
  const [stamp, setStamp] = useState(0)

  useEffect(() => {
    api<CalendarDetail>('GET', `/calendars/${cal.id}?year=${year}`)
      .then(setDetail)
      .catch(() => setDetail(null))
  }, [cal.id, year, stamp])

  const patch = (body: Record<string, unknown>, ok: string) => void run(() => api('PATCH', `/calendars/${cal.id}`, body), ok)
  const refresh = (ok: boolean) => ok && setStamp((n) => n + 1)
  const toggleDay = (d: number) => {
    const next = cal.working_days.includes(d) ? cal.working_days.filter((x) => x !== d) : [...cal.working_days, d].sort()
    patch({ working_days: next }, 'Çalışma günleri güncellendi.')
  }

  return (
    <div className="cal-editor">
      <h3>
        {cal.name} {cal.is_default && <span className="muted small">(varsayılan)</span>}
      </h3>
      <div className="inline-form">
        <span>Çalışma günleri:</span>
        {WEEKDAYS.map((w, i) => (
          <label key={w} className="small">
            <input type="checkbox" checked={cal.working_days.includes(i + 1)} disabled={!canManage} onChange={() => toggleDay(i + 1)} /> {w}
          </label>
        ))}
      </div>
      <div className="inline-form">
        <label className="small">
          Günlük saat{' '}
          <input type="number" min="0.5" max="24" step="0.5" defaultValue={cal.hours_per_day} disabled={!canManage} style={{ width: '4.5rem' }} onBlur={(e) => Number(e.target.value) !== cal.hours_per_day && patch({ hours_per_day: Number(e.target.value) }, 'Günlük saat güncellendi.')} />
        </label>
        <label className="small">
          Ülke{' '}
          <select value={cal.country ?? ''} disabled={!canManage} onChange={(e) => patch({ country: e.target.value || null }, 'Ülke güncellendi.')}>
            <option value="">—</option>
            <option value="TR">Türkiye</option>
            <option value="KR">Güney Kore</option>
          </select>
        </label>
        <label className="small">
          Üst takvim{' '}
          <select value={cal.parent_id ?? ''} disabled={!canManage} onChange={(e) => patch({ parent_id: e.target.value || null }, 'Üst takvim güncellendi.')}>
            <option value="">—</option>
            {all
              .filter((c) => c.id !== cal.id)
              .map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
          </select>
        </label>
        {canManage && !cal.is_default && (
          <button className="chip" onClick={() => patch({ is_default: true }, `${cal.name} varsayılan takvim oldu.`)}>
            Varsayılan yap
          </button>
        )}
        {canManage && (
          <button className="link" onClick={() => void run(() => api('DELETE', `/calendars/${cal.id}`), 'Takvim silindi.').then((ok) => ok && onDeleted())}>
            Sil
          </button>
        )}
      </div>

      <h4>
        Tatiller ve istisna günleri{' '}
        <select aria-label="Yıl" value={year} onChange={(e) => setYear(Number(e.target.value))}>
          {[-1, 0, 1, 2].map((d) => {
            const y = new Date().getFullYear() + d
            return (
              <option key={y} value={y}>
                {y}
              </option>
            )
          })}
        </select>
      </h4>
      {canManage && (
        <div className="inline-form">
          {cal.country && (
            <button className="chip" onClick={() => void run(() => api('POST', `/calendars/${cal.id}/holidays`, { year }), `${year} sabit tarihli resmî tatilleri eklendi.`).then(refresh)}>
              {year} resmî tatillerini ekle
            </button>
          )}
          <form
            className="inline-form"
            onSubmit={(e) => {
              e.preventDefault()
              void run(() => api('PUT', `/calendars/${cal.id}/days/${day.day}`, { working: day.working, note: day.note || null }), `${day.day} kaydedildi.`).then((ok) => {
                refresh(ok)
                if (ok) setDay({ day: '', working: false, note: '' })
              })
            }}
          >
            <input aria-label="Gün" type="date" value={day.day} onChange={(e) => setDay({ ...day, day: e.target.value })} required />
            <select aria-label="Tür" value={day.working ? '1' : '0'} onChange={(e) => setDay({ ...day, working: e.target.value === '1' })}>
              <option value="0">Tatil</option>
              <option value="1">Çalışma günü</option>
            </select>
            <input aria-label="Açıklama" placeholder="Açıklama (ör. Ramazan Bayramı)" value={day.note} onChange={(e) => setDay({ ...day, note: e.target.value })} />
            <button className="chip">Gün ekle</button>
          </form>
        </div>
      )}
      <p className="muted small">Bayramlar ve ay takvimine bağlı tatiller (Ramazan, Kurban, Seollal, Chuseok) her yıl değişir; bunları gün olarak ekleyin.</p>
      {detail && detail.exceptions.length === 0 ? (
        <p className="muted">{year} için kayıt yok.</p>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>Gün</th>
              <th>Tür</th>
              <th>Açıklama</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {(detail?.exceptions ?? []).map((x) => (
              <tr key={x.day}>
                <td>
                  {x.day.slice(8)}.{x.day.slice(5, 7)}.{x.day.slice(0, 4)} <span className="muted small">{WEEKDAYS[(new Date(x.day + 'T00:00:00Z').getUTCDay() + 6) % 7]}</span>
                </td>
                <td>{x.working ? 'Çalışma günü' : 'Tatil'}</td>
                <td>{x.note ?? ''}</td>
                <td>
                  {canManage && (
                    <button className="link" onClick={() => void run(() => api('DELETE', `/calendars/${cal.id}/days/${x.day}`), 'Gün silindi.').then(refresh)}>
                      Sil
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  )
}

// Which calendar each project and resource uses.
function Usage({ cals, run }: { cals: Calendar[]; run: (fn: () => Promise<unknown>, ok: string) => Promise<boolean> }) {
  const [projects, setProjects] = useState<Project[]>([])
  const [resources, setResources] = useState<Resource[]>([])
  const [stamp, setStamp] = useState(0)
  useEffect(() => {
    api<{ items: Project[] }>('GET', '/projects').then((r) => setProjects(r.items)).catch(() => setProjects([]))
    api<{ items: Resource[] }>('GET', '/resources').then((r) => setResources(r.items)).catch(() => setResources([]))
  }, [stamp])
  const def = cals.find((c) => c.is_default)
  const pick = (value: string | null, onChange: (v: string | null) => void, label: string) => (
    <select aria-label={label} value={value ?? ''} onChange={(e) => onChange(e.target.value || null)}>
      <option value="">Varsayılan{def ? ` (${def.name})` : ''}</option>
      {cals.map((c) => (
        <option key={c.id} value={c.id}>
          {c.name}
        </option>
      ))}
    </select>
  )
  const set = (path: string, id: string | null, ok: string) => void run(() => api('PATCH', path, { calendar_id: id }), ok).then((r) => r && setStamp((n) => n + 1))
  return (
    <div className="cal-usage">
      <div>
        <h3>Projeler</h3>
        <table className="grid">
          <tbody>
            {projects.map((p) => (
              <tr key={p.id}>
                <td>
                  <span className="muted">{p.key}</span> {p.name}
                </td>
                <td>{pick(p.calendar_id, (v) => set(`/projects/${p.key}`, v, `${p.key} takvimi güncellendi.`), `${p.key} takvimi`)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div>
        <h3>Kaynaklar</h3>
        <table className="grid">
          <tbody>
            {resources.map((r) => (
              <tr key={r.id}>
                <td>{r.display_name}</td>
                <td>{pick(r.calendar_id, (v) => set(`/resources/${r.id}`, v, `${r.display_name} takvimi güncellendi.`), `${r.display_name} takvimi`)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}
