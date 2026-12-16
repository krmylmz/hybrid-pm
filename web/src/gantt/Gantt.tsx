import { useCallback, useEffect, useMemo, useRef, useState, type PointerEvent as ReactPointerEvent } from 'react'
import { api, ApiError, money, type Baseline, type BaselineComparison, type BaselineRow, type Dependency, type ScheduleResult, type ScheduledItem } from '../api'
import { dayOf, formatDay, parseDay, parts, today, WorkCalendar, type Day } from './time'
import { t } from '../i18n'

// Gantt view (FR-401, FR-403, FR-406) on the scheduling API (ADR 0008).
// The server computes every date; this component only draws the preview and
// turns gestures into ordinary API writes, then asks for a new preview:
//   * drag a bar: start no earlier than the dropped day (MS Project style),
//   * drag a bar's right edge: duration in working days of the project calendar,
//   * drag from the dot after a bar onto another bar: finish-to-start link.
// Rows are virtualised (only visible rows render), so 5,000 rows stay cheap.

const ROW = 28
const HEADER = 44
// The left grid's columns: fixed widths except the name, which takes the
// rest of the grid. Users resize columns and the grid/chart split by
// dragging (pilot feedback); the layout is remembered per browser.
type ColKey = 'wbs' | 'dur' | 'start' | 'finish' | 'var'
type Layout = { grid: number; cols: Record<ColKey, number> }
const DEFAULT_LAYOUT: Layout = { grid: 572, cols: { wbs: 64, dur: 48, start: 84, finish: 84, var: 46 } }
const LAYOUT_KEY = 'hpm.gantt.layout'
const MIN_COL = 28
const MIN_NAME = 80
const GAPS = 16 + 6 * 5 // grid padding + gaps between the 6 cells
function loadLayout(): Layout {
  try {
    const l = JSON.parse(localStorage.getItem(LAYOUT_KEY) ?? '') as Layout
    if (typeof l.grid === 'number' && l.cols && (Object.keys(DEFAULT_LAYOUT.cols) as ColKey[]).every((k) => typeof l.cols[k] === 'number')) return l
  } catch {
    // no saved layout
  }
  return DEFAULT_LAYOUT
}
const fixedWidth = (l: Layout) => Object.values(l.cols).reduce((a, b) => a + b, 0) + GAPS
const BUFFER = 8 // extra rows rendered above and below the viewport

type Zoom = 'day' | 'week' | 'month' | 'quarter'
const PX_PER_DAY: Record<Zoom, number> = { day: 28, week: 10, month: 3, quarter: 1.2 }
const ZOOM_LABEL: Record<Zoom, string> = { day: t('Gün'), week: t('Hafta'), month: t('Ay'), quarter: t('Çeyrek') }
const MONTHS = [t('Oca'), t('Şub'), t('Mar'), t('Nis'), t('May'), t('Haz'), t('Tem'), t('Ağu'), t('Eyl'), t('Eki'), t('Kas'), t('Ara')]

type Row = { it: ScheduledItem; start: Day; finish: Day; depth: number; hasKids: boolean }
type Drag =
  | { kind: 'move' | 'resize'; row: Row; x0: number; dx: number }
  | { kind: 'link'; row: Row; x0: number; y0: number; x: number; y: number }

// MultiGantt is the multi-project plan (FR-410): projects under summary rows.
type MultiGanttResult = Omit<ScheduleResult, 'saved' | 'changed' | 'warnings'> & {
  projects: { key: string; name: string; finish_date: string; warnings?: string[] }[]
  dependencies: Dependency[]
  warnings?: string[]
}

