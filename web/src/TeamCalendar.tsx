import { Fragment, useEffect, useMemo, useState, type CSSProperties } from 'react'
import { api, LEAVE_KIND_LABELS, type TeamAbsence, type TeamBar, type TeamCalendar as Report, type TeamRow } from './api'
import { addDays, addMonths, daysBetween, diffDays, fmtDay, isoWeekday, mondayOf, today } from './dates'
import { dmy, num, t } from './i18n'
import { builtin } from './i18n/server'

// Team calendar (ADR 0051): people as rows, days as columns; a cell shows the
// projects the person works on, leave, a day off, or nothing (free). Day and
// week show the detail of each cell, longer ranges draw one bar per project.

type View = 'day' | 'week' | 'month' | 'quarter' | 'year'
const VIEWS: [View, string][] = [['day', t('Günlük')], ['week', t('Haftalık')], ['month', t('Aylık')], ['quarter', t('3 aylık')], ['year', t('Yıllık')]]
const VIEW_KEY = 'hpm.teamcal.view'
// Narrowest day column in px; the track grows to fill the screen.
const MIN_DAY: Record<View, number> = { day: 320, week: 118, month: 27, quarter: 10, year: 2.5 }
const LANE = 22

// Project colours, neighbours far apart: nine hues, then the same ones darker.
// Colour only helps to scan; the project key is written or in the tooltip.
const HUES = [215, 25, 165, 285, 345, 95, 250, 190, 5]

function colorOf(slot: number): CSSProperties {
  return { '--c': `hsl(${HUES[slot % HUES.length]} 62% ${Math.floor(slot / HUES.length) % 2 ? 32 : 54}%)` } as CSSProperties
}

function savedView(): View {
  try {
    const v = localStorage.getItem(VIEW_KEY)
    if (VIEWS.some(([id]) => id === v)) return v as View
  } catch {
    // storage blocked
  }
  return 'month'
}

function rangeOf(view: View, anchor: string): [string, string] {
  switch (view) {
    case 'day':
      return [anchor, anchor]
    case 'week':
      return [mondayOf(anchor), addDays(mondayOf(anchor), 6)]
    case 'month':
      return [addMonths(anchor, 0), addDays(addMonths(anchor, 1), -1)]
    case 'quarter':
      return [addMonths(anchor, 0), addDays(addMonths(anchor, 3), -1)]
    case 'year':
      return [`${anchor.slice(0, 4)}-01-01`, `${anchor.slice(0, 4)}-12-31`]
  }
}

function step(view: View, anchor: string, dir: 1 | -1): string {
  if (view === 'day') return addDays(anchor, dir)
  if (view === 'week') return addDays(anchor, 7 * dir)
  return addMonths(anchor, dir * (view === 'month' ? 1 : view === 'quarter' ? 3 : 12))
}

