import { useCallback, useEffect, useState, type FormEvent } from 'react'
import {
  api,
  can,
  ApiError,
  type ApprovalRules,
  ITEM_TYPES,
  ITEM_TYPE_LABEL,
  PROJECT_ROLE_LABELS,
  PROJECT_ROLES,
  type ItemType,
  type Me,
  type Project,
  type ProjectAccess,
  type ProjectMember,
  type ProjectBlock,
  type ProjectRole,
  type ScheduleResult,
  type User,
  type WorkItem,
} from './api'
import Backlog from './Backlog'
import Board from './Board'
import SprintReports from './SprintReports'
import WorkItemPanel from './WorkItemPanel'
import ItemList from './ItemList'
import ImportWizard from './ImportWizard'
import ExportFiles from './ExportFiles'
import ExportButton from './ExportButton'
import { sheet } from './xlsx'
import Budget from './Budget'
import Billing from './Billing'
import ProjectApprovals from './ProjectApprovals'
import Dashboard from './Dashboard'
import Costs from './Costs'
import EarnedValue from './EarnedValue'
import ProjectInfo, { CurrencyInput } from './ProjectInfo'
import Gantt from './gantt/Gantt'
import Travel from './Travel'
import { t, dmy } from './i18n'

const TAB_LABEL = { summary: t('Özet'), info: t('Künye'), list: t('Liste'), gantt: t('Gantt'), backlog: t('Backlog'), board: t('Board'), sprints: t('Sprintler'), costs: t('Maliyet'), budget: t('Bütçe'), travel: t('Seyahat'), ev: t('Kazanılmış değer'), billing: t('Hakediş'), approvals: t('Onaylar'), team: t('Ekip'), import: t('İçe / dışa aktar') }

