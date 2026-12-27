import { useEffect, useMemo, useRef, useState, type CSSProperties, type KeyboardEvent, type MouseEvent, type ReactNode } from 'react'
import { api, type Board, type ItemType, type ProjectMember, type Sprint, type WorkItem } from './api'
import { t, locale, colName, dmy } from './i18n'
import ExportButton from './ExportButton'
import { sheet } from './xlsx'

const ROW = 34 // px, fixed so the list can be virtualised
const OVERSCAN = 12
const COLS = '24px 60px 80px 70px minmax(180px, 1fr) 110px 120px 34px 46px 96px 96px 54px 36px'

// Cells that can be edited in place (double-click, or F2 / Enter on the
// row under the cursor for the title); Tab moves to the next one.
type Field = 'title' | 'status' | 'assignee_id' | 'priority' | 'duration_days' | 'start_date' | 'finish_date' | 'estimate_hours' | 'story_points'
const FIELDS: Field[] = ['title', 'status', 'assignee_id', 'priority', 'duration_days', 'start_date', 'finish_date', 'estimate_hours', 'story_points']

// Fast work item list (FR-310): virtualised rows, multi-select (click,
// Shift range, Ctrl/Cmd toggle, keyboard), a bulk edit bar that sends one
// all-or-nothing request, and in-place cell editing (pilot feedback).
export default function ItemList({
  projectKey,
  items,
  typeLabel,
  canWrite,
  critical,
  warnings,
  onOpen,
  onChanged,
}: {
  projectKey: string
  items: WorkItem[]
  typeLabel: Record<ItemType, string>
  canWrite: boolean
  critical: Set<string>
  warnings: Map<string, string>
  onOpen: (id: string) => void
  onChanged: () => void
}) {
  const [filter, setFilter] = useState('')
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [anchor, setAnchor] = useState<number | null>(null)
  const [cursor, setCursor] = useState(0)
  const [scrollTop, setScrollTop] = useState(0)
  const [height, setHeight] = useState(480)
  const [statuses, setStatuses] = useState<{ status: string; name: string }[]>([])
  const [members, setMembers] = useState<ProjectMember[]>([])
  const [sprints, setSprints] = useState<Sprint[]>([])
  const [busy, setBusy] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [editing, setEditing] = useState<{ id: string; field: Field } | null>(null)
  const box = useRef<HTMLDivElement>(null)

  useEffect(() => {
    api<Board>('GET', `/projects/${projectKey}/board`)
      .then((b) => setStatuses(b.columns.map((c) => ({ status: c.status, name: colName(c.name) }))))
      .catch(() => setStatuses([]))
    api<{ items: ProjectMember[] }>('GET', `/projects/${projectKey}/members`)
      .then((r) => setMembers(r.items.filter((m) => m.status !== 'disabled')))
      .catch(() => setMembers([]))
    api<{ items: Sprint[] }>('GET', `/projects/${projectKey}/sprints`)
      .then((r) => setSprints(r.items.filter((s) => s.state !== 'closed')))
      .catch(() => setSprints([]))
  }, [projectKey])

  useEffect(() => {
    const el = box.current
    if (!el) return
    const ro = new ResizeObserver(() => setHeight(el.clientHeight))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  // Summaries roll their dates and duration up from their children.
  const parents = useMemo(() => new Set(items.map((w) => w.parent_id).filter((x): x is string => !!x)), [items])
  const editable = (w: WorkItem, f: Field) => canWrite && !((f === 'duration_days' || f === 'start_date' || f === 'finish_date') && parents.has(w.id)) && !(f === 'duration_days' && w.type === 'milestone')

  async function save(w: WorkItem, f: Field, raw: string) {
    const cur = f === 'assignee_id' ? (w.assignee_id ?? '') : String(w[f] ?? '')
    if (raw === cur) return
    let v: unknown = raw === '' ? null : raw
    if (f === 'priority' || f === 'duration_days') v = raw === '' ? null : Math.round(Number(raw))
    if (f === 'estimate_hours' || f === 'story_points') v = raw === '' ? null : Number(raw.replace(',', '.'))
    if (f === 'title' && !raw.trim()) return
    setMsg(null)
    try {
      await api('PATCH', `/work-items/${w.id}`, { [f]: v })
      onChanged()
    } catch (err) {
      setMsg({ ok: false, text: `${w.key}: ${err instanceof Error ? err.message : String(err)}` })
    }
  }
  function nextField(w: WorkItem, f: Field, back: boolean): Field | null {
    const order = back ? [...FIELDS].reverse() : FIELDS
    for (const x of order.slice(order.indexOf(f) + 1)) if (editable(w, x)) return x
    return null
  }

  const statusName = useMemo(() => new Map(statuses.map((s) => [s.status, s.name])), [statuses])
  const rows = useMemo(() => {
    const q = filter.trim().toLocaleLowerCase(locale)
    if (!q) return items
    return items.filter((w) => `${w.key} ${w.title} ${w.assignee ?? ''} ${statusName.get(w.status) ?? w.status}`.toLocaleLowerCase(locale).includes(q))
  }, [items, filter, statusName])
  // Drop selections that are no longer visible (deleted or filtered out).
  const visibleSel = useMemo(() => new Set(rows.filter((w) => selected.has(w.id)).map((w) => w.id)), [rows, selected])

  const first = Math.max(0, Math.floor(scrollTop / ROW) - OVERSCAN)
  const last = Math.min(rows.length, Math.ceil((scrollTop + height) / ROW) + OVERSCAN)

  function select(i: number, e: { shiftKey: boolean; ctrlKey: boolean; metaKey: boolean }) {
    const id = rows[i].id
    const next = new Set(visibleSel)
    if (e.shiftKey && anchor !== null) {
      const [a, b] = anchor < i ? [anchor, i] : [i, anchor]
      for (let k = a; k <= b; k++) next.add(rows[k].id)
    } else if (e.ctrlKey || e.metaKey) {
      if (next.has(id)) next.delete(id)
      else next.add(id)
      setAnchor(i)
    } else {
      if (next.has(id) && next.size === 1) next.clear()
      else {
        next.clear()
        next.add(id)
      }
      setAnchor(i)
    }
    setSelected(next)
    setCursor(i)
    setConfirmDelete(false)
  }

  function toggle(i: number) {
    const next = new Set(visibleSel)
    if (next.has(rows[i].id)) next.delete(rows[i].id)
    else next.add(rows[i].id)
    setSelected(next)
    setAnchor(i)
    setCursor(i)
    setConfirmDelete(false)
  }

  function moveCursor(i: number) {
    const c = Math.max(0, Math.min(rows.length - 1, i))
    setCursor(c)
    const el = box.current
    if (!el) return
    if (c * ROW < el.scrollTop) el.scrollTop = c * ROW
    else if ((c + 1) * ROW > el.scrollTop + el.clientHeight) el.scrollTop = (c + 1) * ROW - el.clientHeight
  }

  function onKey(e: KeyboardEvent<HTMLDivElement>) {
    if (rows.length === 0) return
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      const to = cursor + (e.key === 'ArrowDown' ? 1 : -1)
      if (e.shiftKey) select(Math.max(0, Math.min(rows.length - 1, to)), { shiftKey: true, ctrlKey: false, metaKey: false })
      moveCursor(to)
    } else if (e.key === ' ') {
      e.preventDefault()
      toggle(cursor)
    } else if (e.key === 'F2' && canWrite) {
      e.preventDefault()
      setEditing({ id: rows[cursor].id, field: 'title' })
    } else if (e.key === 'Enter') {
      onOpen(rows[cursor].id)
    } else if (e.key === 'a' && (e.ctrlKey || e.metaKey)) {
      e.preventDefault()
      setSelected(new Set(rows.map((w) => w.id)))
    } else if (e.key === 'Escape') {
      setSelected(new Set())
      setConfirmDelete(false)
    }
  }

  async function bulk(body: Record<string, unknown>, done: (n: { updated: number; deleted: number }) => string) {
    setBusy(true)
    setMsg(null)
    try {
      const r = await api<{ updated: number; deleted: number }>('POST', `/projects/${projectKey}/work-items/bulk`, { ids: [...visibleSel], ...body })
      setMsg({ ok: true, text: done(r) })
      if (body.delete) setSelected(new Set())
      onChanged()
    } catch (err) {
      setMsg({ ok: false, text: err instanceof Error ? err.message : String(err) })
    } finally {
      setBusy(false)
      setConfirmDelete(false)
    }
  }
  const patch = (p: Record<string, unknown>) => void bulk({ patch: p }, (r) => t('{updated} öğe güncellendi.', { updated: r.updated }))

  // The rows as filtered.
  const exportSheet = () =>
    sheet(t('Liste'), [
      { label: t('WBS'), width: 10, value: (w) => w.wbs },
      { label: t('Anahtar'), width: 12, value: (w) => w.key },
      { label: t('Tip'), width: 12, value: (w) => typeLabel[w.type] },
      { label: t('Başlık'), width: 48, value: (w) => w.title },
      { label: t('Durum'), value: (w) => statusName.get(w.status) ?? w.status },
      { label: t('Sorumlu'), width: 24, value: (w) => w.assignee },
      { label: t('Öncelik'), kind: 'int', width: 10, value: (w) => w.priority },
      { label: t('Süre (iş günü)'), kind: 'int', value: (w) => w.duration_days },
      { label: t('Başlangıç'), kind: 'date', value: (w) => w.start_date },
      { label: t('Bitiş'), kind: 'date', value: (w) => w.finish_date },
      { label: t('Son tarih'), kind: 'date', value: (w) => w.deadline },
      { label: t('Tahmin (sa)'), kind: 'num', value: (w) => w.estimate_hours },
      { label: t('Story point'), kind: 'num', value: (w) => w.story_points },
      { label: t('Tamamlanma'), kind: 'pct', value: (w) => w.percent_complete },
    ], rows)

  const allChecked = rows.length > 0 && visibleSel.size === rows.length

  return (
    <div className="il">
      <div className="il-tools">
        <input type="search" size={28} aria-label={t('Listede ara')} placeholder={t('Ara: anahtar, başlık, sorumlu, durum')} value={filter} onChange={(e) => setFilter(e.target.value)} />
        <span className="muted small">
          {rows.length}{' '}{t('öğe')}{visibleSel.size > 0 ? t(' · {size} seçili', { size: visibleSel.size }) : ''}{' '}{canWrite ? t('· ↑↓ gez, Boşluk seç, Shift aralık, Enter aç, Ctrl+A tümü · hücreye çift tıkla (ya da F2) düzenle, Tab sonraki hücre') : t('· ↑↓ gez, Boşluk seç, Shift aralık, Enter aç, Ctrl+A tümü')}
        </span>
        <ExportButton name={`${projectKey}-${t('liste')}`} disabled={rows.length === 0} sheets={() => [exportSheet()]} />
      </div>
      {canWrite && visibleSel.size === 0 && <div className="il-bulk il-bulk-empty muted">{t('Toplu düzenleme için satır seçin.')}</div>}
      {canWrite && visibleSel.size > 0 && (
        <div className="il-bulk" role="toolbar" aria-label={t('Toplu düzenleme')}>
          <strong>{visibleSel.size}{' '}{t('seçili')}</strong>
          <select aria-label={t('Toplu durum')} value="" disabled={busy} onChange={(e) => e.target.value && patch({ status: e.target.value })}>
            <option value="">{t('Durum…')}</option>
            {statuses.map((s) => (
              <option key={s.status} value={s.status}>
                {s.name}
              </option>
            ))}
          </select>
          <select aria-label={t('Toplu sorumlu')} value="" disabled={busy} onChange={(e) => e.target.value && patch({ assignee_id: e.target.value === '-' ? null : e.target.value })}>
            <option value="">{t('Sorumlu…')}</option>
            <option value="-">{t('Atanmadı')}</option>
            {members.map((m) => (
              <option key={m.user_id} value={m.user_id}>
                {m.display_name}
              </option>
            ))}
          </select>
          <select aria-label={t('Toplu öncelik')} value="" disabled={busy} onChange={(e) => e.target.value && patch({ priority: Number(e.target.value) })}>
            <option value="">{t('Öncelik…')}</option>
            {[1, 2, 3, 4, 5].map((p) => (
              <option key={p} value={p}>
                {p}
              </option>
            ))}
          </select>
          <select aria-label={t('Toplu sprint')} value="" disabled={busy} onChange={(e) => e.target.value && patch({ sprint_id: e.target.value === '-' ? null : e.target.value })}>
            <option value="">{t('Sprint…')}</option>
            <option value="-">{t('Backlog (sprint yok)')}</option>
            {sprints.map((s) => (
              <option key={s.id} value={s.id}>
                {s.name}
              </option>
            ))}
          </select>
          <label className="il-date">
            {t('Son tarih')}
            <input type="date" aria-label={t('Toplu son tarih')} disabled={busy} onChange={(e) => e.target.value && patch({ deadline: e.target.value })} />
          </label>
          {confirmDelete ? (
            <button className="danger" disabled={busy} onClick={() => void bulk({ delete: true }, (r) => t('{deleted} öğe (alt öğeleriyle) silindi.', { deleted: r.deleted }))}>
              {t('Evet, {size} öğeyi sil', { size: visibleSel.size })}
            </button>
          ) : (
            <button disabled={busy} onClick={() => setConfirmDelete(true)}>
              {t('Sil')}
            </button>
          )}
          <button className="link" onClick={() => setSelected(new Set())}>
            {t('Seçimi temizle')}
          </button>
        </div>
      )}
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      <div className="il-head" style={{ gridTemplateColumns: COLS }} role="row">
        <span>
          <input type="checkbox" aria-label={t('Tümünü seç')} checked={allChecked} onChange={() => setSelected(allChecked ? new Set() : new Set(rows.map((w) => w.id)))} />
        </span>
        <span>{t('WBS')}</span>
        <span>{t('Anahtar')}</span>
        <span>{t('Tip')}</span>
        <span>{t('Başlık')}</span>
        <span>{t('Durum')}</span>
        <span>{t('Sorumlu')}</span>
        <span>{t('Ön.')}</span>
        <span>{t('Süre')}</span>
        <span>{t('Başlangıç')}</span>
        <span>{t('Bitiş')}</span>
        <span>{t('Tahmin')}</span>
        <span>{t('SP')}</span>
      </div>
      <div className="il-body" ref={box} tabIndex={0} role="grid" aria-label={t('İş öğeleri')} aria-multiselectable="true" onKeyDown={onKey} onScroll={(e) => setScrollTop(e.currentTarget.scrollTop)}>
        <div style={{ height: rows.length * ROW, position: 'relative' }}>
          {rows.slice(first, last).map((w, k) => {
            const i = first + k
            const sel = visibleSel.has(w.id)
            const cls = ['il-row', sel ? 'sel' : '', i === cursor ? 'cursor' : '', critical.has(w.id) ? 'crit' : ''].join(' ')
            return (
              <div
                key={w.id}
                className={cls}
                role="row"
                aria-selected={sel}
                title={warnings.get(w.id)}
                style={{ top: i * ROW, height: ROW, gridTemplateColumns: COLS }}
                onClick={(e: MouseEvent) => select(i, e)}
                onDoubleClick={(e: MouseEvent) => !(e.target as HTMLElement).closest('.il-edit, .il-input') && onOpen(w.id)}
              >
                <span onClick={(e) => e.stopPropagation()}>
                  <input type="checkbox" aria-label={t('{key} seç', { key: w.key })} checked={sel} onChange={() => toggle(i)} />
                </span>
                <span className="muted">{w.wbs}</span>
                <span>
                  <button
                    className="link"
                    title={t('Ayrıntıyı aç')}
                    onClick={(e) => {
                      e.stopPropagation()
                      onOpen(w.id)
                    }}
                  >
                    {w.key}
                  </button>
                </span>
                <span>{typeLabel[w.type]}</span>
                {(() => {
                  const cell = (f: Field, view: ReactNode, extra?: { className?: string; style?: CSSProperties }) => {
                    const on = editing?.id === w.id && editing.field === f
                    return (
                      <span
                        className={[extra?.className ?? '', editable(w, f) ? 'il-edit' : ''].join(' ')}
                        style={extra?.style}
                        onDoubleClick={(e) => {
                          if (!editable(w, f)) return
                          e.stopPropagation()
                          setEditing({ id: w.id, field: f })
                        }}
                      >
                        {on ? <CellEditor w={w} field={f} statuses={statuses} members={members} onDone={(v, move) => {
                          setEditing(move ? (() => { const n = nextField(w, f, move === 'back'); return n ? { id: w.id, field: n } : null })() : null)
                          if (v !== null) void save(w, f, v)
                          if (!move) box.current?.focus()
                        }} /> : view}
                      </span>
                    )
                  }
                  return (
                    <>
                      {cell('title', w.title, { className: 'il-title', style: { paddingLeft: (w.wbs.split('.').length - 1) * 14 } })}
                      {cell('status', statusName.get(w.status) ?? w.status)}
                      {cell('assignee_id', w.assignee ?? '', { className: 'il-ellipsis' })}
                      {cell('priority', w.priority ?? '')}
                      {cell('duration_days', w.duration_days ?? '')}
                      {cell('start_date', w.start_date ? dmy(w.start_date) : '')}
                      {cell('finish_date', (
                        <>
                          {w.finish_date ? dmy(w.finish_date) : ''}
                          {warnings.has(w.id) ? ' ⚠' : ''}
                        </>
                      ))}
                      {cell('estimate_hours', w.estimate_hours ?? '')}
                      {cell('story_points', w.story_points ?? '')}
                    </>
                  )
                })()}
              </div>
            )
          })}
        </div>
      </div>
    </div>
  )
}

// CellEditor is the input of one cell: Enter or leaving saves, Escape
// cancels, Tab / Shift+Tab save and move to the next / previous cell.
function CellEditor({ w, field, statuses, members, onDone }: { w: WorkItem; field: Field; statuses: { status: string; name: string }[]; members: ProjectMember[]; onDone: (v: string | null, move?: 'next' | 'back') => void }) {
  const initial = field === 'assignee_id' ? (w.assignee_id ?? '') : String(w[field] ?? '')
  const [v, setV] = useState(initial)
  const done = useRef(false)
  const finish = (val: string | null, move?: 'next' | 'back') => {
    if (done.current) return
    done.current = true
    onDone(val, move)
  }
  const common = {
    autoFocus: true,
    'aria-label': t('Hücreyi düzenle'),
    onClick: (e: MouseEvent) => e.stopPropagation(),
    onBlur: () => finish(v),
    onKeyDown: (e: KeyboardEvent) => {
      e.stopPropagation()
      if (e.key === 'Escape') finish(null)
      else if (e.key === 'Enter') finish(v)
      else if (e.key === 'Tab') {
        e.preventDefault()
        finish(v, e.shiftKey ? 'back' : 'next')
      }
    },
  }
  if (field === 'status' || field === 'assignee_id' || field === 'priority') {
    return (
      <select {...common} className="il-input" value={v} onChange={(e) => { setV(e.target.value); finish(e.target.value) }}>
        {field === 'status' && statuses.map((s) => <option key={s.status} value={s.status}>{s.name}</option>)}
        {field === 'assignee_id' && (
          <>
            <option value="">{t('Atanmadı')}</option>
            {members.map((m) => <option key={m.user_id} value={m.user_id}>{m.display_name}</option>)}
          </>
        )}
        {field === 'priority' && [1, 2, 3, 4, 5].map((p) => <option key={p} value={p}>{p}</option>)}
      </select>
    )
  }
  const type = field === 'start_date' || field === 'finish_date' ? 'date' : field === 'title' ? 'text' : 'number'
  return <input {...common} className="il-input" type={type} min={type === 'number' ? 0 : undefined} step={field === 'duration_days' ? 1 : type === 'number' ? 0.5 : undefined} value={v} onChange={(e) => setV(e.target.value)} />
}
