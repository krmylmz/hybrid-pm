import { useCallback, useEffect, useState, type DragEvent, type FormEvent } from 'react'
import { api, ITEM_TYPE_LABEL, type ItemType, type Backlog as BacklogData, type BacklogItem, type ProjectMember, type Sprint } from './api'
import { t, dmy, locale, pct, colName } from './i18n'
import ExportButton from './ExportButton'
import { sheet } from './xlsx'

const TYPE_ICON: Record<string, string> = { story: '📗', task: '☑️', bug: '🐞' }
const STATE_LABEL = { planned: t('Planlandı'), active: t('Aktif'), closed: t('Kapandı') }
const num = (v: number | null) => (v === null ? '' : v.toLocaleString(locale))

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
    setSprintForm({ name: t('Sprint {n}', { n }), goal: '', start_date: start.toISOString().slice(0, 10), end_date: end.toISOString().slice(0, 10), capacity_points: '' })
  }

  if (!data) return error ? <p className="error" role="alert">{error}</p> : <p className="muted">{t('Yükleniyor…')}</p>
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
          <span className="bl-type" title={ITEM_TYPE_LABEL[it.type as ItemType] ?? it.type}>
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
          <span className="bl-status">{colName(it.status_name)}</span>
          {canWrite ? (
            <select aria-label={t('Sorumlu')} className="bl-assignee" value={it.assignee_id ?? ''} onChange={(e) => void run(() => api('PATCH', `/work-items/${it.id}`, { assignee_id: e.target.value || null }))}>
              <option value="">{t('Atanmadı')}</option>
              {members.map((m) => (
                <option key={m.user_id} value={m.user_id}>
                  {m.display_name}
                </option>
              ))}
            </select>
          ) : (
            <span className="bl-assignee">{it.assignee ?? ''}</span>
          )}
          <span className="bl-points" title={t('Story point')}>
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

  const exportSheets = () => [
    sheet(t('Backlog'), [
      { label: t('Sprint'), value: (x) => x.sprint?.name ?? t('Backlog') },
      { label: t('Sprint durumu'), value: (x) => (x.sprint ? STATE_LABEL[x.sprint.state] : '') },
      { label: t('Anahtar'), width: 12, value: (x) => x.it.key },
      { label: t('Tip'), width: 12, value: (x) => ITEM_TYPE_LABEL[x.it.type] },
      { label: t('Başlık'), width: 48, value: (x) => x.it.title },
      { label: t('Epic'), width: 28, value: (x) => x.it.epic_title },
      { label: t('Durum'), value: (x) => colName(x.it.status_name) },
      { label: t('Sorumlu'), width: 24, value: (x) => x.it.assignee },
      { label: t('Öncelik'), kind: 'int', width: 10, value: (x) => x.it.priority },
      { label: t('Story point'), kind: 'num', value: (x) => x.it.story_points },
      { label: t('Tahmin (sa)'), kind: 'num', value: (x) => x.it.estimate_hours },
      { label: t('Kalan (sa)'), kind: 'num', value: (x) => x.it.remaining_hours },
    ], [...data.sprints.flatMap((s) => s.entries.map((it) => ({ sprint: s as Sprint | null, it }))), ...data.backlog.map((it) => ({ sprint: null, it }))]),
  ]

  return (
    <div className="bl-root">
      <div className="tab-tools">
        <ExportButton name={`${projectKey}-backlog`} sheets={exportSheets} />
      </div>
      {error && <p className="error" role="alert">{error}</p>}
      {data.sprints.map((s) => {
        const capPct = s.capacity_points ? Math.round((s.points / s.capacity_points) * 100) : null
        return (
          <section key={s.id} className={`bl-sprint ${s.state}`} {...container(s.id)}>
            <header>
              <strong>{s.name}</strong>
              <span className={`lvl ${s.state === 'active' ? 'green' : ''}`}>{STATE_LABEL[s.state]}</span>
              <span className="muted">
                {t('{start_date} – {end_date} · {items} iş · {points} SP', { start_date: dmy(s.start_date), end_date: dmy(s.end_date), items: s.items, points: num(s.points) })}
                {s.capacity_points !== null && t(' / kapasite {capacity_points} SP', { capacity_points: num(s.capacity_points) })}
                {capPct !== null && capPct > 100 && <strong className="over-cap">{' '}{t('· kapasite aşıldı ({capPct})', { capPct: pct(capPct) })}</strong>}
                {s.state === 'active' && t(' · tamamlanan {done_points} SP', { done_points: num(s.done_points) })}
              </span>
              {canManage && (
                <span className="bl-actions">
                  {s.state === 'planned' && (
                    <>
                      <button disabled={data.sprints.some((x) => x.state === 'active')} title={data.sprints.some((x) => x.state === 'active') ? t('Önce aktif sprint kapanmalı') : undefined} onClick={() => void run(() => api('POST', `/sprints/${s.id}/start`))}>
                        {t('Başlat')}
                      </button>
                      <button className="link" onClick={() => void run(() => api('DELETE', `/sprints/${s.id}`))}>
                        {t('Sil')}
                      </button>
                    </>
                  )}
                  {s.state === 'active' && <button onClick={() => setClosing({ sprint: s, moveTo: planned[0]?.id ?? '' })}>{t('Sprinti kapat')}</button>}
                </span>
              )}
            </header>
            {s.goal && <p className="muted">{t('Hedef:')}{' '}{s.goal}</p>}
            {s.entries.length === 0 ? <p className="muted bl-empty">{t('İşleri buraya sürükleyin.')}</p> : rows(s.entries, s.id)}
          </section>
        )
      })}

      {closing && (
        <div className="panel">
          <h3>{t('{name} kapatılıyor', { name: closing.sprint.name })}</h3>
          <p>
            {t('{done} / {items} iş tamamlandı ({done_points} / {points} SP). Bitmeyen {open} iş nereye taşınsın?', { done: closing.sprint.done_items, items: closing.sprint.items, done_points: num(closing.sprint.done_points), points: num(closing.sprint.points), open: closing.sprint.items - closing.sprint.done_items })}
          </p>
          <div className="inline-form">
            <select aria-label={t('Bitmeyenler')} value={closing.moveTo} onChange={(e) => setClosing({ ...closing, moveTo: e.target.value })}>
              <option value="">{t('Backlog')}</option>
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
              {t('Kapat')}
            </button>
            <button onClick={() => setClosing(null)}>{t('Vazgeç')}</button>
          </div>
        </div>
      )}

      {canManage &&
        (sprintForm ? (
          <form className="panel inline-form" onSubmit={(e) => void saveSprint(e)}>
            <input aria-label={t('Sprint adı')} size={12} value={sprintForm.name} onChange={(e) => setSprintForm({ ...sprintForm, name: e.target.value })} required />
            <input aria-label={t('Başlangıç')} type="date" value={sprintForm.start_date} onChange={(e) => setSprintForm({ ...sprintForm, start_date: e.target.value })} required />
            <input aria-label={t('Bitiş')} type="date" value={sprintForm.end_date} onChange={(e) => setSprintForm({ ...sprintForm, end_date: e.target.value })} required />
            <input aria-label={t('Kapasite (SP)')} type="number" min="0" size={6} placeholder={t('Kapasite SP')} value={sprintForm.capacity_points} onChange={(e) => setSprintForm({ ...sprintForm, capacity_points: e.target.value })} />
            <input aria-label={t('Sprint hedefi')} placeholder={t('Sprint hedefi')} value={sprintForm.goal} onChange={(e) => setSprintForm({ ...sprintForm, goal: e.target.value })} />
            <button className="primary">{t('Sprint oluştur')}</button>
            <button type="button" onClick={() => setSprintForm(null)}>
              {t('Vazgeç')}
            </button>
          </form>
        ) : (
          <button onClick={openSprintForm}>{t('+ Sprint oluştur')}</button>
        ))}

      <section className="bl-sprint backlog" {...container(null)}>
        <header>
          <strong>{t('Backlog')}</strong>
          <span className="muted">
            {data.backlog.length}{' '}{t('iş · {num} SP', { num: num(data.backlog.reduce((sum, i) => sum + (i.story_points ?? 0), 0)) })}
          </span>
        </header>
        {data.backlog.length === 0 ? <p className="muted bl-empty">{t('Backlog boş.')}</p> : rows(data.backlog, null)}
        {canWrite && (
          <form className="inline-form" onSubmit={(e) => void addItem(e)}>
            <select aria-label={t('Tip')} value={newItem.type} onChange={(e) => setNewItem({ ...newItem, type: e.target.value })}>
              <option value="story">{t('Story')}</option>
              <option value="task">{t('Görev')}</option>
              <option value="bug">{t('Bug')}</option>
            </select>
            <input aria-label={t('Başlık')} placeholder={t('Yeni iş başlığı')} value={newItem.title} onChange={(e) => setNewItem({ ...newItem, title: e.target.value })} required />
            <input aria-label={t('Story point')} type="number" min="0" step="0.5" size={4} placeholder={t('SP')} value={newItem.points} onChange={(e) => setNewItem({ ...newItem, points: e.target.value })} />
            <button className="primary">{t('Ekle')}</button>
          </form>
        )}
      </section>
      <p className="muted">{t('Story point ve saat birbirine çevrilmez. Bitmiş sayılan durum: {v}.', { v: data.done_statuses.join(', ') })}</p>
    </div>
  )
}