// Project list and creation (FR-202); selecting a project opens its work items.
export default function Projects({ me, initial }: { me: Me; initial?: { key: string; tab: Tab } }) {
  const [projects, setProjects] = useState<Project[] | null>(null)
  const [selected, setSelected] = useState<{ key: string; tab?: Tab } | null>(initial ?? null)
  const [error, setError] = useState<string | null>(null)
  const empty = { key: '', name: '', methodology: 'hybrid', currency: me.tenant.base_currency || 'TRY', start_date: '' }
  const [form, setForm] = useState(empty)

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
      await api<Project>('POST', '/projects', { ...form, start_date: form.start_date || undefined })
      setForm(empty)
      load()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }

  if (selected) return <WorkItems me={me} projectKey={selected.key} initialTab={selected.tab} onBack={() => { setSelected(null); load() }} />

  return (
    <section className="page">
      {can(me, 'project.create') && (
        <form className="inline-form" onSubmit={create}>
          <input
            aria-label={t('Anahtar')}
            placeholder={t('Anahtar (HPM)')}
            value={form.key}
            onChange={(e) => setForm({ ...form, key: e.target.value.toUpperCase() })}
            pattern="[A-Z][A-Z0-9]{1,9}"
            required
            size={10}
          />
          <input aria-label={t('Proje adı')} placeholder={t('Proje adı')} value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} required />
          <select aria-label={t('Metodoloji')} value={form.methodology} onChange={(e) => setForm({ ...form, methodology: e.target.value })}>
            <option value="hybrid">{t('Hibrit')}</option>
            <option value="waterfall">{t('Waterfall')}</option>
            <option value="agile">{t('Agile')}</option>
          </select>
          <label className="small muted">
            {t('Para birimi')}{' '}
            <CurrencyInput id="new-cur" value={form.currency} onChange={(v) => setForm({ ...form, currency: v })} />
          </label>
          <label className="small muted">
            {t('Başlangıç')}{' '}
            <input type="date" aria-label={t('Başlangıç tarihi')} value={form.start_date} onChange={(e) => setForm({ ...form, start_date: e.target.value })} />
          </label>
          <button className="primary">{t('Proje oluştur')}</button>
        </form>
      )}
      {error && <p className="error" role="alert">{error}</p>}
      {projects === null ? (
        <p className="muted">{t('Yükleniyor…')}</p>
      ) : projects.length === 0 ? (
        <p className="muted">{t('Görebildiğiniz proje yok.')}</p>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>{t('Anahtar')}</th>
              <th>{t('Ad')}</th>
              <th>{t('Metodoloji')}</th>
              <th>{t('Durum')}</th>
              <th>{t('Başlangıç')}</th>
              <th>{t('Para birimi')}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {projects.map((p) => (
              <tr key={p.id} className="clickable" onClick={() => setSelected({ key: p.key })}>
                <td>{p.key}</td>
                <td>{p.name}</td>
                <td>{METHOD_LABEL[p.methodology]}</td>
                <td>{STATUS_LABEL[p.status]}</td>
                <td>{dmy(p.start_date)}</td>
                <td>{p.currency}</td>
                <td>
                  <button
                    className="link"
                    onClick={(e) => {
                      e.stopPropagation()
                      setSelected({ key: p.key, tab: 'info' })
                    }}
                  >
                    {t('Künye')}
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

const METHOD_LABEL: Record<Project['methodology'], string> = { hybrid: t('Hibrit'), waterfall: t('Waterfall'), agile: t('Agile') }
const STATUS_LABEL: Record<Project['status'], string> = { planned: t('Planlandı'), active: t('Aktif'), on_hold: t('Beklemede'), closed: t('Kapandı') }

const TABS = ['summary', 'info', 'list', 'gantt', 'backlog', 'board', 'sprints', 'costs', 'budget', 'travel', 'ev', 'billing', 'approvals', 'team', 'import'] as const
type Tab = (typeof TABS)[number]
// Money tabs the caller's role must allow (ADR 0046).
const TAB_PERM: Partial<Record<Tab, string>> = { costs: 'tab.costs', ev: 'tab.costs', budget: 'tab.budget', travel: 'tab.travel', billing: 'tab.billing' }

// Work item tree (FR-301..303): rows come back in tree order with WBS codes.
function WorkItems({ me, projectKey, initialTab, onBack }: { me: Me; projectKey: string; initialTab?: Tab; onBack: () => void }) {
  const [items, setItems] = useState<WorkItem[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [form, setForm] = useState<{ type: ItemType; title: string; parent_id: string }>({ type: 'task', title: '', parent_id: '' })
  const [sched, setSched] = useState<ScheduleResult | null>(null)
  const [project, setProject] = useState<Project | null>(null)
  const access: ProjectAccess = project?.access ?? 'read'
  const [open, setOpen] = useState<string | null>(null)
  const [stamp, setStamp] = useState(0)
  const [tab, setTab] = useState<Tab>(initialTab ?? 'summary')

  useEffect(() => {
    api<Project>('GET', `/projects/${projectKey}`)
      .then(setProject)
      .catch((e: Error) => setError(e.message))
  }, [projectKey])
  const canWrite = access !== 'read'
  const canManage = access === 'manage'
  // Whoever approves the project's hakediş sees the tab too (ADR 0055).
  const [approvesBilling, setApprovesBilling] = useState(false)
  useEffect(() => {
    api<ApprovalRules>('GET', `/projects/${projectKey}/approval-rules`)
      .then((r) => setApprovesBilling(r.items.some((x) => x.step === 'billing' && x.can_decide)))
      .catch(() => setApprovesBilling(false))
  }, [projectKey])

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
      if (err instanceof ApiError && err.field === 'start_date') setError(t('Zamanlamak için önce projenin başlangıç tarihini girin.'))
      else setError(err instanceof Error ? err.message : String(err))
    }
  }
  const critical = new Set((sched?.items ?? []).filter((i) => i.critical).map((i) => i.id))
  const warnings = new Map((sched?.items ?? []).filter((i) => i.warnings?.length).map((i) => [i.id, i.warnings!.join('; ')]))


  return (
    <section className="page">
      <button className="link" onClick={onBack}>
        {t('← Projeler')}
      </button>
      <h2>
        {projectKey}
        {project && <span className="muted"> · {project.name}</span>}
      </h2>
      <div className="tabs" role="tablist">
        {TABS.filter((k) => (k !== 'billing' || canManage || approvesBilling) && (!TAB_PERM[k] || can(me, TAB_PERM[k]))).map((k) => (
          <button key={k} role="tab" aria-selected={tab === k} className={tab === k ? 'active' : ''} onClick={() => setTab(k)}>
            {TAB_LABEL[k]}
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
      {tab === 'info' && project && (
        <ProjectInfo
          me={me}
          project={project}
          onSaved={(p) => {
            setProject(p)
            setStamp((n) => n + 1)
          }}
        />
      )}
      {tab === 'summary' && <Dashboard key={stamp} projectKey={projectKey} title={project ? `${projectKey} · ${project.name}` : projectKey} onOpen={setOpen} />}
      {tab === 'gantt' && <Gantt projectKey={projectKey} title={project ? `${projectKey} · ${project.name}` : projectKey} canWrite={canWrite} canManage={canManage} />}
      {tab === 'costs' && <Costs projectKey={projectKey} canWrite={canWrite} />}
      {tab === 'backlog' && <Backlog key={stamp} projectKey={projectKey} canWrite={canWrite} canManage={canManage} onOpen={setOpen} />}
      {tab === 'board' && <Board key={stamp} projectKey={projectKey} canWrite={canWrite} canManage={canManage} onOpen={setOpen} />}
      {tab === 'sprints' && <SprintReports projectKey={projectKey} />}
      {tab === 'budget' && <Budget projectKey={projectKey} canManage={canManage} />}
      {tab === 'travel' && <Travel projectKey={projectKey} canManage={canManage} />}
      {tab === 'billing' && (canManage || approvesBilling) && <Billing projectKey={projectKey} canTemplates={can(me, 'billing.templates')} />}
      {tab === 'approvals' && <ProjectApprovals projectKey={projectKey} me={me} />}
      {tab === 'ev' && <EarnedValue projectKey={projectKey} canWrite={canWrite} />}
      {tab === 'import' && <ExportFiles projectKey={projectKey} />}
      {tab === 'import' && canManage && (
        <ImportWizard
          projectKey={projectKey}
          onDone={(next) => {
            load()
            setStamp((n) => n + 1)
            setTab(next)
          }}
        />
      )}
      {tab === 'team' && <Members projectKey={projectKey} canManage={canManage} canResources={can(me, 'resources.manage')} />}
      {tab === 'list' && (
        <>
        {canWrite && (
          <form className="inline-form" onSubmit={create}>
            <select aria-label={t('Tip')} value={form.type} onChange={(e) => setForm({ ...form, type: e.target.value as ItemType })}>
              {ITEM_TYPES.map((k) => (
                <option key={k} value={k}>
                  {ITEM_TYPE_LABEL[k]}
                </option>
              ))}
            </select>
            <input aria-label={t('Başlık')} placeholder={t('Başlık')} value={form.title} onChange={(e) => setForm({ ...form, title: e.target.value })} required />
            <select aria-label={t('Üst öğe')} value={form.parent_id} onChange={(e) => setForm({ ...form, parent_id: e.target.value })}>
              <option value="">{t('(kök)')}</option>
              {(items ?? [])
                .filter((w) => w.type !== 'milestone')
                .map((w) => (
                  <option key={w.id} value={w.id}>
                    {w.wbs} {w.title}
                  </option>
                ))}
            </select>
            <button className="primary">{t('Ekle')}</button>
            {canManage && (
              <button type="button" onClick={() => void runSchedule()}>
                {t('Zamanla')}
              </button>
            )}
          </form>
        )}
        {error && <p className="error" role="alert">{error}</p>}
        {sched && (
          <p className="muted">
            {t('Planlanan bitiş: {finish_date} · {changed} öğenin tarihi değişti · kritik yoldaki öğeler kalın', { finish_date: dmy(sched.finish_date), changed: sched.changed })}
            {sched.warnings?.length ? ` · ${sched.warnings.join('; ')}` : ''}
          </p>
        )}
        {items === null ? (
          <p className="muted">{t('Yükleniyor…')}</p>
        ) : items.length === 0 ? (
          <p className="muted">{t('Henüz iş öğesi yok.')}</p>
        ) : (
          <ItemList
            projectKey={projectKey}
            items={items}
            typeLabel={ITEM_TYPE_LABEL}
            canWrite={canWrite}
            critical={critical}
            warnings={warnings}
            onOpen={setOpen}
            onChanged={() => {
              load()
              setStamp((n) => n + 1)
            }}
          />
        )}
        </>
      )}
    </section>
  )
}

// Project team and project roles (FR-106). Managers add, change and remove
// members; everyone with access sees the list. Each member's resource shows
// next to them (pilot feedback): the resource carries the cost rate (by its
// role) and capacity. Admins and the PMO create a missing one here.
function Members({ projectKey, canManage, canResources }: { projectKey: string; canManage: boolean; canResources: boolean }) {
  const [members, setMembers] = useState<ProjectMember[] | null>(null)
  const [users, setUsers] = useState<User[]>([])
  const [form, setForm] = useState<{ user_id: string; role: ProjectRole }>({ user_id: '', role: 'member' })
  const [error, setError] = useState<string | null>(null)
  const [blocks, setBlocks] = useState<ProjectBlock[]>([])
  const [blocking, setBlocking] = useState<{ user_id: string; reason: string } | null>(null)

  const load = useCallback(() => {
    api<{ items: ProjectMember[] }>('GET', `/projects/${projectKey}/members`)
      .then((r) => setMembers(r.items))
      .catch((e: Error) => setError(e.message))
    if (canManage)
      api<{ items: ProjectBlock[] }>('GET', `/projects/${projectKey}/blocks`)
        .then((r) => setBlocks(r.items))
        .catch(() => setBlocks([]))
  }, [projectKey, canManage])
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
  // Project block (ADR 0047): the user loses this project only.
  const blockedIds = new Set(blocks.map((b) => b.user_id))
  async function block(e: FormEvent) {
    e.preventDefault()
    if (!blocking?.user_id) return
    await run(() => api('PUT', `/projects/${projectKey}/blocks/${blocking.user_id}`, { reason: blocking.reason }))
    setBlocking(null)
  }
  const unblock = (userID: string) => run(() => api('DELETE', `/projects/${projectKey}/blocks/${userID}`))

  return (
    <>
      <div className="tab-tools">
        <h3>{t('Ekip')}</h3>
        <ExportButton name={`${projectKey}-${t('ekip')}`} disabled={!members?.length} sheets={() => [memberSheet(members ?? [])]} />
      </div>
      {canManage && (
        <form className="inline-form" onSubmit={add}>
          <select aria-label={t('Kişi')} value={form.user_id} onChange={(e) => setForm({ ...form, user_id: e.target.value })} required>
            <option value="">{t('Kişi seçin')}</option>
            {users
              .filter((u) => !inTeam.has(u.id))
              .map((u) => (
                <option key={u.id} value={u.id}>
                  {u.display_name} ({u.email})
                </option>
              ))}
          </select>
          <select aria-label={t('Proje rolü')} value={form.role} onChange={(e) => setForm({ ...form, role: e.target.value as ProjectRole })}>
            {PROJECT_ROLES.map((r) => (
              <option key={r} value={r}>
                {PROJECT_ROLE_LABELS[r]}
              </option>
            ))}
          </select>
          <button className="primary">{t('Ekibe ekle')}</button>
        </form>
      )}
      {error && <p className="error" role="alert">{error}</p>}
      {members === null ? (
        <p className="muted">{t('Yükleniyor…')}</p>
      ) : members.length === 0 ? (
        <p className="muted">{t('Ekipte kimse yok. Rolü tüm projeleri gören kişiler (ör. Yönetici, PMO) bu projeyi de görür.')}</p>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>{t('Ad')}</th>
              <th>{t('E-posta')}</th>
              <th>{t('Proje rolü')}</th>
              <th title={t('Maliyet oranı ve kapasite bu kaynaktan gelir')}>{t('Kaynak')}</th>
              <th title={t('Rol bazlı maliyet oranı bu role göre seçilir')}>{t('Kaynak rolü')}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {members.map((m) => (
              <tr key={m.user_id} className={m.blocked ? 'row-blocked' : undefined}>
                <td>
                  {m.display_name}
                  {m.blocked && <span className="ustatus ustatus-disabled">{t('Bu projede engelli')}</span>}
                </td>
                <td>{m.email}</td>
                <td>
                  {canManage ? (
                    <select aria-label={t('{display_name} proje rolü', { display_name: m.display_name })} value={m.role} onChange={(e) => void setRole(m.user_id, e.target.value as ProjectRole)}>
                      {PROJECT_ROLES.map((r) => (
                        <option key={r} value={r}>
                          {PROJECT_ROLE_LABELS[r]}
                        </option>
                      ))}
                    </select>
                  ) : (
                    PROJECT_ROLE_LABELS[m.role]
                  )}
                  {m.access === 'read' && m.role !== 'viewer' ? t(' (rolü gereği salt okunur)') : ''}
                </td>
                <td>
                  {m.resource_id ? (
                    m.resource_name
                  ) : canResources ? (
                    <button className="link" onClick={() => void run(() => api('POST', '/resources', { user_id: m.user_id, display_name: m.display_name }))}>
                      {t('Kaynak oluştur')}
                    </button>
                  ) : (
                    <span className="muted" title={t('Kaynağı yönetici veya PMO Kaynaklar ekranında tanımlar.')}>
                      {t('kaynak yok')}
                    </span>
                  )}
                </td>
                <td>{m.resource_role ?? (m.resource_id ? <span className="muted">{t('rol yok')}</span> : '')}</td>
                <td className="actions-cell">
                  {canManage && (
                    <button className="link" onClick={() => void run(() => api('DELETE', `/projects/${projectKey}/members/${m.user_id}`))}>
                      {t('Çıkar')}
                    </button>
                  )}
                  {canManage &&
                    (m.blocked ? (
                      <button className="link" onClick={() => void unblock(m.user_id)}>
                        {t('Engeli kaldır')}
                      </button>
                    ) : (
                      <button className="link danger" onClick={() => setBlocking({ user_id: m.user_id, reason: '' })}>
                        {t('Projede engelle')}
                      </button>
                    ))}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {canManage && (
        <section className="viz-section">
          <h3>{t('Projeden engellenenler')}</h3>
          <p className="muted small">{t('Engellenen kişi, rolü ya da ekip üyeliği ne olursa olsun bu projeyi göremez; diğer projeleri etkilenmez. Ekip üyeliği korunur, engel kalkınca erişimi geri gelir.')}</p>
          {blocking ? (
            <form className="inline-form" onSubmit={block}>
              <select aria-label={t('Kişi')} value={blocking.user_id} onChange={(e) => setBlocking({ ...blocking, user_id: e.target.value })} required>
                <option value="">{t('Kişi seçin')}</option>
                {users
                  .filter((u) => !blockedIds.has(u.id))
                  .map((u) => (
                    <option key={u.id} value={u.id}>
                      {u.display_name} ({u.email})
                    </option>
                  ))}
              </select>
              <input aria-label={t('Engelleme nedeni (isteğe bağlı)')} placeholder={t('Engelleme nedeni (isteğe bağlı)')} value={blocking.reason} onChange={(e) => setBlocking({ ...blocking, reason: e.target.value })} maxLength={500} />
              <button className="primary danger">{t('Projede engelle')}</button>
              <button type="button" className="chip" onClick={() => setBlocking(null)}>
                {t('Vazgeç')}
              </button>
            </form>
          ) : (
            <button className="chip" onClick={() => setBlocking({ user_id: '', reason: '' })}>
              {t('Birini bu projede engelle')}
            </button>
          )}
          {blocks.length === 0 ? (
            <p className="muted">{t('Bu projede engellenen kimse yok.')}</p>
          ) : (
            <table className="grid">
              <thead>
                <tr>
                  <th>{t('Ad')}</th>
                  <th>{t('Neden')}</th>
                  <th>{t('Engelleyen')}</th>
                  <th>{t('Tarih')}</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {blocks.map((b) => (
                  <tr key={b.user_id}>
                    <td>
                      {b.display_name} <span className="muted small">{b.email}</span>
                    </td>
                    <td>{b.reason ?? <span className="muted">—</span>}</td>
                    <td>{b.blocked_by ?? ''}</td>
                    <td>{dmy(b.created_at.slice(0, 10))}</td>
                    <td>
                      <button className="link" onClick={() => void unblock(b.user_id)}>
                        {t('Engeli kaldır')}
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </section>
      )}
    </>
  )
}

const memberSheet = (members: ProjectMember[]) =>
  sheet(t('Ekip'), [
    { label: t('Ad'), width: 26, value: (m) => m.display_name },
    { label: t('E-posta'), width: 32, value: (m) => m.email },
    { label: t('Proje rolü'), value: (m) => PROJECT_ROLE_LABELS[m.role] },
    { label: t('Kaynak'), width: 26, value: (m) => m.resource_name },
    { label: t('Kaynak rolü'), width: 22, value: (m) => m.resource_role },
    { label: t('Bu projede engelli'), value: (m) => (m.blocked ? t('Evet') : '') },
  ], members)
