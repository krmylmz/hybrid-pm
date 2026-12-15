import { useCallback, useEffect, useState, type FormEvent } from 'react'
import {
  api,
  ApiError,
  ITEM_TYPES,
  PROJECT_CREATORS,
  PROJECT_ROLE_LABELS,
  PROJECT_ROLES,
  type ItemType,
  type Me,
  type Project,
  type ProjectAccess,
  type ProjectMember,
  type ProjectRole,
  type ScheduleResult,
  type User,
  type WorkItem,
} from './api'
import Backlog from './Backlog'
import Board from './Board'
import SprintReports from './SprintReports'
import WorkItemPanel from './WorkItemPanel'
import Budget from './Budget'
import Dashboard from './Dashboard'
import Costs from './Costs'
import EarnedValue from './EarnedValue'
import Gantt from './gantt/Gantt'

const TAB_LABEL = { summary: 'Özet', list: 'Liste', gantt: 'Gantt', backlog: 'Backlog', board: 'Board', sprints: 'Sprintler', costs: 'Maliyet', budget: 'Bütçe', ev: 'Kazanılmış değer', team: 'Ekip' }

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
export default function Projects({ me }: { me: Me }) {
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
      {PROJECT_CREATORS.includes(me.user.role) && (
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
      )}
      {error && <p className="error" role="alert">{error}</p>}
      {projects === null ? (
        <p className="muted">Yükleniyor…</p>
      ) : projects.length === 0 ? (
        <p className="muted">Görebildiğiniz proje yok.</p>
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
  const [access, setAccess] = useState<ProjectAccess>('read')
  const [open, setOpen] = useState<string | null>(null)
  const [stamp, setStamp] = useState(0)
  const [tab, setTab] = useState<'summary' | 'list' | 'gantt' | 'backlog' | 'board' | 'sprints' | 'costs' | 'budget' | 'ev' | 'team'>('summary')

  useEffect(() => {
    api<Project>('GET', `/projects/${projectKey}`)
      .then((p) => setAccess(p.access))
      .catch((e: Error) => setError(e.message))
  }, [projectKey])
  const canWrite = access !== 'read'
  const canManage = access === 'manage'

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
      <h2>{projectKey}</h2>
      <div className="tabs" role="tablist">
        {(['summary', 'list', 'gantt', 'backlog', 'board', 'sprints', 'costs', 'budget', 'ev', 'team'] as const).map((t) => (
          <button key={t} role="tab" aria-selected={tab === t} className={tab === t ? 'active' : ''} onClick={() => setTab(t)}>
            {TAB_LABEL[t]}
          </button>
        ))}
      </div>
      {open && (
        <WorkItemPanel
          key={open}
          itemRef={open}
          projectKey={projectKey}
          canWrite={canWrite}
          onClose={() => setOpen(null)}
          onChanged={() => {
            load()
            setStamp((n) => n + 1)
          }}
        />
      )}
      {tab === 'summary' && <Dashboard key={stamp} projectKey={projectKey} onOpen={setOpen} />}
      {tab === 'gantt' && <Gantt projectKey={projectKey} canWrite={canWrite} canManage={canManage} />}
      {tab === 'costs' && <Costs projectKey={projectKey} canWrite={canWrite} />}
      {tab === 'backlog' && <Backlog key={stamp} projectKey={projectKey} canWrite={canWrite} canManage={canManage} onOpen={setOpen} />}
      {tab === 'board' && <Board key={stamp} projectKey={projectKey} canWrite={canWrite} canManage={canManage} onOpen={setOpen} />}
      {tab === 'sprints' && <SprintReports projectKey={projectKey} />}
      {tab === 'budget' && <Budget projectKey={projectKey} canManage={canManage} />}
      {tab === 'ev' && <EarnedValue projectKey={projectKey} canWrite={canWrite} />}
      {tab === 'team' && <Members projectKey={projectKey} canManage={canManage} />}
      {tab === 'list' && (
        <>
        <p className="small">
          <a href={`/api/v1/projects/${projectKey}/work-items/export?format=xlsx`}>Excel'e aktar</a> · <a href={`/api/v1/projects/${projectKey}/work-items/export?format=csv`}>CSV</a>
        </p>
        {canWrite && (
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
            {canManage && (
              <button type="button" onClick={() => void runSchedule()}>
                Zamanla
              </button>
            )}
          </form>
        )}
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
                  <td style={{ paddingLeft: 8 + (w.wbs.split('.').length - 1) * 16 }}>
                    <button className="link" onClick={() => setOpen(w.id)}>
                      {w.title}
                    </button>
                  </td>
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
                    {canWrite && (
                      <button className="link" onClick={() => remove(w)} aria-label={`${w.key} sil`}>
                        Sil
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        </>
      )}
    </section>
  )
}

// Project team and project roles (FR-106). Managers add, change and remove
// members; everyone with access sees the list.
function Members({ projectKey, canManage }: { projectKey: string; canManage: boolean }) {
  const [members, setMembers] = useState<ProjectMember[] | null>(null)
  const [users, setUsers] = useState<User[]>([])
  const [form, setForm] = useState<{ user_id: string; role: ProjectRole }>({ user_id: '', role: 'member' })
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(() => {
    api<{ items: ProjectMember[] }>('GET', `/projects/${projectKey}/members`)
      .then((r) => setMembers(r.items))
      .catch((e: Error) => setError(e.message))
  }, [projectKey])
  useEffect(load, [load])
  useEffect(() => {
    if (!canManage) return
    api<{ items: User[] }>('GET', '/users')
      .then((r) => setUsers(r.items))
      .catch(() => setUsers([]))
  }, [canManage])

  async function run(fn: () => Promise<unknown>) {
    setError(null)
    try {
      await fn()
      load()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }
  const setRole = (userID: string, role: ProjectRole) => run(() => api('PUT', `/projects/${projectKey}/members/${userID}`, { role }))
  const inTeam = new Set((members ?? []).map((m) => m.user_id))

  async function add(e: FormEvent) {
    e.preventDefault()
    await setRole(form.user_id, form.role)
    setForm({ ...form, user_id: '' })
  }

  return (
    <>
      <h3>Ekip</h3>
      {canManage && (
        <form className="inline-form" onSubmit={add}>
          <select aria-label="Kişi" value={form.user_id} onChange={(e) => setForm({ ...form, user_id: e.target.value })} required>
            <option value="">Kişi seçin</option>
            {users
              .filter((u) => !inTeam.has(u.id))
              .map((u) => (
                <option key={u.id} value={u.id}>
                  {u.display_name} ({u.email})
                </option>
              ))}
          </select>
          <select aria-label="Proje rolü" value={form.role} onChange={(e) => setForm({ ...form, role: e.target.value as ProjectRole })}>
            {PROJECT_ROLES.map((r) => (
              <option key={r} value={r}>
                {PROJECT_ROLE_LABELS[r]}
              </option>
            ))}
          </select>
          <button className="primary">Ekibe ekle</button>
        </form>
      )}
      {error && <p className="error" role="alert">{error}</p>}
      {members === null ? (
        <p className="muted">Yükleniyor…</p>
      ) : members.length === 0 ? (
        <p className="muted">Ekipte kimse yok. Yönetici ve PMO tüm projeleri görür.</p>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>Ad</th>
              <th>E-posta</th>
              <th>Proje rolü</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {members.map((m) => (
              <tr key={m.user_id}>
                <td>{m.display_name}</td>
                <td>{m.email}</td>
                <td>
                  {canManage ? (
                    <select aria-label={`${m.display_name} proje rolü`} value={m.role} onChange={(e) => void setRole(m.user_id, e.target.value as ProjectRole)}>
                      {PROJECT_ROLES.map((r) => (
                        <option key={r} value={r}>
                          {PROJECT_ROLE_LABELS[r]}
                        </option>
                      ))}
                    </select>
                  ) : (
                    PROJECT_ROLE_LABELS[m.role]
                  )}
                  {m.access === 'read' && m.role !== 'viewer' ? ' (sistem rolü gereği salt okunur)' : ''}
                </td>
                <td>
                  {canManage && (
                    <button className="link" onClick={() => void run(() => api('DELETE', `/projects/${projectKey}/members/${m.user_id}`))}>
                      Çıkar
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </>
  )
}
