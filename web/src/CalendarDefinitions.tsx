import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react'
import { can, api, ApiError, type Calendar, type CalendarDay, type CalendarDetail, type Me, type Project, type Resource } from './api'
import { addDays, addMonths, daysBetween, diffDays, fmtDay, isoWeekday, today } from './dates'
import { dmy, num, t } from './i18n'
import { builtin } from './i18n/server'

// Calendar definitions (FR-404, ADR 0024, 0051): the working week, hours,
// holidays and short days of each calendar on a year view, and which projects
// and people use it. calendars.manage edits; everyone else reads.

const WEEKDAYS = [t('Pzt'), t('Sal'), t('Çar'), t('Per'), t('Cum'), t('Cmt'), t('Paz')]
const COUNTRIES: [string, string][] = [['TR', t('Türkiye')], ['KR', t('Güney Kore')]]
const MAX_RANGE = 31

function explain(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.code === 'calendar_name_taken') return t('Bu adla bir takvim var.')
    if (err.code === 'calendar_in_use') return t('Bu takvimi bir proje, kaynak ya da alt takvim kullanıyor.')
    if (err.field === 'parent_id') return t('Üst takvim döngü oluşturamaz.')
    if (err.field === 'working_days') return t('En az bir çalışma günü seçin.')
    if (err.field === 'hours' || err.field === 'hours_per_day') return t('Saat 0’dan büyük ve en fazla 24 olmalı.')
    if (err.status === 403) return t('Bunu değiştirme yetkiniz yok.')
  }
  return err instanceof Error ? err.message : String(err)
}

type Run = (fn: () => Promise<unknown>, ok: string) => Promise<boolean>

export default function CalendarDefinitions({ me }: { me: Me }) {
  const canManage = can(me, 'calendars.manage')
  const [cals, setCals] = useState<Calendar[] | null>(null)
  const [projects, setProjects] = useState<Project[]>([])
  const [resources, setResources] = useState<Resource[]>([])
  const [sel, setSel] = useState<string | null>(null)
  const [adding, setAdding] = useState(false)
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)

  const load = useCallback(() => {
    api<{ items: Calendar[] }>('GET', '/calendars')
      .then((r) => {
        setCals(r.items)
        setSel((s) => (r.items.some((c) => c.id === s) ? s : (r.items[0]?.id ?? null)))
      })
      .catch((e: unknown) => setMsg({ ok: false, text: explain(e) }))
    // Only managers see every project and person, so only they get usage.
    if (!canManage) return
    api<{ items: Project[] }>('GET', '/projects').then((r) => setProjects(r.items)).catch(() => setProjects([]))
    api<{ items: Resource[] }>('GET', '/resources').then((r) => setResources(r.items)).catch(() => setResources([]))
  }, [canManage])
  useEffect(load, [load])

  const run: Run = async (fn, ok) => {
    setMsg(null)
    try {
      await fn()
      setMsg({ ok: true, text: ok })
      return true
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
      return false
    } finally {
      load()
    }
  }

  if (!cals) return msg ? <p className="error">{msg.text}</p> : <p className="muted">{t('Yükleniyor…')}</p>
  const current = cals.find((c) => c.id === sel) ?? null
  const uses = (c: Calendar, id: string | null) => id === c.id || (id === null && c.is_default)

  return (
    <section className="cd">
      <aside className="cd-side">
        {cals.map((c) => (
          <button key={c.id} className="cd-card" aria-pressed={c.id === sel} onClick={() => setSel(c.id)}>
            <span className="cd-card-name">
              {c.name}
              {c.is_default && <em>{t('Varsayılan')}</em>}
            </span>
            <WeekDots days={c.working_days} />
            <span className="muted small">
              {t('{hours} sa/gün', { hours: num(c.hours_per_day) })}
              {canManage && ` · ${t('{p} proje, {r} kişi', { p: projects.filter((p) => uses(c, p.calendar_id)).length, r: resources.filter((r) => uses(c, r.calendar_id)).length })}`}
            </span>
          </button>
        ))}
        {cals.length === 0 && <p className="muted">{t('Henüz takvim yok. Takvim tanımlanana kadar Pazartesi–Cuma, günde 8 saat geçerlidir.')}</p>}
        {canManage &&
          (adding ? (
            <NewCalendar
              cals={cals}
              run={run}
              onDone={(id) => {
                setAdding(false)
                if (id) setSel(id)
              }}
            />
          ) : (
            <button className="cd-add" onClick={() => setAdding(true)}>
              + {t('Yeni takvim')}
            </button>
          ))}
      </aside>
      <div className="cd-main">
        {msg && (
          <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
            {msg.text}
          </p>
        )}
        {current && <Editor key={current.id} cal={current} all={cals} canManage={canManage} projects={projects} resources={resources} run={run} />}
      </div>
    </section>
  )
}

