import { useCallback, useEffect, useState, type DragEvent } from 'react'
import { api, ITEM_TYPE_LABEL, type ItemType, type Board as BoardData, type BoardCard, type BoardColumn } from './api'
import { t, locale, num, colName } from './i18n'

type Lane = 'none' | 'assignee' | 'epic'
const TYPE_ICON: Record<string, string> = { story: '📗', task: '☑️', bug: '🐞' }
const CATEGORY = { todo: t('Yapılacak'), in_progress: t('Devam'), done: t('Bitti') }

// Kanban / Scrum board (FR-409): columns are statuses, cards move by drag
// and drop (a status change), WIP limits warn, swimlanes group by assignee
// or epic. Managers edit the columns.
export default function Board({ projectKey, canWrite, canManage, onOpen }: { projectKey: string; canWrite: boolean; canManage: boolean; onOpen?: (id: string) => void }) {
  const [board, setBoard] = useState<BoardData | null>(null)
  const [lane, setLane] = useState<Lane>('none')
  const [drag, setDrag] = useState<string | null>(null)
  const [over, setOver] = useState<string | null>(null)
  const [editing, setEditing] = useState<BoardColumn[] | null>(null)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(() => {
    api<BoardData>('GET', `/projects/${projectKey}/board`)
      .then(setBoard)
      .catch((e: Error) => setError(e.message))
  }, [projectKey])
  useEffect(load, [load])

  async function run(fn: () => Promise<unknown>) {
    setError(null)
    try {
      await fn()
      load()
      return true
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
      load()
      return false
    }
  }

  function drop(e: DragEvent, status: string) {
    e.preventDefault()
    const id = drag ?? e.dataTransfer.getData('text/plain')
    setDrag(null)
    setOver(null)
    const card = board?.cards.find((c) => c.id === id)
    if (!card || card.column === status) return
    // Optimistic move; the reload brings the server's truth.
    setBoard((b) => (b ? { ...b, cards: b.cards.map((c) => (c.id === id ? { ...c, column: status, status } : c)) } : b))
    void run(() => api('PATCH', `/work-items/${id}`, { status }))
  }

  if (!board) return error ? <p className="error" role="alert">{error}</p> : <p className="muted">{t('Yükleniyor…')}</p>

  const laneOf = (c: BoardCard) => (lane === 'assignee' ? (c.assignee ?? t('Atanmadı')) : lane === 'epic' ? (c.epic_title ?? t('Epic yok')) : '')
  const lanes = lane === 'none' ? [''] : [...new Set(board.cards.map(laneOf))].sort((a, b) => a.localeCompare(b, locale))
  const sp = board.sprint

  return (
    <div className="bd-root">
      <div className="inline-form bd-bar">
        <strong>{sp ? `${sp.name} (${sp.start_date} – ${sp.end_date})` : t('Kanban: tüm açık işler')}</strong>
        {sp && (
          <span className="muted">
            {sp.done_points}{' '}{t('/ {points} SP tamamlandı · kalan {remaining} sa', { points: sp.points, remaining: sp.remaining })}
          </span>
        )}
        <label className="muted">
          {t('Kulvar')}{' '}
          <select value={lane} onChange={(e) => setLane(e.target.value as Lane)}>
            <option value="none">{t('Yok')}</option>
            <option value="assignee">{t('Sorumlu')}</option>
            <option value="epic">{t('Epic')}</option>
          </select>
        </label>
        {canManage && !editing && <button onClick={() => setEditing(board.columns.map((c) => ({ ...c })))}>{t('Sütunları düzenle')}</button>}
      </div>
      {error && <p className="error" role="alert">{error}</p>}
      {editing && <ColumnEditor cols={editing} setCols={setEditing} onSave={() => void run(() => api('PUT', `/projects/${projectKey}/board/columns`, { columns: editing })).then((ok) => ok && setEditing(null))} />}

      <div className="bd-grid" style={{ gridTemplateColumns: `repeat(${board.columns.length}, minmax(180px, 1fr))` }}>
        {board.columns.map((col) => (
          <div key={col.status} className={`bd-head${col.over_wip ? ' over' : ''}`}>
            {colName(col.name)}{' '}
            <span className="muted">
              {col.count}
              {col.wip_limit !== null && ` / ${col.wip_limit}`}
            </span>
            {col.over_wip && <span title={t('WIP limiti aşıldı')}> ⚠</span>}
          </div>
        ))}
        {lanes.map((l) => (
          <LaneRow key={l} name={l} showName={lane !== 'none'} span={board.columns.length}>
            {board.columns.map((col) => {
              const cards = board.cards.filter((c) => c.column === col.status && laneOf(c) === l)
              const id = `${l}\u0000${col.status}`
              return (
                <div
                  key={col.status}
                  className={`bd-cell${over === id ? ' over' : ''}${col.over_wip ? ' wip' : ''}`}
                  onDragOver={(e) => {
                    if (!canWrite) return
                    e.preventDefault()
                    setOver(id)
                  }}
                  onDragLeave={() => setOver(null)}
                  onDrop={(e) => drop(e, col.status)}
                >
                  {cards.map((c) => (
                    <div
                      key={c.id}
                      className={`bd-card${c.done ? ' done' : ''}${drag === c.id ? ' dragging' : ''}`}
                      draggable={canWrite}
                      onDragStart={(e) => {
                        e.dataTransfer.setData('text/plain', c.id)
                        setDrag(c.id)
                      }}
                      onDragEnd={() => setDrag(null)}
                    >
                      <button className="link bd-title" onClick={() => onOpen?.(c.id)}>
                        {c.title}
                      </button>
                      {c.epic_title && lane !== 'epic' && <span className="bl-epic">{c.epic_title}</span>}
                      <div className="bd-meta">
                        <span title={ITEM_TYPE_LABEL[c.type as ItemType] ?? c.type}>{TYPE_ICON[c.type] ?? '•'}</span>
                        <span className="bl-key">{c.key}</span>
                        <span className="bd-who">{lane !== 'assignee' ? (c.assignee ?? '') : ''}</span>
                        {c.remaining_hours !== null && <span className="muted">{num(c.remaining_hours)}{' '}{t('sa')}</span>}
                        {c.story_points !== null && <span className="bl-points">{c.story_points}</span>}
                      </div>
                    </div>
                  ))}
                </div>
              )
            })}
          </LaneRow>
        ))}
      </div>
      {board.mode === 'kanban' && <p className="muted">{t('Aktif sprint yok: tüm açık işler ve son 14 günde biten işler gösteriliyor.')}</p>}
    </div>
  )
}

