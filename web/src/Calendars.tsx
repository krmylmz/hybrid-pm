import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, ApiError, type Calendar, type CalendarDetail, type Me, type Project, type Resource } from './api'
import { t } from './i18n'

// Working calendars (FR-404, ADR 0024): weekly pattern, hours per day,
// holidays and extra working days, parent calendars, the tenant default and
// which projects / resources use which calendar. Admin and PMO edit.

const WEEKDAYS = [t('Pzt'), t('Sal'), t('Çar'), t('Per'), t('Cum'), t('Cmt'), t('Paz')]

function explain(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.code === 'calendar_name_taken') return t('Bu adla bir takvim var.')
    if (err.code === 'calendar_in_use') return t('Bu takvimi bir proje, kaynak ya da alt takvim kullanıyor.')
    if (err.field === 'parent_id') return t('Üst takvim döngü oluşturamaz.')
    if (err.field === 'working_days') return t('En az bir çalışma günü seçin.')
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
    }, t('{name} eklendi.', { name }))
    if (ok) {
      setName('')
      setSel(id)
    }
  }

  if (!cals) return msg ? <p className="error">{msg.text}</p> : <p className="muted">{t('Yükleniyor…')}</p>
  const current = cals.find((c) => c.id === sel) ?? null

  return (
    <section>
      <p className="muted">
        {t('Takvimi olmayan projeler ve kaynaklar varsayılan takvimi kullanır; varsayılan yoksa Pazartesi–Cuma, günde 8 saat. Alt takvim, üst takvimin tatillerini devralır; aynı gün için kendi kaydı önceliklidir.')}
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
          {cals.length === 0 && <li className="muted">{t('Henüz takvim yok.')}</li>}
          {canManage && (
            <li>
              <form className="inline-form" onSubmit={create}>
                <input aria-label={t('Yeni takvim adı')} placeholder={t('Yeni takvim')} value={name} onChange={(e) => setName(e.target.value)} required size={14} />
                <button className="chip">{t('Ekle')}</button>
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
    patch({ working_days: next }, t('Çalışma günleri güncellendi.'))
  }

  return (
    <div className="cal-editor">
      <h3>
        {cal.name} {cal.is_default && <span className="muted small">{t('(varsayılan)')}</span>}
      </h3>
      <div className="inline-form">
        <span>{t('Çalışma günleri:')}</span>
        {WEEKDAYS.map((w, i) => (
          <label key={w} className="small">
            <input type="checkbox" checked={cal.working_days.includes(i + 1)} disabled={!canManage} onChange={() => toggleDay(i + 1)} /> {w}
          </label>
        ))}
      </div>
      <div className="inline-form">
        <label className="small">
          {t('Günlük saat')}{' '}
          <input type="number" min="0.5" max="24" step="0.5" defaultValue={cal.hours_per_day} disabled={!canManage} style={{ width: '4.5rem' }} onBlur={(e) => Number(e.target.value) !== cal.hours_per_day && patch({ hours_per_day: Number(e.target.value) }, t('Günlük saat güncellendi.'))} />
        </label>
        <label className="small">
          {t('Ülke')}{' '}
          <select value={cal.country ?? ''} disabled={!canManage} onChange={(e) => patch({ country: e.target.value || null }, t('Ülke güncellendi.'))}>
            <option value="">—</option>
            <option value="TR">{t('Türkiye')}</option>
            <option value="KR">{t('Güney Kore')}</option>
          </select>
        </label>
        <label className="small">
          {t('Üst takvim')}{' '}
          <select value={cal.parent_id ?? ''} disabled={!canManage} onChange={(e) => patch({ parent_id: e.target.value || null }, t('Üst takvim güncellendi.'))}>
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
          <button className="chip" onClick={() => patch({ is_default: true }, t('{name} varsayılan takvim oldu.', { name: cal.name }))}>
            {t('Varsayılan yap')}
          </button>
        )}
        {canManage && (
          <button className="link" onClick={() => void run(() => api('DELETE', `/calendars/${cal.id}`), t('Takvim silindi.')).then((ok) => ok && onDeleted())}>
            {t('Sil')}
          </button>
        )}
      </div>

      <h4>
        {t('Tatiller ve istisna günleri')}{' '}
        <select aria-label={t('Yıl')} value={year} onChange={(e) => setYear(Number(e.target.value))}>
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
            <button className="chip" onClick={() => void run(() => api('POST', `/calendars/${cal.id}/holidays`, { year }), t('{year} sabit tarihli resmî tatilleri eklendi.', { year })).then(refresh)}>
              {t('{year} resmî tatillerini ekle', { year })}
            </button>
          )}
          <form
            className="inline-form"
            onSubmit={(e) => {
              e.preventDefault()
              void run(() => api('PUT', `/calendars/${cal.id}/days/${day.day}`, { working: day.working, note: day.note || null }), t('{day} kaydedildi.', { day: day.day })).then((ok) => {
                refresh(ok)
                if (ok) setDay({ day: '', working: false, note: '' })
              })
            }}
          >
            <input aria-label={t('Gün')} type="date" value={day.day} onChange={(e) => setDay({ ...day, day: e.target.value })} required />
            <select aria-label={t('Tür')} value={day.working ? '1' : '0'} onChange={(e) => setDay({ ...day, working: e.target.value === '1' })}>
              <option value="0">{t('Tatil')}</option>
              <option value="1">{t('Çalışma günü')}</option>
            </select>
            <input aria-label={t('Açıklama')} placeholder={t('Açıklama (ör. Ramazan Bayramı)')} value={day.note} onChange={(e) => setDay({ ...day, note: e.target.value })} />
            <button className="chip">{t('Gün ekle')}</button>
          </form>
        </div>
      )}
      <p className="muted small">{t('Bayramlar ve ay takvimine bağlı tatiller (Ramazan, Kurban, Seollal, Chuseok) her yıl değişir; bunları gün olarak ekleyin.')}</p>
      {detail && detail.exceptions.length === 0 ? (
        <p className="muted">{t('{year} için kayıt yok.', { year })}</p>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>{t('Gün')}</th>
              <th>{t('Tür')}</th>
              <th>{t('Açıklama')}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {(detail?.exceptions ?? []).map((x) => (
              <tr key={x.day}>
                <td>
                  {x.day.slice(8)}.{x.day.slice(5, 7)}.{x.day.slice(0, 4)} <span className="muted small">{WEEKDAYS[(new Date(x.day + 'T00:00:00Z').getUTCDay() + 6) % 7]}</span>
                </td>
                <td>{x.working ? t('Çalışma günü') : t('Tatil')}</td>
                <td>{x.note ?? ''}</td>
                <td>
                  {canManage && (
                    <button className="link" onClick={() => void run(() => api('DELETE', `/calendars/${cal.id}/days/${x.day}`), t('Gün silindi.')).then(refresh)}>
                      {t('Sil')}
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
      <option value="">{t('Varsayılan')}{def ? ` (${def.name})` : ''}</option>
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
        <h3>{t('Projeler')}</h3>
        <table className="grid">
          <tbody>
            {projects.map((p) => (
              <tr key={p.id}>
                <td>
                  <span className="muted">{p.key}</span> {p.name}
                </td>
                <td>{pick(p.calendar_id, (v) => set(`/projects/${p.key}`, v, t('{key} takvimi güncellendi.', { key: p.key })), t('{key} takvimi', { key: p.key }))}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div>
        <h3>{t('Kaynaklar')}</h3>
        <table className="grid">
          <tbody>
            {resources.map((r) => (
              <tr key={r.id}>
                <td>{r.display_name}</td>
                <td>{pick(r.calendar_id, (v) => set(`/resources/${r.id}`, v, t('{display_name} takvimi güncellendi.', { display_name: r.display_name })), t('{display_name} takvimi', { display_name: r.display_name }))}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}