function WeekDots({ days }: { days: number[] }) {
  return (
    <span className="cd-dots" aria-label={days.map((d) => WEEKDAYS[d - 1]).join(', ')}>
      {WEEKDAYS.map((w, i) => (
        <i key={w} className={days.includes(i + 1) ? 'on' : ''}>
          {w.slice(0, 1)}
        </i>
      ))}
    </span>
  )
}

function CountrySelect({ value, disabled, onChange }: { value: string; disabled?: boolean; onChange: (v: string) => void }) {
  return (
    <select value={value} disabled={disabled} onChange={(e) => onChange(e.target.value)}>
      <option value="">{t('Seçilmedi')}</option>
      {COUNTRIES.map(([id, label]) => (
        <option key={id} value={id}>
          {label}
        </option>
      ))}
    </select>
  )
}

function ParentSelect({ value, cals, disabled, onChange }: { value: string; cals: Calendar[]; disabled?: boolean; onChange: (v: string) => void }) {
  return (
    <select value={value} disabled={disabled} onChange={(e) => onChange(e.target.value)}>
      <option value="">{t('Yok')}</option>
      {cals.map((c) => (
        <option key={c.id} value={c.id}>
          {c.name}
        </option>
      ))}
    </select>
  )
}

function NewCalendar({ cals, run, onDone }: { cals: Calendar[]; run: Run; onDone: (id: string | null) => void }) {
  const [form, setForm] = useState({ name: '', country: 'TR', parent: '' })
  async function create(e: FormEvent) {
    e.preventDefault()
    let id = ''
    const ok = await run(async () => {
      id = (await api<Calendar>('POST', '/calendars', { name: form.name, country: form.country || null, parent_id: form.parent || null, is_default: cals.length === 0 })).id
    }, t('{name} eklendi.', { name: form.name }))
    if (ok) onDone(id)
  }
  return (
    <form className="cd-new" onSubmit={create}>
      <label>
        {t('Takvim adı')}
        <input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} required maxLength={100} autoFocus />
      </label>
      <label>
        {t('Ülke')}
        <CountrySelect value={form.country} onChange={(country) => setForm({ ...form, country })} />
      </label>
      {cals.length > 0 && (
        <label>
          {t('Tatillerini devral')}
          <ParentSelect value={form.parent} cals={cals} onChange={(parent) => setForm({ ...form, parent })} />
        </label>
      )}
      <div className="row-actions">
        <button className="primary">{t('Ekle')}</button>
        <button type="button" className="link" onClick={() => onDone(null)}>
          {t('Vazgeç')}
        </button>
      </div>
    </form>
  )
}

// DayInfo is what a day is after the weekly pattern, inherited days and own days.
type DayInfo = { working: boolean; hours: number; own?: CalendarDay; inherited?: CalendarDay & { from: string } }
type Tab = 'year' | 'list' | 'usage'