function rangeLabel(view: View, from: string, to: string): string {
  if (view === 'day') return fmtDay(from, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' })
  if (view === 'month') return fmtDay(from, { month: 'long', year: 'numeric' })
  if (view === 'year') return from.slice(0, 4)
  if (view === 'quarter') return `${fmtDay(from, { month: 'long', year: 'numeric' })} – ${fmtDay(to, { month: 'long', year: 'numeric' })}`
  return `${fmtDay(from, { day: 'numeric', month: 'long' })} – ${fmtDay(to, { day: 'numeric', month: 'long', year: 'numeric' })}`
}

const inRange = (x: { from: string; to: string }, day: string) => x.from <= day && day <= x.to

function absenceText(a: TeamAbsence): string {
  if (a.kind === 'off') return t('Çalışma günü değil')
  if (a.kind === 'holiday') return a.note ? t('Tatil: {note}', { note: builtin(a.note) }) : t('Tatil')
  if (a.kind === 'trip') return a.note ? t('Seyahatte: {place}', { place: a.note }) : t('Seyahatte')
  const kind = a.leave_kind ? LEAVE_KIND_LABELS[a.leave_kind] : ''
  const text = a.hours ? t('İzinli, günde {hours} sa', { hours: num(a.hours) }) : t('İzinde')
  return kind ? `${text} · ${kind}` : text
}

function absenceTitle(a: TeamAbsence): string {
  const range = a.from === a.to ? dmy(a.from) : `${dmy(a.from)} – ${dmy(a.to)}`
  return `${absenceText(a)}\n${range}${a.kind === 'leave' && a.planned && !a.hours ? '\n' + t('Bu günlere iş de planlanmış.') : ''}`
}

const hoursText = (h: number | null) => (h === null ? '' : t('{hours} sa', { hours: num(h, 1) }))

// Merged is one stretch of work on a project, whatever the hours per day.
type Merged = { key: string; from: string; to: string; parts: TeamBar[] }

// mergeBars joins consecutive stretches per project; bridge also joins over
// weekends and holidays (year view, where a day is a few pixels).
function mergeBars(row: TeamRow, bridge: boolean): Merged[] {
  const gap = (from: string, to: string) => daysBetween(from, to).every((d) => bridge && row.absences.some((a) => a.kind !== 'leave' && a.kind !== 'trip' && inRange(a, d)))
  const last = new Map<string, Merged>()
  const out: Merged[] = []
  for (const b of [...row.bars].sort((x, y) => x.from.localeCompare(y.from))) {
    const m = last.get(b.project_key)
    if (m && gap(addDays(m.to, 1), addDays(b.from, -1))) {
      m.to = b.to
      m.parts.push(b)
      continue
    }
    const n = { key: b.project_key, from: b.from, to: b.to, parts: [b] }
    last.set(b.project_key, n)
    out.push(n)
  }
  return out
}

// lanes stacks bars that overlap in time.
function lanes(bars: Merged[]): { lane: number; bar: Merged }[] {
  const ends: string[] = []
  return bars.map((bar) => {
    let lane = ends.findIndex((e) => e < bar.from)
    if (lane < 0) lane = ends.length
    ends[lane] = bar.to
    return { lane, bar }
  })
}

// joinLeave draws one stretch of leave as one block, planned work or not.
function joinLeave(list: TeamAbsence[]): TeamAbsence[] {
  const out: TeamAbsence[] = []
  for (const a of list) {
    const p = out[out.length - 1]
    if (p && a.kind === 'leave' && p.kind === 'leave' && p.leave_kind === a.leave_kind && p.hours === a.hours && addDays(p.to, 1) === a.from) out[out.length - 1] = { ...p, to: a.to, planned: p.planned || a.planned }
    else out.push(a)
  }
  return out
}

type Project = { name: string; style: CSSProperties }

export default function TeamCalendar() {
  const [view, setView] = useState<View>(savedView)
  const [anchor, setAnchor] = useState(today)
  // The view the loaded report belongs to: the old one stays until the new one arrives.
  const [data, setData] = useState<{ view: View; r: Report } | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [q, setQ] = useState('')
  const [dept, setDept] = useState('')
  const [project, setProject] = useState<string | null>(null)
  const [onlyFree, setOnlyFree] = useState(false)
  const [generic, setGeneric] = useState(false)
  const [from, to] = rangeOf(view, anchor)

  useEffect(() => {
    let live = true
    api<Report>('GET', `/team-calendar?from=${from}&to=${to}`)
      .then((r) => {
        if (!live) return
        setData({ view, r })
        setError(null)
      })
      .catch((e: Error) => live && setError(e.message))
    return () => {
      live = false
    }
  }, [view, from, to])

  const show = (v: View, day?: string) => {
    setView(v)
    if (day) setAnchor(day)
    try {
      localStorage.setItem(VIEW_KEY, v)
    } catch {
      // storage blocked
    }
  }

  const projects = useMemo(() => {
    const m = new Map<string, Project>()
    for (const p of data?.r.projects ?? []) m.set(p.key, { name: p.name, style: colorOf(p.slot) })
    return m
  }, [data])
  // A project filter from another range may not exist in this one.
  const filter = project !== null && (projects.has(project) || project === '') ? project : null
  const all = data?.r.rows ?? []
  const departments = [...new Set(all.map((r) => r.department).filter((d): d is string => !!d))].sort((a, b) => a.localeCompare(b))
  const needle = q.trim().toLocaleLowerCase()
  const rows = all.filter(
    (r) =>
      (generic || !r.generic) &&
      (!dept || r.department === dept) &&
      (!onlyFree || r.free_days > 0) &&
      (filter === null || r.bars.some((b) => b.project_key === filter)) &&
      (!needle || `${r.name} ${r.role_name ?? ''}`.toLocaleLowerCase().includes(needle)),
  )
  const groups = [...new Set(rows.map((r) => r.department ?? ''))].sort((a, b) => (a === '' ? 1 : b === '' ? -1 : a.localeCompare(b)))
  const sum = (f: (r: TeamRow) => number) => num(rows.reduce((n, r) => n + f(r), 0))
  const masked = all.some((r) => r.bars.some((b) => b.project_key === ''))

  return (
    <div className="page tc-page">
      <div className="tc-toolbar">
        <div className="tc-nav">
          <button className="chip" onClick={() => setAnchor(today())}>
            {t('Bugün')}
          </button>
          <button className="chip" aria-label={t('Önceki')} onClick={() => setAnchor(step(view, anchor, -1))}>
            ‹
          </button>
          <button className="chip" aria-label={t('Sonraki')} onClick={() => setAnchor(step(view, anchor, 1))}>
            ›
          </button>
          <h2 aria-live="polite">{rangeLabel(view, from, to)}</h2>
          <input type="date" aria-label={t('Tarihe git')} title={t('Tarihe git')} value={anchor} onChange={(e) => e.target.value && setAnchor(e.target.value)} />
        </div>
        <div className="seg" role="group" aria-label={t('Görünüm')}>
          {VIEWS.map(([id, label]) => (
            <button key={id} aria-pressed={view === id} onClick={() => show(id)}>
              {label}
            </button>
          ))}
        </div>
      </div>

      <div className="tc-filters">
        <input type="search" placeholder={t('Kişi ya da rol ara')} aria-label={t('Kişi ya da rol ara')} value={q} onChange={(e) => setQ(e.target.value)} />
        {departments.length > 1 && (
          <select aria-label={t('Departman')} value={dept} onChange={(e) => setDept(e.target.value)}>
            <option value="">{t('Tüm departmanlar')}</option>
            {departments.map((d) => (
              <option key={d}>{d}</option>
            ))}
          </select>
        )}
        <label>
          <input type="checkbox" checked={onlyFree} onChange={(e) => setOnlyFree(e.target.checked)} /> {t('Yalnızca boş günü olanlar')}
        </label>
        {all.some((r) => r.generic) && (
          <label>
            <input type="checkbox" checked={generic} onChange={(e) => setGeneric(e.target.checked)} /> {t('Dış ve genel kaynaklar')}
          </label>
        )}
        <span className="tc-sum muted">{t('{n} kişi · {busy} dolu, {free} boş, {leave} izinli gün', { n: rows.length, busy: sum((r) => r.busy_days), free: sum((r) => r.free_days), leave: sum((r) => r.leave_days) })}</span>
      </div>

      <div className="tc-legend">
        {[...projects].map(([key, p]) => (
          <button key={key} className="tc-key" style={p.style} title={p.name} aria-pressed={filter === key} onClick={() => setProject(filter === key ? null : key)}>
            <i /> {key}
          </button>
        ))}
        {masked && (
          <button className="tc-key tc-masked" title={t('Göremediğiniz bir projede çalışıyor')} aria-pressed={filter === ''} onClick={() => setProject(filter === '' ? null : '')}>
            <i /> {t('Başka proje')}
          </button>
        )}
        <span className="tc-key-static">
          <i className="tc-leave" /> {t('İzinde')}
        </span>
        <span className="tc-key-static">
          <i className="tc-trip" /> {t('Seyahatte')}
        </span>
        <span className="tc-key-static">
          <i className="tc-holiday" /> {t('Tatil')}
        </span>
        <span className="tc-key-static">
          <i className="tc-free" /> {t('Boş')}
        </span>
      </div>

      {error && <p className="error">{error}</p>}
      {!data && !error && <p className="muted">{t('Yükleniyor…')}</p>}
      {data && rows.length === 0 && <p className="muted">{all.length === 0 ? t('Gösterilecek kişi yok. Kişiler, Kaynaklar ekranında tanımlanır.') : t('Süzgece uyan kişi yok.')}</p>}
      {data && rows.length > 0 && (
        <div className={`tc tc-${data.view}`} style={{ '--n': diffDays(data.r.from, data.r.to) + 1, '--min': `${MIN_DAY[data.view]}px` } as CSSProperties}>
          <Head view={data.view} from={data.r.from} to={data.r.to} onOpen={show} />
          {groups.map((g) => (
            <Fragment key={g}>
              {groups.length > 1 && (
                <div className="tc-group">
                  <span>{g || t('Departmanı yok')}</span>
                </div>
              )}
              {rows
                .filter((r) => (r.department ?? '') === g)
                .map((r) => (
                  <div key={r.resource_id} className="tc-row">
                    <div className="tc-who">
                      <b title={r.name}>
                        {r.name}
                        {r.me && <span className="muted"> {t('(siz)')}</span>}
                      </b>
                      <span className="muted">
                        <span title={r.role_name ?? ''}>{r.role_name ?? ''}</span>
                        {data.view !== 'day' && <em className={r.free_days ? 'has' : ''}>{t('{n} gün boş', { n: r.free_days })}</em>}
                      </span>
                    </div>
                    {data.view === 'day' || data.view === 'week' ? <Cells row={r} from={data.r.from} to={data.r.to} projects={projects} filter={filter} detail={data.view === 'day'} /> : <Timeline row={r} from={data.r.from} to={data.r.to} projects={projects} filter={filter} view={data.view} />}
                  </div>
                ))}
            </Fragment>
          ))}
        </div>
      )}
      <p className="muted small">
        {data?.r.scope === 'team' ? t('Kendinizi ve projelerinizdeki kişileri görüyorsunuz.') + ' ' : data?.r.scope === 'own' ? t('Yalnızca kendi satırınızı görüyorsunuz.') + ' ' : ''}
        {t('Dolu günler, kişinin atandığı işlerin planlanan başlangıç ve bitiş tarihlerinden gelir. Tarihi olmayan işler takvimde görünmez.')}
      </p>
    </div>
  )
}

function Head({ view, from, to, onOpen }: { view: View; from: string; to: string; onOpen: (v: View, day: string) => void }) {
  const days = daysBetween(from, to)
  const now = today()
  const months = days.filter((d, i) => i === 0 || d.endsWith('-01'))
  const at = (d: string, len: number): CSSProperties => ({ left: `calc(100% * ${diffDays(from, d)} / var(--n))`, width: `calc(100% * ${len} / var(--n))` })
  const monthDays = (m: string) => diffDays(m, addMonths(m, 1))
  return (
    <div className="tc-row tc-head">
      <div className="tc-who">{t('Ekip')}</div>
      <div className="tc-track">
        {(view === 'quarter' || view === 'year') &&
          months.map((m) => (
            <button key={m} className="tc-h tc-h-month" style={at(m, monthDays(m))} title={t('Ayı aç')} onClick={() => onOpen('month', m)}>
              {fmtDay(m, { month: view === 'year' ? 'short' : 'long' })}
            </button>
          ))}
        {view === 'quarter' &&
          days
            .filter((d) => isoWeekday(d) === 1 && diffDays(d, to) >= 2)
            .map((d) => (
              <button key={d} className="tc-h tc-h-week" style={at(d, Math.min(7, diffDays(d, to) + 1))} title={t('Haftayı aç')} onClick={() => onOpen('week', d)}>
                {Number(d.slice(8))}
              </button>
            ))}
        {(view === 'month' || view === 'week' || view === 'day') &&
          days.map((d) => (
            <button key={d} className={`tc-h tc-h-day${d === now ? ' today' : ''}${isoWeekday(d) > 5 ? ' we' : ''}`} style={at(d, 1)} title={dmy(d)} onClick={() => onOpen('day', d)}>
              <small>{fmtDay(d, { weekday: view === 'day' ? 'long' : 'short' })}</small>
              <b>{view === 'month' ? Number(d.slice(8)) : fmtDay(d, { day: 'numeric', month: view === 'day' ? 'long' : 'short' })}</b>
            </button>
          ))}
      </div>
    </div>
  )
}

const dim = (filter: string | null, key: string) => (filter !== null && filter !== key ? ' dim' : '')

// Day and week: what fills each cell, in words.
function Cells({ row, from, to, projects, filter, detail }: { row: TeamRow; from: string; to: string; projects: Map<string, Project>; filter: string | null; detail: boolean }) {
  const now = today()
  return (
    <div className="tc-track tc-cells">
      {daysBetween(from, to).map((d) => {
        const a = row.absences.find((x) => inRange(x, d))
        const bars = row.bars.filter((b) => inRange(b, d))
        const whole = a && !a.hours
        return (
          <div key={d} className={`tc-cell${d === now ? ' today' : ''}${whole ? ` tc-${a.kind}` : ''}`} title={a ? absenceTitle(a) : undefined}>
            {a && (a.kind !== 'off' || detail) && (
              <span className={a.kind === 'leave' || a.kind === 'trip' ? `tc-tag ${a.kind}` : 'tc-tag'}>
                {absenceText(a)}
                {a.kind === 'leave' && whole && a.planned && <span aria-label={t('Bu günlere iş de planlanmış.')}> ⚠</span>}
              </span>
            )}
            {bars.map((b) => (
              <div key={b.project_key} className={`tc-chip${b.project_key ? '' : ' tc-masked'}${dim(filter, b.project_key)}`} style={projects.get(b.project_key)?.style}>
                <span title={projects.get(b.project_key)?.name}>
                  <b>{b.project_key || t('Başka proje')}</b>
                  {detail && ` ${projects.get(b.project_key)?.name ?? ''}`}
                </span>
                <span className="tc-hours">{hoursText(b.hours)}</span>
                {detail && b.items && (
                  <ul>
                    {b.items.map((i) => (
                      <li key={i.key}>
                        <span className="muted">{i.key}</span> {i.title} <span className="muted">{hoursText(i.hours)}</span>
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            ))}
            {!whole && bars.length === 0 && <span className="tc-empty">{t('Boş')}</span>}
          </div>
        )
      })}
    </div>
  )
}

// Month and longer: one bar per project, absences behind them.
function Timeline({ row, from, to, projects, filter, view }: { row: TeamRow; from: string; to: string; projects: Map<string, Project>; filter: string | null; view: View }) {
  const year = view === 'year'
  // Whether text of n characters fits the narrowest these days can be.
  const fits = (a: string, b: string, n: number) => (diffDays(a, b) + 1) * MIN_DAY[view] >= n * 6 + 6
  const placed = useMemo(() => lanes(mergeBars(row, year)), [row, year])
  const count = Math.max(1, ...placed.map((p) => p.lane + 1))
  const now = today()
  const at = (a: string, b: string): CSSProperties => ({ left: `calc(100% * ${diffDays(from, a)} / var(--n))`, width: `calc(100% * ${diffDays(a, b) + 1} / var(--n))` })
  const months = view !== 'month' ? daysBetween(from, to).filter((d) => d.endsWith('-01') && d !== from) : []
  return (
    <div className="tc-track" style={{ minHeight: Math.max(44, 8 + count * LANE) }}>
      {joinLeave(row.absences)
        .filter((a) => !(year && a.kind === 'off'))
        .map((a) => (
          <div key={a.kind + a.from} className={`tc-abs tc-${a.kind}${a.hours ? ' part' : ''}`} style={at(a.from, a.to)} title={absenceTitle(a)}>
            {a.kind === 'leave' && !a.hours && fits(a.from, a.to, t('İzinde').length) && <span>{t('İzinde')}</span>}
            {a.kind === 'trip' && !row.bars.some((b) => b.from <= a.to && b.to >= a.from) && fits(a.from, a.to, t('Seyahatte').length) && <span>{t('Seyahatte')}</span>}
          </div>
        ))}
      {months.map((m) => (
        <i key={m} className="tc-line" style={{ left: at(m, m).left }} />
      ))}
      {now >= from && now <= to && <i className="tc-now" style={at(now, now)} />}
      {placed.map(({ lane, bar }) => {
        const p = projects.get(bar.key)
        const hours = bar.parts.every((x) => x.hours === bar.parts[0].hours) ? hoursText(bar.parts[0].hours) : ''
        const items = [...new Map(bar.parts.flatMap((x) => x.items ?? []).map((i) => [i.key, i.title]))]
        const title = [bar.key ? `${bar.key} · ${p?.name ?? ''}` : t('Göremediğiniz bir projede çalışıyor'), `${dmy(bar.from)} – ${dmy(bar.to)}${hours ? ` · ${t('günde {hours}', { hours })}` : ''}`, ...items.slice(0, 8).map(([k, v]) => `${k} ${v}`), ...(items.length > 8 ? ['…'] : [])].join('\n')
        return (
          <div key={bar.key + bar.from} className={`tc-bar${bar.key ? '' : ' tc-masked'}${dim(filter, bar.key)}`} style={{ ...p?.style, ...at(bar.from, bar.to), top: 4 + lane * LANE }} title={title}>
            {(fits(bar.from, bar.to, bar.key.length) || view === 'month') && <span>{bar.key || t('Başka proje')}</span>}
          </div>
        )
      })}
    </div>
  )
}