function LaneRow({ name, showName, span, children }: { name: string; showName: boolean; span: number; children: React.ReactNode }) {
  return (
    <>
      {showName && (
        <div className="bd-lane" style={{ gridColumn: `1 / span ${span}` }}>
          {name}
        </div>
      )}
      {children}
    </>
  )
}

function ColumnEditor({ cols, setCols, onSave }: { cols: BoardColumn[]; setCols: (c: BoardColumn[] | null) => void; onSave: () => void }) {
  const set = (i: number, patch: Partial<BoardColumn>) => setCols(cols.map((c, j) => (j === i ? { ...c, ...patch } : c)))
  const swap = (i: number, j: number) => {
    const next = [...cols]
    ;[next[i], next[j]] = [next[j], next[i]]
    setCols(next)
  }
  return (
    <div className="panel">
      <h3>{t('Board sütunları')}</h3>
      <table className="grid">
        <thead>
          <tr>
            <th>{t('Sıra')}</th>
            <th>{t('Ad')}</th>
            <th>{t('Durum kodu')}</th>
            <th>{t('Kategori')}</th>
            <th>{t('WIP limiti')}</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {cols.map((c, i) => (
            <tr key={i}>
              <td>
                <button className="link" disabled={i === 0} onClick={() => swap(i, i - 1)} aria-label={t('Sola')}>
                  ←
                </button>{' '}
                <button className="link" disabled={i === cols.length - 1} onClick={() => swap(i, i + 1)} aria-label={t('Sağa')}>
                  →
                </button>
              </td>
              <td>
                <input aria-label={t('Ad')} value={colName(c.name)} onChange={(e) => set(i, { name: e.target.value })} />
              </td>
              <td>
                <input aria-label={t('Durum kodu')} size={12} value={c.status} onChange={(e) => set(i, { status: e.target.value.toLowerCase().replace(/[^a-z0-9_]/g, '_') })} />
              </td>
              <td>
                <select aria-label={t('Kategori')} value={c.category} onChange={(e) => set(i, { category: e.target.value as BoardColumn['category'] })}>
                  {Object.entries(CATEGORY).map(([k, v]) => (
                    <option key={k} value={k}>
                      {v}
                    </option>
                  ))}
                </select>
              </td>
              <td>
                <input aria-label={t('WIP limiti')} type="number" min="1" size={4} value={c.wip_limit ?? ''} onChange={(e) => set(i, { wip_limit: e.target.value === '' ? null : Number(e.target.value) })} />
              </td>
              <td>
                <button className="link" disabled={cols.length === 1} onClick={() => setCols(cols.filter((_, j) => j !== i))}>
                  {t('Kaldır')}
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <div className="inline-form" style={{ marginTop: 8 }}>
        <button onClick={() => setCols([...cols, { status: `status_${cols.length + 1}`, name: t('Yeni sütun'), category: 'in_progress', wip_limit: null, count: 0, over_wip: false }])}>{t('+ Sütun')}</button>
        <button className="primary" onClick={onSave}>
          {t('Kaydet')}
        </button>
        <button onClick={() => setCols(null)}>{t('Vazgeç')}</button>
      </div>
      <p className="muted">{t('"Bitti" kategorisindeki durumlar sprint ilerlemesinde ve burn-down\'da tamamlanmış sayılır. Sütunu kaldırılan durumdaki işler ilk sütunda görünür.')}</p>
    </div>
  )
}
