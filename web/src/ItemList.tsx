import { useEffect, useMemo, useRef, useState, type KeyboardEvent, type MouseEvent } from 'react'
import { api, type Board, type ItemType, type ProjectMember, type Sprint, type WorkItem } from './api'
import { t, locale, colName } from './i18n'

const ROW = 34 // px, fixed so the list can be virtualised
const OVERSCAN = 12
const COLS = '24px 60px 80px 70px minmax(180px, 1fr) 110px 120px 34px 86px 86px 54px 36px'

// Fast work item list (FR-310): virtualised rows, multi-select (click,
// Shift range, Ctrl/Cmd toggle, keyboard) and a bulk edit bar that sends
// one all-or-nothing request.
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

  const allChecked = rows.length > 0 && visibleSel.size === rows.length

  return (
    <div className="il">
      <div className="il-tools">
        <input type="search" size={28} aria-label={t('Listede ara')} placeholder={t('Ara: anahtar, başlık, sorumlu, durum')} value={filter} onChange={(e) => setFilter(e.target.value)} />
        <span className="muted small">
          {rows.length}{' '}{t('öğe')}{visibleSel.size > 0 ? t(' · {size} seçili', { size: visibleSel.size }) : ''}{' '}{t('· ↑↓ gez, Boşluk seç, Shift aralık, Enter aç, Ctrl+A tümü')}
        </span>
      </div>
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
                onDoubleClick={() => onOpen(w.id)}
              >
                <span onClick={(e) => e.stopPropagation()}>
                  <input type="checkbox" aria-label={t('{key} seç', { key: w.key })} checked={sel} onChange={() => toggle(i)} />
                </span>
                <span className="muted">{w.wbs}</span>
                <span>{w.key}</span>
                <span>{typeLabel[w.type]}</span>
                <span className="il-title" style={{ paddingLeft: (w.wbs.split('.').length - 1) * 14 }}>
                  <button
                    className="link"
                    onClick={(e) => {
                      e.stopPropagation()
                      onOpen(w.id)
                    }}
                  >
                    {w.title}
                  </button>
                </span>
                <span>{statusName.get(w.status) ?? w.status}</span>
                <span className="il-ellipsis">{w.assignee ?? ''}</span>
                <span>{w.priority ?? ''}</span>
                <span>{w.start_date ?? ''}</span>
                <span>
                  {w.finish_date ?? ''}
                  {warnings.has(w.id) ? ' ⚠' : ''}
                </span>
                <span>{w.estimate_hours ?? ''}</span>
                <span>{w.story_points ?? ''}</span>
              </div>
            )
          })}
        </div>
      </div>
    </div>
  )
}