function Editor({ cal, all, canManage, projects, resources, run }: { cal: Calendar; all: Calendar[]; canManage: boolean; projects: Project[]; resources: Resource[]; run: Run }) {
  const [year, setYear] = useState(() => Number(today().slice(0, 4)))
  // This calendar first, then its parents (their days apply unless overridden).
  const [chain, setChain] = useState<CalendarDetail[]>([])
  const [tab, setTab] = useState<Tab>('year')
  const [range, setRange] = useState<{ from: string; to: string } | null>(null)
  // Counts fresh picks: the form starts over, but keeps its text while the range is adjusted.
  const [pick, setPick] = useState(0)
  const [renaming, setRenaming] = useState<string | null>(null)
  const [removing, setRemoving] = useState(false)

  useEffect(() => {
    let live = true
    const ids: string[] = []
    for (let c: Calendar | undefined = cal; c && !ids.includes(c.id); c = all.find((x) => x.id === c?.parent_id)) ids.push(c.id)
    Promise.all(ids.map((id) => api<CalendarDetail>('GET', `/calendars/${id}?year=${year}`)))
      .then((r) => live && setChain(r))
      .catch(() => live && setChain([]))
    return () => {
      live = false
    }
  }, [cal, all, year])

  const days = useMemo(() => {
    const own = new Map((chain[0]?.exceptions ?? []).map((x) => [x.day, x]))
    const inherited = new Map<string, CalendarDay & { from: string }>()
    for (const c of chain.slice(1)) for (const x of c.exceptions) if (!inherited.has(x.day)) inherited.set(x.day, { ...x, from: c.name })
    return new Map(
      daysBetween(`${year}-01-01`, `${year}-12-31`).map((d): [string, DayInfo] => {
        const o = own.get(d)
        const i = o ? undefined : inherited.get(d)
        const x = o ?? i
        const working = x ? x.working : cal.working_days.includes(isoWeekday(d))
        return [d, { working, hours: working ? (x?.hours ?? cal.hours_per_day) : 0, own: o, inherited: i }]
      }),
    )
  }, [chain, cal, year])

  const patch = (body: Record<string, unknown>, ok: string) => run(() => api('PATCH', `/calendars/${cal.id}`, body), ok)
  const toggleDay = (d: number) => void patch({ working_days: cal.working_days.includes(d) ? cal.working_days.filter((x) => x !== d) : [...cal.working_days, d].sort() }, t('Çalışma günleri güncellendi.'))

  const showYear = (y: number) => {
    setYear(y)
    setRange(null)
  }
  const pickDay = (d: string, extend: boolean) => {
    if (extend && range) return setRange(d < range.from ? { from: d, to: range.to } : { from: range.from, to: d })
    setRange({ from: d, to: d })
    setPick(pick + 1)
  }

  const list = [...days.values()]
  const workDays = list.filter((d) => d.working).length
  const holidays = [...days].filter(([d, x]) => !x.working && (x.own || x.inherited) && cal.working_days.includes(isoWeekday(d))).length
  const short = list.filter((d) => d.working && d.hours < cal.hours_per_day).length
  const special = [...days].filter(([, x]) => x.own || x.inherited)
  const usage = projects.filter((p) => p.calendar_id === cal.id || (cal.is_default && !p.calendar_id)).length + resources.filter((r) => r.calendar_id === cal.id || (cal.is_default && !r.calendar_id)).length
  const tabs: [Tab, string][] = [['year', t('Yıl görünümü')], ['list', t('Özel günler ({n})', { n: special.length })], ...(canManage ? [['usage', t('Kullananlar ({n})', { n: usage })] as [Tab, string]] : [])]

  return (
    <>
      <header className="cd-head">
        {renaming === null ? (
          <h2>
            {cal.name}
            {cal.is_default && <em>{t('Varsayılan')}</em>}
          </h2>
        ) : (
          <form
            className="inline-form"
            onSubmit={(e) => {
              e.preventDefault()
              void patch({ name: renaming }, t('Takvimin adı değişti.')).then((ok) => ok && setRenaming(null))
            }}
          >
            <input aria-label={t('Takvim adı')} value={renaming} onChange={(e) => setRenaming(e.target.value)} required maxLength={100} autoFocus />
            <button className="primary">{t('Kaydet')}</button>
            <button type="button" className="link" onClick={() => setRenaming(null)}>
              {t('Vazgeç')}
            </button>
          </form>
        )}
        {canManage && renaming === null && (
          <div className="row-actions">
            <button className="link" onClick={() => setRenaming(cal.name)}>
              {t('Adını değiştir')}
            </button>
            {!cal.is_default && (
              <button className="link" onClick={() => void patch({ is_default: true }, t('{name} varsayılan takvim oldu.', { name: cal.name }))}>
                {t('Varsayılan yap')}
              </button>
            )}
            <button className="link" onClick={() => setRemoving(true)}>
              {t('Sil')}
            </button>
          </div>
        )}
      </header>
      {removing && (
        <div className="tp-confirm" role="alertdialog" aria-label={t('Takvimi sil')}>
          <p>{t('{name} silinsin mi? Bu işlem geri alınamaz.', { name: cal.name })}</p>
          <div className="row-actions">
            <button className="primary" onClick={() => void run(() => api('DELETE', `/calendars/${cal.id}`), t('Takvim silindi.')).then(() => setRemoving(false))}>
              {t('Sil')}
            </button>
            <button className="link" onClick={() => setRemoving(false)}>
              {t('Vazgeç')}
            </button>
          </div>
        </div>
      )}

      <div className="cd-rules">
        <div className="cd-field">
          <span>{t('Çalışma günleri')}</span>
          <div className="cd-week" role="group" aria-label={t('Çalışma günleri')}>
            {WEEKDAYS.map((w, i) => (
              <button key={w} aria-pressed={cal.working_days.includes(i + 1)} disabled={!canManage} onClick={() => toggleDay(i + 1)}>
                {w}
              </button>
            ))}
          </div>
        </div>
        <label className="cd-field">
          <span>{t('Günlük saat')}</span>
          <input key={cal.hours_per_day} type="number" min="0.5" max="24" step="0.5" defaultValue={cal.hours_per_day} disabled={!canManage} onBlur={(e) => Number(e.target.value) !== cal.hours_per_day && void patch({ hours_per_day: Number(e.target.value) }, t('Günlük saat güncellendi.'))} />
        </label>
        <label className="cd-field">
          <span>{t('Ülke')}</span>
          <CountrySelect value={cal.country ?? ''} disabled={!canManage} onChange={(v) => void patch({ country: v || null }, t('Ülke güncellendi.'))} />
        </label>
        <label className="cd-field">
          <span>{t('Tatillerini devraldığı takvim')}</span>
          <ParentSelect value={cal.parent_id ?? ''} cals={all.filter((c) => c.id !== cal.id)} disabled={!canManage} onChange={(v) => void patch({ parent_id: v || null }, t('Üst takvim güncellendi.'))} />
        </label>
      </div>

      <div className="tabs" role="tablist">
        {tabs.map(([id, label]) => (
          <button key={id} role="tab" aria-selected={tab === id} className={tab === id ? 'active' : ''} onClick={() => setTab(id)}>
            {label}
          </button>
        ))}
      </div>

      {tab !== 'usage' && (
        <div className="cd-year-bar">
          <button className="chip" aria-label={t('Önceki yıl')} onClick={() => showYear(year - 1)}>
            ‹
          </button>
          <b>{year}</b>
          <button className="chip" aria-label={t('Sonraki yıl')} onClick={() => showYear(year + 1)}>
            ›
          </button>
          <span className="muted">{t('{d} iş günü · {h} çalışma saati · hafta içine denk gelen {o} tatil · {s} kısa gün', { d: workDays, h: num(list.reduce((n, d) => n + d.hours, 0)), o: holidays, s: short })}</span>
          {canManage && cal.country && (
            <button className="chip" onClick={() => void run(() => api('POST', `/calendars/${cal.id}/holidays`, { year }), t('{year} sabit tarihli resmî tatilleri eklendi.', { year }))}>
              {t('{year} resmî tatillerini ekle', { year })}
            </button>
          )}
        </div>
      )}

      {tab === 'year' && (
        <div className={canManage ? 'cd-year with-form' : 'cd-year'}>
          <div>
            <div className="cd-months">
              {Array.from({ length: 12 }, (_, m) => (
                <Month key={m} first={addMonths(`${year}-01-01`, m)} days={days} range={range} onPick={canManage ? pickDay : undefined} />
              ))}
            </div>
            <div className="cd-legend small muted">
              <span>
                <i className="off" /> {t('Hafta tatili')}
              </span>
              <span>
                <i className="holiday" /> {t('Tatil')}
              </span>
              <span>
                <i className="short" /> {t('Kısa gün')}
              </span>
              <span>
                <i className="extra" /> {t('Ek çalışma günü')}
              </span>
              <span>
                <i className="holiday inherited" /> {t('Üst takvimden')}
              </span>
            </div>
          </div>
          {canManage && <DayForm key={pick} cal={cal} range={range} info={range ? days.get(range.from) : undefined} days={days} run={run} onRange={setRange} />}
        </div>
      )}
      {tab === 'list' && (
        <DayList
          items={special}
          onEdit={
            canManage
              ? (d) => {
                  pickDay(d, false)
                  setTab('year')
                }
              : undefined
          }
          onRemove={canManage ? (d) => void run(() => api('DELETE', `/calendars/${cal.id}/days/${d}`), t('Gün silindi.')) : undefined}
        />
      )}
      {tab === 'usage' && (
        <div className="cd-usage">
          <Users title={t('Projeler')} add={t('Proje ekle…')} cal={cal} items={projects.map((p) => ({ id: p.key, label: `${p.key} · ${p.name}`, calendar: p.calendar_id }))} onSet={(id, v) => void run(() => api('PATCH', `/projects/${id}`, { calendar_id: v }), t('{key} takvimi güncellendi.', { key: id }))} />
          <Users title={t('Kişiler ve kaynaklar')} add={t('Kişi ekle…')} cal={cal} items={resources.map((r) => ({ id: r.id, label: r.display_name, calendar: r.calendar_id }))} onSet={(id, v) => void run(() => api('PATCH', `/resources/${id}`, { calendar_id: v }), t('{key} takvimi güncellendi.', { key: resources.find((r) => r.id === id)?.display_name }))} />
        </div>
      )}
    </>
  )
}

