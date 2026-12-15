import { useCallback, useEffect, useState, type DragEvent } from 'react'
import { api, type Board as BoardData, type BoardCard, type BoardColumn } from './api'

type Lane = 'none' | 'assignee' | 'epic'
const TYPE_ICON: Record<string, string> = { story: '📗', task: '☑️', bug: '🐞' }
const CATEGORY = { todo: 'Yapılacak', in_progress: 'Devam', done: 'Bitti' }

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

  if (!board) return error ? <p className="error" role="alert">{error}</p> : <p className="muted">Yükleniyor…</p>

  const laneOf = (c: BoardCard) => (lane === 'assignee' ? (c.assignee ?? 'Atanmadı') : lane === 'epic' ? (c.epic_title ?? 'Epic yok') : '')
  const lanes = lane === 'none' ? [''] : [...new Set(board.cards.map(laneOf))].sort((a, b) => a.localeCompare(b, 'tr'))
  const sp = board.sprint

  return (
    <div className="bd-root">
      <div className="inline-form bd-bar">
        <strong>{sp ? `${sp.name} (${sp.start_date} – ${sp.end_date})` : 'Kanban: tüm açık işler'}</strong>
        {sp && (
          <span className="muted">
            {sp.done_points} / {sp.points} SP tamamlandı · kalan {sp.remaining} sa
          </span>
        )}
        <label className="muted">
          Kulvar{' '}
          <select value={lane} onChange={(e) => setLane(e.target.value as Lane)}>
            <option value="none">Yok</option>
            <option value="assignee">Sorumlu</option>
            <option value="epic">Epic</option>
          </select>
        </label>
        {canManage && !editing && <button onClick={() => setEditing(board.columns.map((c) => ({ ...c })))}>Sütunları düzenle</button>}
      </div>
      {error && <p className="error" role="alert">{error}</p>}
      {editing && <ColumnEditor cols={editing} setCols={setEditing} onSave={() => void run(() => api('PUT', `/projects/${projectKey}/board/columns`, { columns: editing })).then((ok) => ok && setEditing(null))} />}

      <div className="bd-grid" style={{ gridTemplateColumns: `repeat(${board.columns.length}, minmax(180px, 1fr))` }}>
        {board.columns.map((col) => (
          <div key={col.status} className={`bd-head${col.over_wip ? ' over' : ''}`}>
            {col.name}{' '}
            <span className="muted">
              {col.count}
              {col.wip_limit !== null && ` / ${col.wip_limit}`}
            </span>
            {col.over_wip && <span title="WIP limiti aşıldı"> ⚠</span>}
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
                        <span title={c.type}>{TYPE_ICON[c.type] ?? '•'}</span>
                        <span className="bl-key">{c.key}</span>
                        <span className="bd-who">{lane !== 'assignee' ? (c.assignee ?? '') : ''}</span>
                        {c.remaining_hours !== null && <span className="muted">{c.remaining_hours} sa</span>}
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
      {board.mode === 'kanban' && <p className="muted">Aktif sprint yok: tüm açık işler ve son 14 günde biten işler gösteriliyor.</p>}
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
      <h3>Board sütunları</h3>
      <table className="grid">
        <thead>
          <tr>
            <th>Sıra</th>
            <th>Ad</th>
            <th>Durum kodu</th>
            <th>Kategori</th>
            <th>WIP limiti</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {cols.map((c, i) => (
            <tr key={i}>
              <td>
                <button className="link" disabled={i === 0} onClick={() => swap(i, i - 1)} aria-label="Sola">
                  ←
                </button>{' '}
                <button className="link" disabled={i === cols.length - 1} onClick={() => swap(i, i + 1)} aria-label="Sağa">
                  →
                </button>
              </td>
              <td>
                <input aria-label="Ad" value={c.name} onChange={(e) => set(i, { name: e.target.value })} />
              </td>
              <td>
                <input aria-label="Durum kodu" size={12} value={c.status} onChange={(e) => set(i, { status: e.target.value.toLowerCase().replace(/[^a-z0-9_]/g, '_') })} />
              </td>
              <td>
                <select aria-label="Kategori" value={c.category} onChange={(e) => set(i, { category: e.target.value as BoardColumn['category'] })}>
                  {Object.entries(CATEGORY).map(([k, v]) => (
                    <option key={k} value={k}>
                      {v}
                    </option>
                  ))}
                </select>
              </td>
              <td>
                <input aria-label="WIP limiti" type="number" min="1" size={4} value={c.wip_limit ?? ''} onChange={(e) => set(i, { wip_limit: e.target.value === '' ? null : Number(e.target.value) })} />
              </td>
              <td>
                <button className="link" disabled={cols.length === 1} onClick={() => setCols(cols.filter((_, j) => j !== i))}>
                  Kaldır
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <div className="inline-form" style={{ marginTop: 8 }}>
        <button onClick={() => setCols([...cols, { status: `status_${cols.length + 1}`, name: 'Yeni sütun', category: 'in_progress', wip_limit: null, count: 0, over_wip: false }])}>+ Sütun</button>
        <button className="primary" onClick={onSave}>
          Kaydet
        </button>
        <button onClick={() => setCols(null)}>Vazgeç</button>
      </div>
      <p className="muted">"Bitti" kategorisindeki durumlar sprint ilerlemesinde ve burn-down'da tamamlanmış sayılır. Sütunu kaldırılan durumdaki işler ilk sütunda görünür.</p>
    </div>
  )
}