// With projects set the view is the read-only multi-project Gantt (FR-410):
// those projects' current plans, each under a project row, links between them drawn.
export default function Gantt({ projectKey = '', projects, canWrite, canManage }: { projectKey?: string; projects?: string[]; canWrite: boolean; canManage: boolean }) {
  const multi = projects !== undefined
  const projectList = (projects ?? []).join(',')
  const [sched, setSched] = useState<ScheduleResult | null>(null)
  const [deps, setDeps] = useState<Dependency[]>([])
  const [error, setError] = useState<string | null>(null)
  const [info, setInfo] = useState<string | null>(null)
  const [zoom, setZoom] = useState<Zoom>('day')
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set())
  const [view, setView] = useState({ top: 0, left: 0, height: 600, width: 1000 })
  const [drag, setDrag] = useState<Drag | null>(null)
  const [selectedDep, setSelectedDep] = useState<string | null>(null)
  const [xlink, setXlink] = useState({ successor: '', predecessor: '' })
  // Baselines (FR-405): the selected one is drawn under the bars.
  const [baselines, setBaselines] = useState<Baseline[]>([])
  const [baselineID, setBaselineID] = useState('')
  const [cmpData, setCmp] = useState<BaselineComparison | null>(null)
  const [newBaseline, setNewBaseline] = useState('')
  const scroller = useRef<HTMLDivElement>(null)
  const [layout, setLayout] = useState<Layout>(loadLayout)
  const GRID = layout.grid
  const cw = layout.cols
  useEffect(() => {
    localStorage.setItem(LAYOUT_KEY, JSON.stringify(layout))
  }, [layout])
  // startResize drags a column's right edge ('name' or a fixed column) or,
  // with 'split', the border between the grid and the chart.
  const startResize = (e: ReactPointerEvent, what: ColKey | 'name' | 'split') => {
    e.preventDefault()
    e.stopPropagation()
    const x0 = e.clientX
    const l0 = layout
    const maxGrid = Math.max(300, (scroller.current?.clientWidth ?? 1200) - 120)
    const move = (ev: PointerEvent) => {
      const dx = ev.clientX - x0
      if (what === 'split' || what === 'name') {
        setLayout({ ...l0, grid: Math.round(Math.min(maxGrid, Math.max(fixedWidth(l0) + MIN_NAME, l0.grid + dx))) })
      } else {
        const w = Math.max(MIN_COL, l0.cols[what] + dx)
        // The name column gives up (or takes) the space, down to its minimum.
        const next = { ...l0, cols: { ...l0.cols, [what]: Math.round(w) } }
        if (l0.grid - fixedWidth(next) < MIN_NAME) next.grid = fixedWidth(next) + MIN_NAME
        setLayout(next)
      }
    }
    const up = () => {
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', up)
      document.body.classList.remove('col-resizing')
    }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', up)
    document.body.classList.add('col-resizing')
  }
  const handle = (what: ColKey | 'name' | 'split', label: string) => (
    <span className="col-resize" role="separator" aria-orientation="vertical" aria-label={label} title={t('Sürükleyerek genişliği değiştirin; çift tıklayınca varsayılan')} onPointerDown={(e) => startResize(e, what)} onDoubleClick={() => setLayout(DEFAULT_LAYOUT)} />
  )

  const load = useCallback(() => {
    if (multi) {
      api<MultiGanttResult>('GET', `/gantt?projects=${encodeURIComponent(projectList)}`)
        .then((g) => {
          const warnings = g.projects.flatMap((p) => (p.warnings ?? []).map((w) => `${p.key}: ${w}`))
          setSched({ ...g, saved: false, changed: 0, warnings: [...(g.warnings ?? []), ...warnings] })
          setDeps(g.dependencies)
          setError(null)
        })
        .catch((err: unknown) => setError(err instanceof Error ? err.message : String(err)))
      return
    }
    Promise.all([
      api<ScheduleResult>('GET', `/projects/${projectKey}/schedule`),
      api<{ items: Dependency[] }>('GET', `/projects/${projectKey}/dependencies`),
    ])
      .then(([s, d]) => {
        setSched(s)
        setDeps(d.items)
        setError(null)
      })
      .catch((err: unknown) => {
        if (err instanceof ApiError && err.field === 'start_date') setError(t('Gantt için önce projenin başlangıç tarihini girin.'))
        else setError(err instanceof Error ? err.message : String(err))
      })
  }, [projectKey, multi, projectList])
  useEffect(load, [load])

  const loadBaselines = useCallback(() => {
    if (!projectKey) return
    api<{ items: Baseline[] }>('GET', `/projects/${projectKey}/baselines`)
      .then((r) => setBaselines(r.items))
      .catch(() => setBaselines([]))
  }, [projectKey])
  useEffect(loadBaselines, [loadBaselines])
  // Re-compare whenever the plan (sched) or the chosen baseline changes.
  useEffect(() => {
    if (!baselineID) return
    api<BaselineComparison>('GET', `/baselines/${baselineID}/compare`)
      .then(setCmp)
      .catch((e: Error) => setError(e.message))
  }, [baselineID, sched])
  const cmp = baselineID && cmpData?.baseline.id === baselineID ? cmpData : null
  const baseOf = useMemo(() => new Map<string, BaselineRow>((cmp?.items ?? []).map((r) => [r.id, r])), [cmp])

  async function takeBaseline() {
    const name = newBaseline.trim()
    if (!name) return
    const ok = await write(async () => {
      const b = await api<Baseline>('POST', `/projects/${projectKey}/baselines`, { name })
      setBaselineID(b.id)
    }, t('Baseline "{name}" alındı.', { name }))
    if (ok) {
      setNewBaseline('')
      loadBaselines()
    }
  }

  async function deleteBaseline() {
    const b = baselines.find((x) => x.id === baselineID)
    if (!b) return
    const ok = await write(() => api('DELETE', `/baselines/${b.id}`), t('Baseline "{name}" silindi.', { name: b.name }))
    if (ok) {
      setBaselineID('')
      loadBaselines()
    }
  }

  const cal = useMemo(() => new WorkCalendar(sched?.calendar), [sched])
  const ppd = PX_PER_DAY[zoom]

  // Visible rows in tree order, with collapsed subtrees left out.
  const { rows, rowOf } = useMemo(() => {
    const items = sched?.items ?? []
    const kids = new Set(items.map((i) => i.parent_id).filter(Boolean) as string[])
    const hidden = new Set<string>()
    const out: Row[] = []
    for (const it of items) {
      if (it.parent_id && (hidden.has(it.parent_id) || collapsed.has(it.parent_id))) {
        hidden.add(it.id)
        continue
      }
      out.push({ it, start: parseDay(it.start_date), finish: parseDay(it.finish_date), depth: it.wbs.split('.').length - 1, hasKids: kids.has(it.id) })
    }
    return { rows: out, rowOf: new Map(out.map((r, i) => [r.it.id, i])) }
  }, [sched, collapsed])

  // Time axis: from a week before the first start to a few weeks after the finish.
  const { origin, days } = useMemo(() => {
    const td = today()
    let lo = rows.length ? Math.min(...rows.map((r) => r.start)) : td
    let hi = rows.length ? Math.max(...rows.map((r) => r.finish)) : td
    if (sched) lo = Math.min(lo, parseDay(sched.start_date))
    lo -= 7
    hi += zoom === 'day' ? 21 : zoom === 'week' ? 60 : 120
    const p = parts(lo)
    lo = zoom === 'day' || zoom === 'week' ? lo - (p.iso - 1) : dayOf(p.y, zoom === 'quarter' ? p.m - (p.m % 3) : p.m, 1)
    return { origin: lo, days: hi - lo + 1 }
  }, [rows, sched, zoom])
  const x = (d: Day) => (d - origin) * ppd
  const width = days * ppd

  const onScroll = () => {
    const el = scroller.current
    if (!el) return
    setView({ top: el.scrollTop, left: el.scrollLeft, height: el.clientHeight, width: el.clientWidth })
  }
  useEffect(onScroll, [zoom])
  // The scroller's size changes with the window and once rows arrive.
  useEffect(() => {
    const el = scroller.current
    if (!el) return
    const ro = new ResizeObserver(() => onScroll())
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  const first = Math.max(0, Math.floor(view.top / ROW) - BUFFER)
  const last = Math.min(rows.length - 1, Math.ceil((view.top + view.height) / ROW) + BUFFER)
  // The sticky grid covers the first GRID pixels, so the timeline shows
  // [scrollLeft, scrollLeft + width - GRID]; a little extra on both sides.
  const dayLo = origin + Math.max(0, Math.floor(view.left / ppd) - 2)
  const dayHi = origin + Math.min(days, Math.ceil((view.left + view.width - GRID) / ppd) + 2)

  function scrollToToday() {
    const el = scroller.current
    if (el) el.scrollLeft = Math.max(0, x(today()) - 120)
  }

  async function write(fn: () => Promise<unknown>, done: string): Promise<boolean> {
    setError(null)
    setInfo(null)
    try {
      await fn()
      setInfo(done)
      load()
      return true
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
      return false
    }
  }

  // ---- gestures ----

  function startDrag(e: ReactPointerEvent, row: Row, kind: 'move' | 'resize' | 'link') {
    if (!canWrite || row.hasKids) return
    e.stopPropagation()
    ;(e.currentTarget as Element).setPointerCapture(e.pointerId)
    if (kind === 'link') {
      const y = rowOf.get(row.it.id)! * ROW + ROW / 2
      setDrag({ kind, row, x0: e.clientX, y0: e.clientY, x: x(row.finish + 1), y })
    } else setDrag({ kind, row, x0: e.clientX, dx: 0 })
  }

  function moveDrag(e: ReactPointerEvent) {
    if (!drag) return
    if (drag.kind === 'link') {
      const i = rowOf.get(drag.row.it.id)!
      setDrag({ ...drag, x: x(drag.row.finish + 1) + (e.clientX - drag.x0), y: i * ROW + ROW / 2 + (e.clientY - drag.y0) })
    } else setDrag({ ...drag, dx: e.clientX - drag.x0 })
  }

  function endDrag() {
    if (!drag) return
    setDrag(null)
    const it = drag.row.it
    if (drag.kind === 'link') {
      const target = rows[Math.floor(drag.y / ROW)]
      if (!target || target.it.id === it.id) return
      void write(() => api('POST', `/projects/${projectKey}/dependencies`, { predecessor: it.id, successor: target.it.id, type: 'FS' }), t('{key} → {key2} bağlantısı eklendi.', { key: it.key, key2: target.it.key }))
      return
    }
    const delta = Math.round(drag.dx / ppd)
    if (delta === 0) return
    if (drag.kind === 'move') {
      const start = cal.nextWorking(drag.row.start + delta)
      void write(
        () => api('PATCH', `/work-items/${it.id}`, { constraint_type: 'start_no_earlier_than', constraint_date: formatDay(start) }),
        t('{key}: en erken başlangıç {start}.', { key: it.key, start: formatDay(start) }),
      )
    } else {
      const finish = Math.max(drag.row.start, drag.row.finish + delta)
      const duration = Math.max(1, cal.workingDays(drag.row.start, finish))
      void write(() => api('PATCH', `/work-items/${it.id}`, { duration_days: duration }), t('{key}: süre {duration} iş günü.', { key: it.key, duration }))
    }
  }

  useEffect(() => {
    if (!selectedDep || !canWrite) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Delete' || e.key === 'Backspace') void removeDep(selectedDep)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  })

  async function removeDep(id: string) {
    setSelectedDep(null)
    await write(() => api('DELETE', `/dependencies/${id}`), t('Bağlantı silindi.'))
  }

  async function saveSchedule() {
    await write(async () => {
      const r = await api<ScheduleResult>('POST', `/projects/${projectKey}/schedule`, {})
      setInfo(t('Plan kaydedildi: {changed} öğenin tarihi değişti.', { changed: r.changed }))
    }, t('Plan kaydedildi.'))
  }

  // ---- drawing ----

  const header = useMemo(() => timeHeader(zoom, origin, days, ppd, dayLo, dayHi), [zoom, origin, days, ppd, dayLo, dayHi])

  const stripes: Day[] = []
  if (zoom === 'day' || zoom === 'week') for (let d = dayLo; d <= dayHi; d++) if (!cal.isWorking(d)) stripes.push(d)

  const visibleDeps = deps.filter((d) => {
    const a = rowOf.get(d.predecessor_id)
    const b = rowOf.get(d.successor_id)
    return a !== undefined && b !== undefined && Math.min(a, b) <= last && Math.max(a, b) >= first
  })
  // Links to or from other projects (FR-208) end in a stub with the other side's key.
  type Stub = { d: Dependency; x1: number; x2: number; y: number; label: string; anchor: 'start' | 'end' }
  const stubs = deps.flatMap((d): Stub[] => {
    const inc = rowOf.get(d.successor_id)
    const out = rowOf.get(d.predecessor_id)
    // Both ends shown (multi-project Gantt): drawn as an ordinary link.
    if (!d.external || (inc !== undefined && out !== undefined)) return []
    const i = inc ?? out
    if (i === undefined || i < first || i > last) return []
    const r = rows[i]
    const y = i * ROW + ROW / 2
    const at = x(r.finish + 1)
    return inc !== undefined
      ? [{ d, x1: at - 44, x2: at - 9, y, label: `${d.predecessor_key}${d.predecessor_finish ? ' · ' + d.predecessor_finish : ''}`, anchor: 'end' }]
      : [{ d, x1: at + 9, x2: at + 44, y, label: d.successor_key, anchor: 'start' }]
  })
  const milestones = (sched?.items ?? []).filter((i) => i.type === 'milestone')

  const bodyHeight = rows.length * ROW
  const td = today()

  return (
    <div className="gantt-wrap">
      <div className="inline-form gantt-toolbar">
        {(Object.keys(PX_PER_DAY) as Zoom[]).map((z) => (
          <button key={z} className={z === zoom ? 'chip active' : 'chip'} onClick={() => setZoom(z)}>
            {ZOOM_LABEL[z]}
          </button>
        ))}
        <button className="chip" onClick={scrollToToday}>
          {t('Bugün')}
        </button>
        {!multi && (
        <select aria-label={t('Baseline')} value={baselineID} onChange={(e) => setBaselineID(e.target.value)}>
          <option value="">{t('Baseline yok')}</option>
          {baselines.map((b) => (
            <option key={b.id} value={b.id}>
              {b.name} · {b.created_at.slice(0, 10)}
            </option>
          ))}
        </select>
        )}
        {canManage && baselineID && (
          <button className="chip" onClick={() => void deleteBaseline()}>
            {t('Baseline\'ı sil')}
          </button>
        )}
        {canManage && (
          <form
            className="inline-form"
            onSubmit={(e) => {
              e.preventDefault()
              void takeBaseline()
            }}
          >
            <input aria-label={t('Yeni baseline adı')} placeholder={t('Yeni baseline adı')} value={newBaseline} onChange={(e) => setNewBaseline(e.target.value)} size={16} />
            <button className="chip" disabled={!newBaseline.trim()}>
              {t('Baseline al')}
            </button>
          </form>
        )}
        {selectedDep && canWrite && (
          <button className="chip" onClick={() => void removeDep(selectedDep)}>
            {t('Seçili bağlantıyı sil')}
          </button>
        )}
        {canManage && (
          <button className="primary" onClick={() => void saveSchedule()}>
            {t('Planı kaydet')}
          </button>
        )}
        <span className="muted gantt-legend">
          <i className="lg crit" />{' '}{t('kritik yol')}{' '}<i className="lg norm" />{' '}{t('görev')}{' '}<i className="lg ms" />{' '}{t('milestone')}
          {cmp && (
            <>
              <i className="lg base" />{' '}{t('baseline')}
            </>
          )}
          {sched ? t(' · bitiş {finish_date}', { finish_date: sched.finish_date }) : ''}
          {cmp ? t(' ({finish_variance_days} baseline\'a göre)', { finish_variance_days: variance(cmp.finish_variance_days) }) : ''}
          {cmp && cmp.cost_variance !== null ? t(' · maliyet {v}{cost_variance}', { v: cmp.cost_variance > 0 ? '+' : '', cost_variance: money(cmp.cost_variance, cmp.baseline.currency ?? undefined) }) : ''}
        </span>
      </div>
      {canWrite && milestones.length > 0 && (
        <form
          className="inline-form"
          onSubmit={(e) => {
            e.preventDefault()
            void write(
              () => api('POST', `/projects/${projectKey}/dependencies`, { predecessor: xlink.predecessor.trim().toUpperCase(), successor: xlink.successor }),
              t('{v} → bağlantısı eklendi.', { v: xlink.predecessor.toUpperCase() }),
            ).then((ok) => ok && setXlink({ ...xlink, predecessor: '' }))
          }}
        >
          <span className="muted small">{t('Başka projeden bağlantı:')}</span>
          <input aria-label={t('Önceki milestone (başka proje)')} placeholder={t('Önceki milestone, ör. INF-12')} value={xlink.predecessor} onChange={(e) => setXlink({ ...xlink, predecessor: e.target.value })} required size={18} />
          <span className="muted">→</span>
          <select aria-label={t('Bu projedeki milestone')} value={xlink.successor} onChange={(e) => setXlink({ ...xlink, successor: e.target.value })} required>
            <option value="">{t('Bu projedeki milestone')}</option>
            {milestones.map((m) => (
              <option key={m.id} value={m.id}>
                {m.key} {m.title}
              </option>
            ))}
          </select>
          <button className="chip">{t('Bağla')}</button>
        </form>
      )}
      {canWrite && <p className="muted small">{t('Çubuğu sürükleyin: en erken başlangıç. Sağ kenarı: süre. Sağdaki noktadan başka çubuğa: bağlantı (FS). Tarihleri kalıcı yapmak için Planı kaydet.')}</p>}
      {error && <p className="error" role="alert">{error}</p>}
      {info && <p className="info">{info}</p>}
      {sched?.warnings?.map((w) => (
        <p key={w} className="error">
          ⚠ {w}
        </p>
      ))}
      <div className="gantt" ref={scroller} onScroll={onScroll} onPointerMove={moveDrag} onPointerUp={endDrag} onPointerCancel={() => setDrag(null)}>
        <div style={{ width: GRID + width, height: HEADER + bodyHeight }}>
          <div className="gantt-head" style={{ width: GRID + width }}>
            <div className="gantt-head-grid" style={{ width: GRID }}>
              <span className="gh-col" style={{ width: cw.wbs }}>
                {t('WBS')}
                {handle('wbs', t('WBS sütun genişliği'))}
              </span>
              <span className="gh-col" style={{ flex: 1, minWidth: 0 }}>
                {t('Ad')}
                {handle('name', t('Ad sütun genişliği'))}
              </span>
              <span className="gh-col" style={{ width: cw.dur }}>
                {t('Gün')}
                {handle('dur', t('Gün sütun genişliği'))}
              </span>
              <span className="gh-col" style={{ width: cw.start }}>
                {t('Başlangıç')}
                {handle('start', t('Başlangıç sütun genişliği'))}
              </span>
              <span className="gh-col" style={{ width: cw.finish }}>
                {t('Bitiş')}
                {handle('finish', t('Bitiş sütun genişliği'))}
              </span>
              <span className="gh-col" style={{ width: cw.var }} title={t('Bitiş sapması (iş günü), seçili baseline\'a göre')}>
                {t('Sapma')}
                {handle('var', t('Sapma sütun genişliği'))}
              </span>
            </div>
            {header.map((c) => (
              <div key={c.key} className={c.top ? 'gh top' : 'gh'} style={{ left: GRID + c.x, width: c.w }}>
                {c.label}
              </div>
            ))}
          </div>
          <div className="gantt-body" style={{ height: bodyHeight }}>
            <div className="gantt-split" style={{ left: GRID - 4, height: Math.max(bodyHeight, view.height - HEADER) }} role="separator" aria-orientation="vertical" aria-label={t('Tablo ve grafik arasındaki ayırıcı')} title={t('Sürükleyerek tablo/grafik oranını değiştirin; çift tıklayınca varsayılan')} onPointerDown={(e) => startResize(e, 'split')} onDoubleClick={() => setLayout(DEFAULT_LAYOUT)} />
            <svg className="gantt-svg" width={width} height={bodyHeight} style={{ left: GRID }}>
              <defs>
                <marker id="gantt-arrow" viewBox="0 0 6 6" refX="5" refY="3" markerWidth="6" markerHeight="6" orient="auto">
                  <path d="M0,0 L6,3 L0,6 z" fill="context-stroke" />
                </marker>
              </defs>
              {stripes.map((d) => (
                <rect key={d} x={x(d)} y={view.top - HEADER} width={ppd} height={view.height} className="g-off" />
              ))}
              {td >= origin && td < origin + days && <line x1={x(td)} x2={x(td)} y1={0} y2={bodyHeight} className="g-today" />}
              {visibleDeps.map((d) => (
                <path
                  key={d.id}
                  d={depPath(d, rows, rowOf, x)}
                  className={'g-dep' + (d.id === selectedDep ? ' sel' : '') + (isCrit(d, rows, rowOf) ? ' crit' : '')}
                  markerEnd="url(#gantt-arrow)"
                  onClick={() => setSelectedDep(d.id === selectedDep ? null : d.id)}
                >
                  <title>
                    {d.predecessor_key} → {d.successor_key} ({d.type}
                    {d.lag_days ? ` ${d.lag_days > 0 ? '+' : ''}${d.lag_days}g` : ''})
                  </title>
                </path>
              ))}
              {stubs.map((st) => (
                <g key={'x' + st.d.id} className={'g-xdep' + (st.d.id === selectedDep ? ' sel' : '')} onClick={() => setSelectedDep(st.d.id === selectedDep ? null : st.d.id)}>
                  <path d={`M${st.x1} ${st.y} H${st.x2}`} markerEnd="url(#gantt-arrow)" className="g-dep" />
                  <text x={st.anchor === 'end' ? st.x1 - 3 : st.x2 + 3} y={st.y + 4} textAnchor={st.anchor} className="g-label">
                    {st.label}
                  </text>
                  <title>{t('Projeler arası bağlantı: {predecessor_key} → {successor_key}', { predecessor_key: st.d.predecessor_key, successor_key: st.d.successor_key })}</title>
                </g>
              ))}
              {rows.slice(first, last + 1).map((r, k) => {
                const i = first + k
                const y = i * ROW
                const moving = drag && drag.kind !== 'link' && drag.row.it.id === r.it.id ? drag : null
                const dx = moving?.kind === 'move' ? moving.dx : 0
                const dw = moving?.kind === 'resize' ? moving.dx : 0
                const x0 = x(r.start) + dx
                const w = Math.max(ppd, (r.finish - r.start + 1) * ppd + dw)
                const crit = r.it.critical
                return (
                  <g key={r.it.id} className={canWrite && !r.hasKids ? 'g-row editable' : 'g-row'}>
                    {(() => {
                      const b = baseOf.get(r.it.id)
                      if (!b?.baseline_start || !b.baseline_finish) return null
                      const bs = parseDay(b.baseline_start)
                      const bf = parseDay(b.baseline_finish)
                      return r.it.type === 'milestone' ? (
                        <path d={`M${x(bf) + ppd} ${y + 16} l5 5 l-5 5 l-5 -5 z`} className="g-base" />
                      ) : (
                        <rect x={x(bs)} y={y + 22} width={Math.max(ppd, (bf - bs + 1) * ppd)} height={4} rx={1} className="g-base" />
                      )
                    })()}
                    {r.it.type === 'milestone' ? (
                      <path
                        d={`M${x0 + ppd} ${y + 6} l8 8 l-8 8 l-8 -8 z`}
                        className={crit ? 'g-ms crit' : 'g-ms'}
                        onPointerDown={(e) => startDrag(e, r, 'move')}
                      />
                    ) : r.hasKids ? (
                      <path d={`M${x0} ${y + 9} h${w} v9 l-5 -4 H${x0 + 5} l-5 4 z`} className={crit ? 'g-sum crit' : 'g-sum'} />
                    ) : (
                      <>
                        <rect
                          x={x0}
                          y={y + 7}
                          width={w}
                          height={14}
                          rx={3}
                          className={'g-bar' + (crit ? ' crit' : '') + (r.it.duration_estimated ? ' est' : '')}
                          onPointerDown={(e) => startDrag(e, r, 'move')}
                        />
                        {canWrite && <rect x={x0 + w - 5} y={y + 7} width={6} height={14} className="g-resize" onPointerDown={(e) => startDrag(e, r, 'resize')} />}
                      </>
                    )}
                    {canWrite && !r.hasKids && <circle cx={x0 + w + (r.it.type === 'milestone' ? 14 : 7)} cy={y + ROW / 2} r={3.5} className="g-link" onPointerDown={(e) => startDrag(e, r, 'link')} />}
                    {r.it.deadline && <path d={`M${x(parseDay(r.it.deadline) + 1)} ${y + 4} l-4 -4 h8 z`} className="g-deadline" />}
                    <text x={x0 + w + (r.it.type === 'milestone' ? 20 : 14)} y={y + 18} className="g-label">
                      {r.it.title}
                      {r.it.warnings?.length ? ' ⚠' : ''}
                    </text>
                    <title>
                      {t('{key} {title}\n{start_date} → {finish_date} · {duration_days} iş günü · bolluk {total_float}', { key: r.it.key, title: r.it.title, start_date: r.it.start_date, finish_date: r.it.finish_date, duration_days: r.it.duration_days, total_float: r.it.total_float })}
                      {r.it.warnings?.length ? '\n' + r.it.warnings.join('\n') : ''}
                      {baseTip(baseOf.get(r.it.id))}
                    </title>
                  </g>
                )
              })}
              {drag?.kind === 'link' && <line x1={x(drag.row.finish + 1)} y1={(rowOf.get(drag.row.it.id) ?? 0) * ROW + ROW / 2} x2={drag.x} y2={drag.y} className="g-dep sel" />}
            </svg>
            {rows.slice(first, last + 1).map((r, k) => {
              const i = first + k
              return (
                <div key={r.it.id} className={'gantt-row' + (r.it.critical ? ' crit' : '')} style={{ top: i * ROW, width: GRID + width }}>
                  <div className="gantt-cells" style={{ width: GRID }}>
                    <span style={{ width: cw.wbs }}>{r.it.wbs}</span>
                    <span style={{ flex: 1, minWidth: 0, paddingLeft: r.depth * 14 }} className="gantt-title" title={`${r.it.key} ${r.it.title}`}>
                      {r.hasKids ? (
                        <button
                          className="link tree-toggle"
                          aria-label={collapsed.has(r.it.id) ? t('Aç') : t('Kapat')}
                          onClick={() => {
                            const n = new Set(collapsed)
                            if (n.has(r.it.id)) n.delete(r.it.id)
                            else n.add(r.it.id)
                            setCollapsed(n)
                          }}
                        >
                          {collapsed.has(r.it.id) ? '▸' : '▾'}
                        </button>
                      ) : (
                        <span className="tree-toggle" />
                      )}
                      {r.hasKids ? <b>{r.it.title}</b> : r.it.title}
                    </span>
                    <span style={{ width: cw.dur }}>
                      {r.it.duration_days}
                      {r.it.duration_estimated ? '?' : ''}
                    </span>
                    <span style={{ width: cw.start }}>{r.it.start_date}</span>
                    <span style={{ width: cw.finish }}>{r.it.finish_date}</span>
                    <span style={{ width: cw.var }} className={varClass(baseOf.get(r.it.id))}>
                      {cmp ? rowVariance(baseOf.get(r.it.id)) : ''}
                    </span>
                  </div>
                </div>
              )
            })}
          </div>
        </div>
      </div>
      {sched && rows.length === 0 && <p className="muted">{t('Henüz iş öğesi yok.')}</p>}
    </div>
  )
}

function isCrit(d: Dependency, rows: Row[], rowOf: Map<string, number>): boolean {
  return rows[rowOf.get(d.predecessor_id)!].it.critical && rows[rowOf.get(d.successor_id)!].it.critical
}

// depPath draws an elbow arrow between the anchor points the link type names:
// FS end→start, SS start→start, FF end→end, SF start→end.
function depPath(d: Dependency, rows: Row[], rowOf: Map<string, number>, x: (d: Day) => number): string {
  const pi = rowOf.get(d.predecessor_id)!
  const si = rowOf.get(d.successor_id)!
  const p = rows[pi]
  const s = rows[si]
  const edge = (r: Row, end: boolean) => (r.it.type === 'milestone' ? x(r.finish + 1) : end ? x(r.finish + 1) : x(r.start))
  const fromEnd = d.type === 'FS' || d.type === 'FF'
  const toStart = d.type === 'FS' || d.type === 'SS'
  const x1 = edge(p, fromEnd)
  const x2 = edge(s, !toStart)
  const y1 = pi * ROW + ROW / 2
  const y2 = si * ROW + ROW / 2
  const a = x1 + (fromEnd ? 8 : -8)
  const b = x2 + (toStart ? -8 : 8)
  const ym = y1 + (y2 > y1 ? ROW / 2 : -ROW / 2)
  if (fromEnd === toStart) {
    // FS / SF: straight elbow when there is room, else a detour between rows.
    const room = toStart ? b >= a : b <= a
    return room ? `M${x1} ${y1} H${b} V${y2} H${x2}` : `M${x1} ${y1} H${a} V${ym} H${b} V${y2} H${x2}`
  }
  const v = toStart ? Math.min(a, b) : Math.max(a, b) // SS / FF
  return `M${x1} ${y1} H${v} V${y2} H${x2}`
}

type HeadCell = { key: string; x: number; w: number; label: string; top: boolean }

// timeHeader builds the two header rows for the visible days only.
function timeHeader(zoom: Zoom, origin: Day, days: number, ppd: number, lo: Day, hi: Day): HeadCell[] {
  const out: HeadCell[] = []
  const end = origin + days
  const push = (top: boolean, from: Day, to: Day, label: string) => {
    if (to < lo || from > hi) return
    out.push({ key: (top ? 't' : 'b') + from, x: (from - origin) * ppd, w: (Math.min(to, end) - from) * ppd, label, top })
  }
  const monthStart = (d: Day) => {
    const p = parts(d)
    return dayOf(p.y, p.m, 1)
  }
  const nextMonth = (d: Day) => {
    const p = parts(d)
    return dayOf(p.y, p.m + 1, 1)
  }
  // Top row: months (day, week) or years (month, quarter).
  for (let d = zoom === 'day' || zoom === 'week' ? monthStart(origin) : dayOf(parts(origin).y, 0, 1); d < end; ) {
    const p = parts(d)
    const n = zoom === 'day' || zoom === 'week' ? nextMonth(d) : dayOf(p.y + 1, 0, 1)
    push(true, Math.max(d, origin), n, zoom === 'day' || zoom === 'week' ? `${MONTHS[p.m]} ${p.y}` : String(p.y))
    d = n
  }
  // Bottom row: days, weeks (Mondays), months or quarters.
  for (let d = origin; d < end; ) {
    const p = parts(d)
    let n: Day
    let label: string
    switch (zoom) {
      case 'day':
        n = d + 1
        label = String(p.day)
        break
      case 'week':
        n = d + 7
        label = String(p.day)
        break
      case 'month':
        n = nextMonth(d)
        label = MONTHS[p.m]
        break
      default:
        n = dayOf(p.y, p.m - (p.m % 3) + 3, 1)
        label = t('Ç{v}', { v: Math.floor(p.m / 3) + 1 })
    }
    push(false, d, n, label)
    d = n
  }
  return out
}

function variance(d: number | null | undefined): string {
  if (d == null) return ''
  return d === 0 ? '0g' : `${d > 0 ? '+' : ''}${d}g`
}

function rowVariance(b?: BaselineRow): string {
  if (!b) return ''
  if (b.state === 'added') return 'yeni'
  return variance(b.finish_variance_days)
}

function varClass(b?: BaselineRow): string {
  const d = b?.finish_variance_days
  return d && d > 0 ? 'var late' : d && d < 0 ? 'var early' : 'var'
}

function baseTip(b?: BaselineRow): string {
  if (!b) return ''
  if (b.state === 'added') return t('\nBaseline: yok (sonradan eklendi)')
  return t('\nBaseline: {baseline_start} → {baseline_finish} · başlangıç {start_variance_days}, bitiş {finish_variance_days}, süre {duration_variance_days}', { baseline_start: b.baseline_start, baseline_finish: b.baseline_finish, start_variance_days: variance(b.start_variance_days), finish_variance_days: variance(b.finish_variance_days), duration_variance_days: variance(b.duration_variance_days) })
}