function dayClass(x: DayInfo | undefined, weekly: boolean): string {
  if (!x) return ''
  const special = x.own ?? x.inherited
  if (!special) return weekly ? '' : 'off'
  const kind = !x.working ? 'holiday' : special.hours ? 'short' : 'extra'
  return x.inherited ? `${kind} inherited` : kind
}

function dayTitle(d: string, x: DayInfo | undefined): string {
  const s = x?.own ?? x?.inherited
  if (!x || !s) return dmy(d)
  const what = !x.working ? t('Tatil') : s.hours ? t('Kısa gün, {hours} sa', { hours: num(s.hours) }) : t('Ek çalışma günü')
  return [`${dmy(d)} · ${what}`, builtin(s.note), x.inherited && t('{name} takviminden', { name: x.inherited.from })].filter(Boolean).join('\n')
}

function Month({ first, days, range, onPick }: { first: string; days: Map<string, DayInfo>; range: { from: string; to: string } | null; onPick?: (d: string, extend: boolean) => void }) {
  const now = today()
  return (
    <div className="cd-month">
      <h4>{fmtDay(first, { month: 'long' })}</h4>
      <div className="cd-grid">
        {WEEKDAYS.map((w) => (
          <small key={w}>{w}</small>
        ))}
        {daysBetween(first, addDays(addMonths(first, 1), -1)).map((d, i) => {
          const x = days.get(d)
          const on = range && d >= range.from && d <= range.to
          return (
            <button key={d} className={`${dayClass(x, !!x?.working)}${d === now ? ' today' : ''}${on ? ' picked' : ''}`} style={i === 0 ? { gridColumnStart: isoWeekday(d) } : undefined} title={dayTitle(d, x)} aria-label={dayTitle(d, x)} disabled={!onPick} onClick={(e) => onPick?.(d, e.shiftKey)}>
              {Number(d.slice(8))}
            </button>
          )
        })}
      </div>
    </div>
  )
}

