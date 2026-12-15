import { useCallback, useEffect, useState, type DragEvent, type FormEvent } from 'react'
import { api, type Backlog as BacklogData, type BacklogItem, type ProjectMember, type Sprint } from './api'

const TYPE_ICON: Record<string, string> = { story: '📗', task: '☑️', bug: '🐞' }
const STATE_LABEL = { planned: 'Planlandı', active: 'Aktif', closed: 'Kapandı' }
const num = (v: number | null) => (v === null ? '' : v.toLocaleString('tr-TR'))

// Backlog and sprint planning (FR-407, FR-408). Rows are dragged to reorder
// the backlog or to move them between sprints and the backlog; managers
// create, start and close sprints.
export default function Backlog({ projectKey, canWrite, canManage, onOpen }: { projectKey: string; canWrite: boolean; canManage: boolean; onOpen?: (id: string) => void }) {
  const [data, setData] = useState<BacklogData | null>(null)
  const [members, setMembers] = useState<ProjectMember[]>([])
  const [error, setError] = useState<string | null>(null)
  const [drag, setDrag] = useState<string | null>(null)
  const [over, setOver] = useState<string | null>(null)
  const [newItem, setNewItem] = useState({ type: 'story', title: '', points: '' })
  const [sprintForm, setSprintForm] = useState<{ name: string; goal: string; start_date: string; end_date: string; capacity_points: string } | null>(null)
  const [closing, setClosing] = useState<{ sprint: Sprint; moveTo: string } | null>(null)

  const load = useCallback(() => {
    api<BacklogData>('GET', `/projects/${projectKey}/backlog`)
      .then(setData)
      .catch((e: Error) => setError(e.message))
  }, [projectKey])
  useEffect(load, [load])
  useEffect(() => {
    api<{ items: ProjectMember[] }>('GET', `/projects/${projectKey}/members`)
      .then((r) => setMembers(r.items.filter((m) => m.status !== 'disabled')))
      .catch(() => setMembers([]))
  }, [projectKey])

  async function run(fn: () => Promise<unknown>) {
    setError(null)
    try {
      await fn()
      load()
      return true
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
      return false
    }
  }

  // Moves the dragged row into a container (sprint id or null = backlog),
  // before the row it was dropped on (or at the end of the order).
  function drop(e: DragEvent, sprintID: string | null, before: string | null) {
    e.preventDefault()
    e.stopPropagation()
    const id = drag ?? e.dataTransfer.getData('text/plain')
    setDrag(null)
    setOver(null)
    if (!id || id === before) return
    void run(() => api<BacklogData>('POST', `/projects/${projectKey}/backlog/move`, { ids: [id], sprint_id: sprintID, before }).then(setData))
  }

  async function addItem(e: FormEvent) {
    e.preventDefault()
    const ok = await run(() =>
      api('POST', `/projects/${projectKey}/work-items`, {
        type: newItem.type,
        title: newItem.title,
        story_points: newItem.points === '' ? undefined : Number(newItem.points),
      }),
    )
    if (ok) setNewItem({ ...newItem, title: '', points: '' })
  }

  async function saveSprint(e: FormEvent) {
    e.preventDefault()
    if (!sprintForm) return
    const ok = await run(() =>
      api('POST', `/projects/${projectKey}/sprints`, {
        name: sprintForm.name,
        goal: sprintForm.goal || null,
        start_date: sprintForm.start_date,
        end_date: sprintForm.end_date,
        capacity_points: sprintForm.capacity_points === '' ? null : Number(sprintForm.capacity_points),
      }),
    )
    if (ok) setSprintForm(null)
  }

  function openSprintForm() {
    // Next sprint starts the Monday after the last one, two weeks long.
    const last = data?.sprints.at(-1)
    const start = new Date(last ? last.end_date : new Date().toISOString().slice(0, 10))
    start.setUTCDate(start.getUTCDate() + (last ? 1 : 0))
    while (start.getUTCDay() !== 1) start.setUTCDate(start.getUTCDate() + 1)
    const end = new Date(start)
    end.setUTCDate(end.getUTCDate() + 11)
    const n = (data?.sprints.length ?? 0) + 1
    setSprintForm({ name: `Sprint ${n}`, goal: '', start_date: start.toISOString().slice(0, 10), end_date: end.toISOString().slice(0, 10), capacity_points: '' })
  }

  if (!data) return error ? <p className="error" role="alert">{error}</p> : <p className="muted">Yükleniyor…</p>
  const planned = data.sprints.filter((s) => s.state === 'planned')

  const rows = (items: BacklogItem[], sprintID: string | null) => (
    <ul className={`bl-list${over === (sprintID ?? 'backlog') ? ' over' : ''}`}>
      {items.map((it) => (
        <li
          key={it.id}
          className={`bl-row${it.done ? ' done' : ''}${drag === it.id ? ' dragging' : ''}`}
          draggable={canWrite}
          onDragStart={(e) => {
            e.dataTransfer.setData('text/plain', it.id)
            setDrag(it.id)
          }}
          onDragEnd={() => {
            setDrag(null)
            setOver(null)
          }}
          onDragOver={(e) => canWrite && e.preventDefault()}
          onDrop={(e) => drop(e, sprintID, it.id)}
        >
          <span className="bl-type" title={it.type}>
            {TYPE_ICON[it.type] ?? '•'}
          </span>
          <span className="bl-key">{it.key}</span>
          <button className="link bl-title" onClick={() => onOpen?.(it.id)}>
            {it.title}
          </button>
          {it.epic_key && (
            <span className="bl-epic" title={it.epic_key}>
              {it.epic_title}
            </span>
          )}
          <span className="bl-status">{it.status}</span>
          {canWrite ? (
            <select aria-label="Sorumlu" className="bl-assignee" value={it.assignee_id ?? ''} onChange={(e) => void run(() => api('PATCH', `/work-items/${it.id}`, { assignee_id: e.target.value || null }))}>
              <option value="">Atanmadı</option>
              {members.map((m) => (
                <option key={m.user_id} value={m.user_id}>
                  {m.display_name}
                </option>
              ))}
            </select>
          ) : (
            <span className="bl-assignee">{it.assignee ?? ''}</span>
          )}
          <span className="bl-points" title="Story point">
            {num(it.story_points)}
          </span>
        </li>
      ))}
    </ul>
  )

  const container = (sprintID: string | null) => ({
    onDragOver: (e: DragEvent) => {
      if (!canWrite) return
      e.preventDefault()
      setOver(sprintID ?? 'backlog')
    },
    onDragLeave: () => setOver(null),
    onDrop: (e: DragEvent) => drop(e, sprintID, null),
  })

  return (
    <div className="bl-root">
      {error && <p className="error" role="alert">{error}</p>}
      {data.sprints.map((s) => {
        const capPct = s.capacity_points ? Math.round((s.points / s.capacity_points) * 100) : null
        return (
          <section key={s.id} className={`bl-sprint ${s.state}`} {...container(s.id)}>
            <header>
              <strong>{s.name}</strong>
              <span className={`lvl ${s.state === 'active' ? 'green' : ''}`}>{STATE_LABEL[s.state]}</span>
              <span className="muted">
                {s.start_date} – {s.end_date} · {s.items} iş · {num(s.points)} SP
                {s.capacity_points !== null && ` / kapasite ${num(s.capacity_points)} SP`}
                {capPct !== null && capPct > 100 && <strong className="over-cap"> · kapasite aşıldı (%{capPct})</strong>}
                {s.state === 'active' && ` · tamamlanan ${num(s.done_points)} SP`}
              </span>
              {canManage && (
                <span className="bl-actions">
                  {s.state === 'planned' && (
                    <>
                      <button disabled={data.sprints.some((x) => x.state === 'active')} title={data.sprints.some((x) => x.state === 'active') ? 'Önce aktif sprint kapanmalı' : undefined} onClick={() => void run(() => api('POST', `/sprints/${s.id}/start`))}>
                        Başlat
                      </button>
                      <button className="link" onClick={() => void run(() => api('DELETE', `/sprints/${s.id}`))}>
                        Sil
                      </button>
                    </>
                  )}
                  {s.state === 'active' && <button onClick={() => setClosing({ sprint: s, moveTo: planned[0]?.id ?? '' })}>Sprinti kapat</button>}
                </span>
              )}
            </header>
            {s.goal && <p className="muted">Hedef: {s.goal}</p>}
            {s.entries.length === 0 ? <p className="muted bl-empty">İşleri buraya sürükleyin.</p> : rows(s.entries, s.id)}
          </section>
        )
      })}

      {closing && (
        <div className="panel">
          <h3>{closing.sprint.name} kapatılıyor</h3>
          <p>
            {closing.sprint.done_items} / {closing.sprint.items} iş tamamlandı ({num(closing.sprint.done_points)} / {num(closing.sprint.points)} SP). Bitmeyen {closing.sprint.items - closing.sprint.done_items} iş nereye taşınsın?
          </p>
          <div className="inline-form">
            <select aria-label="Bitmeyenler" value={closing.moveTo} onChange={(e) => setClosing({ ...closing, moveTo: e.target.value })}>
              <option value="">Backlog</option>
              {planned.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </select>
            <button
              className="primary"
              onClick={() =>
                void run(() => api('POST', `/sprints/${closing.sprint.id}/close`, { move_to: closing.moveTo || null })).then((ok) => ok && setClosing(null))
              }
            >
              Kapat
            </button>
            <button onClick={() => setClosing(null)}>Vazgeç</button>
          </div>
        </div>
      )}

      {canManage &&
        (sprintForm ? (
          <form className="panel inline-form" onSubmit={(e) => void saveSprint(e)}>
            <input aria-label="Sprint adı" size={12} value={sprintForm.name} onChange={(e) => setSprintForm({ ...sprintForm, name: e.target.value })} required />
            <input aria-label="Başlangıç" type="date" value={sprintForm.start_date} onChange={(e) => setSprintForm({ ...sprintForm, start_date: e.target.value })} required />
            <input aria-label="Bitiş" type="date" value={sprintForm.end_date} onChange={(e) => setSprintForm({ ...sprintForm, end_date: e.target.value })} required />
            <input aria-label="Kapasite (SP)" type="number" min="0" size={6} placeholder="Kapasite SP" value={sprintForm.capacity_points} onChange={(e) => setSprintForm({ ...sprintForm, capacity_points: e.target.value })} />
            <input aria-label="Sprint hedefi" placeholder="Sprint hedefi" value={sprintForm.goal} onChange={(e) => setSprintForm({ ...sprintForm, goal: e.target.value })} />
            <button className="primary">Sprint oluştur</button>
            <button type="button" onClick={() => setSprintForm(null)}>
              Vazgeç
            </button>
          </form>
        ) : (
          <button onClick={openSprintForm}>+ Sprint oluştur</button>
        ))}

      <section className="bl-sprint backlog" {...container(null)}>
        <header>
          <strong>Backlog</strong>
          <span className="muted">
            {data.backlog.length} iş · {num(data.backlog.reduce((t, i) => t + (i.story_points ?? 0), 0))} SP
          </span>
        </header>
        {data.backlog.length === 0 ? <p className="muted bl-empty">Backlog boş.</p> : rows(data.backlog, null)}
        {canWrite && (
          <form className="inline-form" onSubmit={(e) => void addItem(e)}>
            <select aria-label="Tip" value={newItem.type} onChange={(e) => setNewItem({ ...newItem, type: e.target.value })}>
              <option value="story">Story</option>
              <option value="task">Görev</option>
              <option value="bug">Bug</option>
            </select>
            <input aria-label="Başlık" placeholder="Yeni iş başlığı" value={newItem.title} onChange={(e) => setNewItem({ ...newItem, title: e.target.value })} required />
            <input aria-label="Story point" type="number" min="0" step="0.5" size={4} placeholder="SP" value={newItem.points} onChange={(e) => setNewItem({ ...newItem, points: e.target.value })} />
            <button className="primary">Ekle</button>
          </form>
        )}
      </section>
      <p className="muted">Story point ve saat birbirine çevrilmez. Bitmiş sayılan durum: {data.done_statuses.join(', ')}.</p>
    </div>
  )
}
