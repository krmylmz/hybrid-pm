import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, ApiError, ITEM_TYPES, type ItemType, type Project, type ScheduleResult, type WorkItem } from './api'

const TYPE_LABEL: Record<ItemType, string> = {
  phase: 'Faz',
  epic: 'Epic',
  feature: 'Feature',
  story: 'Story',
  task: 'Görev',
  subtask: 'Subtask',
  bug: 'Bug',
  milestone: 'Milestone',
}

// Project list and creation (FR-202); selecting a project opens its work items.
export default function Projects() {
  const [projects, setProjects] = useState<Project[] | null>(null)
  const [selected, setSelected] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [form, setForm] = useState({ key: '', name: '', methodology: 'hybrid' })

  const load = useCallback(() => {
    api<{ items: Project[] }>('GET', '/projects')
      .then((r) => setProjects(r.items))
      .catch((e: Error) => setError(e.message))
  }, [])
  useEffect(load, [load])

  async function create(e: FormEvent) {
    e.preventDefault()
    setError(null)
    try {
      await api<Project>('POST', '/projects', form)
      setForm({ key: '', name: '', methodology: 'hybrid' })
      load()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }

  if (selected) return <WorkItems projectKey={selected} onBack={() => setSelected(null)} />

  return (
    <section className="page">
      <form className="inline-form" onSubmit={create}>
        <input
          aria-label="Anahtar"
          placeholder="Anahtar (HPM)"
          value={form.key}
          onChange={(e) => setForm({ ...form, key: e.target.value.toUpperCase() })}
          pattern="[A-Z][A-Z0-9]{1,9}"
          required
          size={10}
        />
        <input aria-label="Proje adı" placeholder="Proje adı" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} required />
        <select aria-label="Metodoloji" value={form.methodology} onChange={(e) => setForm({ ...form, methodology: e.target.value })}>
          <option value="hybrid">Hibrit</option>
          <option value="waterfall">Waterfall</option>
          <option value="agile">Agile</option>
        </select>
        <button className="primary">Proje oluştur</button>
      </form>
      {error && <p className="error" role="alert">{error}</p>}
      {projects === null ? (
        <p className="muted">Yükleniyor…</p>
      ) : projects.length === 0 ? (
        <p className="muted">Henüz proje yok.</p>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>Anahtar</th>
              <th>Ad</th>
              <th>Metodoloji</th>
              <th>Durum</th>
              <th>Para birimi</th>
            </tr>
          </thead>
          <tbody>
            {projects.map((p) => (
              <tr key={p.id} className="clickable" onClick={() => setSelected(p.key)}>
                <td>{p.key}</td>
                <td>{p.name}</td>
                <td>{p.methodology}</td>
                <td>{p.status}</td>
                <td>{p.currency}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}

// Work item tree (FR-301..303): rows come back in tree order with WBS codes.
function WorkItems({ projectKey, onBack }: { projectKey: string; onBack: () => void }) {
  const [items, setItems] = useState<WorkItem[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [form, setForm] = useState<{ type: ItemType; title: string; parent_id: string }>({ type: 'task', title: '', parent_id: '' })
  const [sched, setSched] = useState<ScheduleResult | null>(null)

  const load = useCallback(() => {
    api<{ items: WorkItem[] }>('GET', `/projects/${projectKey}/work-items`)
      .then((r) => setItems(r.items))
      .catch((e: Error) => setError(e.message))
  }, [projectKey])
  useEffect(load, [load])

  async function create(e: FormEvent) {
    e.preventDefault()
    setError(null)
    try {
      await api('POST', `/projects/${projectKey}/work-items`, {
        type: form.type,
        title: form.title,
        parent_id: form.parent_id || undefined,
      })
      setForm({ ...form, title: '' })
      load()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }

  // Runs the CPM scheduler and stores the dates (FR-401..404).
  async function runSchedule() {
    setError(null)
    try {
      setSched(await api<ScheduleResult>('POST', `/projects/${projectKey}/schedule`, {}))
      load()
    } catch (err) {
      if (err instanceof ApiError && err.field === 'start_date') setError('Zamanlamak için önce projenin başlangıç tarihini girin.')
      else setError(err instanceof Error ? err.message : String(err))
    }
  }
  const critical = new Set((sched?.items ?? []).filter((i) => i.critical).map((i) => i.id))
  const warnings = new Map((sched?.items ?? []).filter((i) => i.warnings?.length).map((i) => [i.id, i.warnings!.join('; ')]))

  async function remove(w: WorkItem) {
    try {
      await api('DELETE', `/work-items/${w.id}`)
      load()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }

  return (
    <section className="page">
      <button className="link" onClick={onBack}>
        ← Projeler
      </button>
      <h2>{projectKey} · İş kırılımı</h2>
      <form className="inline-form" onSubmit={create}>
        <select aria-label="Tip" value={form.type} onChange={(e) => setForm({ ...form, type: e.target.value as ItemType })}>
          {ITEM_TYPES.map((t) => (
            <option key={t} value={t}>
              {TYPE_LABEL[t]}
            </option>
          ))}
        </select>
        <input aria-label="Başlık" placeholder="Başlık" value={form.title} onChange={(e) => setForm({ ...form, title: e.target.value })} required />
        <select aria-label="Üst öğe" value={form.parent_id} onChange={(e) => setForm({ ...form, parent_id: e.target.value })}>
          <option value="">(kök)</option>
          {(items ?? [])
            .filter((w) => w.type !== 'milestone')
            .map((w) => (
              <option key={w.id} value={w.id}>
                {w.wbs} {w.title}
              </option>
            ))}
        </select>
        <button className="primary">Ekle</button>
        <button type="button" onClick={() => void runSchedule()}>
          Zamanla
        </button>
      </form>
      {error && <p className="error" role="alert">{error}</p>}
      {sched && (
        <p className="muted">
          Planlanan bitiş: {sched.finish_date} · {sched.changed} öğenin tarihi değişti · kritik yoldaki öğeler kalın
          {sched.warnings?.length ? ` · ${sched.warnings.join('; ')}` : ''}
        </p>
      )}
      {items === null ? (
        <p className="muted">Yükleniyor…</p>
      ) : items.length === 0 ? (
        <p className="muted">Henüz iş öğesi yok.</p>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>WBS</th>
              <th>Anahtar</th>
              <th>Tip</th>
              <th>Başlık</th>
              <th>Durum</th>
              <th>Süre (gün)</th>
              <th>Başlangıç</th>
              <th>Bitiş</th>
              <th>Tahmin (sa)</th>
              <th>SP</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {items.map((w) => (
              <tr key={w.id} style={critical.has(w.id) ? { fontWeight: 600 } : undefined} title={warnings.get(w.id)}>
                <td>{w.wbs}</td>
                <td>{w.key}</td>
                <td>{TYPE_LABEL[w.type]}</td>
                <td style={{ paddingLeft: 8 + (w.wbs.split('.').length - 1) * 16 }}>{w.title}</td>
                <td>{w.status}</td>
                <td>{w.duration_days ?? ''}</td>
                <td>{w.start_date ?? ''}</td>
                <td>
                  {w.finish_date ?? ''}
                  {warnings.has(w.id) ? ' ⚠' : ''}
                </td>
                <td>{w.estimate_hours ?? ''}</td>
                <td>{w.story_points ?? ''}</td>
                <td>
                  <button className="link" onClick={() => remove(w)} aria-label={`${w.key} sil`}>
                    Sil
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}