type Kind = 'holiday' | 'short' | 'extra'

// DayForm sets one day or a range (a religious holiday, a bridge day).
function DayForm({ cal, range, info, days, run, onRange }: { cal: Calendar; range: { from: string; to: string } | null; info?: DayInfo; days: Map<string, DayInfo>; run: Run; onRange: (r: { from: string; to: string } | null) => void }) {
  const known = info?.own ?? info?.inherited
  const [kind, setKind] = useState<Kind>(known?.working ? (known.hours ? 'short' : 'extra') : 'holiday')
  const [hours, setHours] = useState(String(known?.hours ?? cal.hours_per_day / 2))
  const [note, setNote] = useState(builtin(known?.note) ?? '')
  const [busy, setBusy] = useState(false)
  if (!range)
    return (
      <aside className="cd-form">
        <h3>{t('Gün düzenle')}</h3>
        <p className="muted">{t('Tatil, kısa gün ya da ek çalışma günü tanımlamak için takvimde bir güne tıklayın. Birden çok gün için son güne Shift ile tıklayın.')}</p>
        <p className="muted small">{t('Bayramlar ve ay takvimine bağlı tatiller (Ramazan, Kurban, Seollal, Chuseok) her yıl değişir; bunları gün olarak ekleyin.')}</p>
      </aside>
    )
  const count = diffDays(range.from, range.to) + 1
  const list = daysBetween(range.from, range.to)
  const own = list.filter((d) => days.get(d)?.own)
  const each = async (ds: string[], fn: (d: string) => Promise<unknown>, ok: string) => {
    setBusy(true)
    const done = await run(async () => {
      for (const d of ds) await fn(d)
    }, ok)
    setBusy(false)
    if (done) onRange(null)
  }
  return (
    <form
      className="cd-form"
      onSubmit={(e) => {
        e.preventDefault()
        void each(list, (d) => api('PUT', `/calendars/${cal.id}/days/${d}`, { working: kind !== 'holiday', hours: kind === 'short' ? Number(hours.replace(',', '.')) : null, note: note || null }), count === 1 ? t('{day} kaydedildi.', { day: dmy(range.from) }) : t('{n} gün kaydedildi.', { n: count }))
      }}
    >
      <h3>{count === 1 ? fmtDay(range.from, { day: 'numeric', month: 'long', weekday: 'long' }) : t('{n} gün', { n: count })}</h3>
      <div className="cd-dates">
        <label>
          {t('Başlangıç')}
          <input type="date" value={range.from} onChange={(e) => e.target.value && onRange({ from: e.target.value, to: e.target.value > range.to ? e.target.value : range.to })} />
        </label>
        <label>
          {t('Bitiş')}
          <input type="date" value={range.to} min={range.from} onChange={(e) => e.target.value >= range.from && onRange({ from: range.from, to: e.target.value })} />
        </label>
      </div>
      <div className="seg" role="group" aria-label={t('Tür')}>
        {([['holiday', t('Tatil')], ['short', t('Kısa gün')], ['extra', t('Çalışma günü')]] as [Kind, string][]).map(([id, label]) => (
          <button key={id} type="button" aria-pressed={kind === id} onClick={() => setKind(id)}>
            {label}
          </button>
        ))}
      </div>
      {kind === 'short' && (
        <label>
          {t('Çalışılacak saat')}
          <input inputMode="decimal" value={hours} onChange={(e) => setHours(e.target.value)} required />
        </label>
      )}
      <label>
        {t('Açıklama')}
        <input placeholder={t('ör. Ramazan Bayramı')} value={note} onChange={(e) => setNote(e.target.value)} maxLength={200} />
      </label>
      {info?.inherited && <p className="muted small">{t('Bu gün {name} takviminden geliyor; kaydederseniz bu takvimde sizin tanımınız geçerli olur.', { name: info.inherited.from })}</p>}
      {count > MAX_RANGE && <p className="error">{t('Bir seferde en çok {n} gün.', { n: MAX_RANGE })}</p>}
      <div className="row-actions">
        <button className="primary" disabled={busy || count > MAX_RANGE}>
          {t('Kaydet')}
        </button>
        {own.length > 0 && (
          <button type="button" className="link" disabled={busy} onClick={() => void each(own, (d) => api('DELETE', `/calendars/${cal.id}/days/${d}`), t('Özel gün tanımı kaldırıldı.'))}>
            {t('Tanımı kaldır')}
          </button>
        )}
        <button type="button" className="link" onClick={() => onRange(null)}>
          {t('Vazgeç')}
        </button>
      </div>
    </form>
  )
}

function DayList({ items, onEdit, onRemove }: { items: [string, DayInfo][]; onEdit?: (d: string) => void; onRemove?: (d: string) => void }) {
  if (items.length === 0) return <p className="muted">{t('Bu yıl için özel gün yok.')}</p>
  return (
    <table className="grid">
      <thead>
        <tr>
          <th>{t('Gün')}</th>
          <th>{t('Tür')}</th>
          <th>{t('Açıklama')}</th>
          <th>{t('Kaynağı')}</th>
          <th />
        </tr>
      </thead>
      <tbody>
        {items.map(([d, x]) => {
          const s = (x.own ?? x.inherited)!
          return (
            <tr key={d}>
              <td>
                {dmy(d)} <span className="muted small">{WEEKDAYS[isoWeekday(d) - 1]}</span>
              </td>
              <td>{!s.working ? t('Tatil') : s.hours ? t('Kısa gün, {hours} sa', { hours: num(s.hours) }) : t('Ek çalışma günü')}</td>
              <td>{builtin(s.note) ?? ''}</td>
              <td className="muted">{x.inherited ? x.inherited.from : t('Bu takvim')}</td>
              <td className="actions-cell">
                {onEdit && (
                  <button className="link" onClick={() => onEdit(d)}>
                    {t('Düzenle')}
                  </button>
                )}
                {onRemove && x.own && (
                  <button className="link" onClick={() => onRemove(d)}>
                    {t('Sil')}
                  </button>
                )}
              </td>
            </tr>
          )
        })}
      </tbody>
    </table>
  )
}

// Users: the projects or people on this calendar; adding one moves it here.
function Users({ title, add, cal, items, onSet }: { title: string; add: string; cal: Calendar; items: { id: string; label: string; calendar: string | null }[]; onSet: (id: string, calendar: string | null) => void }) {
  const here = items.filter((x) => x.calendar === cal.id || (cal.is_default && !x.calendar))
  const others = items.filter((x) => !here.includes(x))
  return (
    <div>
      <h3>
        {title} <span className="muted">{here.length}</span>
      </h3>
      {others.length > 0 && (
        <select aria-label={add} value="" onChange={(e) => e.target.value && onSet(e.target.value, cal.id)}>
          <option value="">{add}</option>
          {others.map((x) => (
            <option key={x.id} value={x.id}>
              {x.label}
            </option>
          ))}
        </select>
      )}
      <ul>
        {here.map((x) => (
          <li key={x.id}>
            <span>{x.label}</span>
            {!x.calendar ? (
              <span className="muted small">{t('varsayılan olarak')}</span>
            ) : (
              !cal.is_default && (
                <button className="link" onClick={() => onSet(x.id, null)}>
                  {t('Varsayılana döndür')}
                </button>
              )
            )}
          </li>
        ))}
        {here.length === 0 && <li className="muted">{t('Kullanan yok.')}</li>}
      </ul>
    </div>
  )
}
