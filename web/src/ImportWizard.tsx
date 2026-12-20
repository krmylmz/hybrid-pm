import { useEffect, useMemo, useRef, useState, type ChangeEvent } from 'react'
import { api, type Resource, type UserAdmin as User } from './api'
import { t, num, dmy } from './i18n'
import { GROUP, noteText, type ImportNote } from './importText'

type Kind = 'msproject' | 'jira'
type Action = 'user' | 'resource' | 'create' | 'skip'
type Person = { name: string; email?: string; group?: string; items: number; hours: number; rate?: number | null; action: Action; auto: boolean; user_id: string | null; resource_id: string | null; match?: string }
type Sprint = { name: string; items: number; exists: boolean; state?: string; start_date: string; end_date: string }
type Result = {
  dry_run: boolean
  items: number
  by_type: Record<string, number>
  dependencies: number
  assigned: number
  assignments: number
  resources_created: number
  rates_created: number
  members_added: number
  sprints_created: number
  can_create_resources: boolean
  people: Person[]
  sprints: Sprint[]
  log: ImportNote[]
}
type Choice = { action: Action | ''; id?: string }

const SOURCES: Record<Kind, { title: string; accept: string; field: string; what: string }> = {
  msproject: {
    title: t('MS Project (XML)'),
    accept: '.xml,application/xml,text/xml',
    field: 'xml',
    what: t('Görevler, özet görevler (faz), kilometre taşları, süreler, tarihler, kısıtlar, son tarihler, iş saatleri, % tamamlanma, notlar, öncül/ardıl bağlantıları, kaynaklar (kişi/rol, ücret) ve atamaları. MS Project\'te Farklı Kaydet > XML biçimi ile kaydedin.'),
  },
  jira: {
    title: t('Jira (CSV)'),
    accept: '.csv,text/csv',
    field: 'csv',
    what: t('Epik, hikâye, görev, hata ve alt görevler; durum, öncelik, atanan kişi, tahmin, story point, son tarih, sprint ve "Blocks" bağlantıları. Jira\'da Filtre > Dışa aktar > CSV (tüm alanlar) ile alın.'),
  },
}
const TYPE_LABEL: Record<string, string> = { phase: t('Faz'), epic: t('Epic'), feature: t('Feature'), story: t('Story'), task: t('Görev'), subtask: t('Subtask'), bug: t('Bug'), milestone: t('Milestone') }

// ImportWizard is the import screen (ADR 0037): pick a file, review what it
// will create (who the people are, sprints, every warning), adjust the
// choices and only then write. Every change re-runs the dry run, so the
// preview is always what the import will do.
export default function ImportWizard({ projectKey, onDone }: { projectKey: string; onDone: (tab: 'list' | 'gantt' | 'backlog') => void }) {
  const [kind, setKind] = useState<Kind | null>(null)
  const [file, setFile] = useState<{ name: string; text: string } | null>(null)
  const [preview, setPreview] = useState<Result | null>(null)
  const [done, setDone] = useState<Result | null>(null)
  const [busy, setBusy] = useState<'check' | 'import' | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [choices, setChoices] = useState<Record<string, Choice>>({})
  const [addMembers, setAddMembers] = useState(true)
  const [sprints, setSprints] = useState({ on: true, start: '', days: 14 })
  const [users, setUsers] = useState<User[]>([])
  const [resources, setResources] = useState<Resource[]>([])
  const run = useRef(0)

  useEffect(() => {
    api<{ items: User[] }>('GET', '/users').then((r) => setUsers(r.items.filter((u) => u.can_write))).catch(() => setUsers([]))
    api<{ items: Resource[] }>('GET', '/resources').then((r) => setResources(r.items)).catch(() => setResources([]))
  }, [done])

  function body(dryRun: boolean) {
    if (!kind || !file) return null
    const people = Object.entries(choices)
      .filter(([, c]) => c.action !== '')
      .map(([name, c]) => ({ name, action: c.action, id: c.id }))
    return { [SOURCES[kind].field]: file.text, dry_run: dryRun, people, add_members: addMembers, sprints: sprints.on, sprint_start: sprints.start || undefined, sprint_days: sprints.days || undefined }
  }

  // The dry run follows every change of the file or the choices.
  useEffect(() => {
    const b = body(true)
    if (!b || done) return
    const n = ++run.current
    const timer = window.setTimeout(() => {
      setBusy('check')
      setError(null)
      api<Result>('POST', `/projects/${projectKey}/import/${kind}`, b)
        .then((r) => n === run.current && setPreview(r))
        .catch((e: Error) => n === run.current && (setError(e.message), setPreview(null)))
        .finally(() => n === run.current && setBusy(null))
    }, 300)
    return () => window.clearTimeout(timer)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [file, choices, addMembers, sprints, kind, projectKey, done])

  async function pick(k: Kind, e: ChangeEvent<HTMLInputElement>) {
    const f = e.target.files?.[0]
    e.target.value = ''
    if (!f) return
    setError(null)
    setDone(null)
    setPreview(null)
    setChoices({})
    if (f.size > 20 << 20) {
      setError(t('Dosya 20 MB sınırını aşıyor.'))
      return
    }
    setKind(k)
    setFile({ name: f.name, text: await f.text() })
  }

  async function doImport() {
    const b = body(false)
    if (!b) return
    run.current++
    setBusy('import')
    setError(null)
    try {
      setDone(await api<Result>('POST', `/projects/${projectKey}/import/${kind}`, b))
      setPreview(null)
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(null)
    }
  }

  function reset() {
    run.current++
    setKind(null)
    setFile(null)
    setPreview(null)
    setDone(null)
    setChoices({})
    setError(null)
  }

  const setChoice = (name: string, v: string) => {
    const [action, id] = v.split(':') as [Action | '', string | undefined]
    setChoices((c) => ({ ...c, [name]: { action, id } }))
  }
  const createAll = () => {
    if (!preview) return
    const next = { ...choices }
    for (const p of preview.people) if (p.action === 'skip') next[p.name] = { action: 'create' }
    setChoices(next)
  }

  if (done && file && kind) {
    return (
      <section className="imp">
        <div className="imp-done" role="status">
          <h3>{t('İçe aktarma tamamlandı')}</h3>
          <p>{t('{file} dosyasından {items} iş ve {dependencies} bağımlılık eklendi.', { file: file.name, items: done.items, dependencies: done.dependencies })}</p>
          <Summary r={done} kind={kind} />
          <p>
            <button className="primary" onClick={() => onDone(kind === 'jira' ? 'backlog' : 'gantt')}>
              {kind === 'jira' ? t('Backlog\'a git') : t('Gantt\'a git')}
            </button>{' '}
            <button onClick={() => onDone('list')}>{t('Listeye git')}</button>{' '}
            <button className="link" onClick={reset}>
              {t('Başka bir dosya içe aktar')}
            </button>
          </p>
        </div>
        <Log notes={done.log} fileName={file.name} />
      </section>
    )
  }

  return (
    <section className="imp">
      {!file && (
        <>
          <p className="muted">{t('Önce dosya kontrol edilir ve ne ekleneceği gösterilir; siz onaylayana kadar hiçbir şey yazılmaz.')}</p>
          <div className="imp-sources">
            {(Object.keys(SOURCES) as Kind[]).map((k) => (
              <div key={k} className="imp-box imp-source">
                <h3>{SOURCES[k].title}</h3>
                <p className="small muted">{SOURCES[k].what}</p>
                <label className="button primary">
                  {t('Dosya seç')}
                  <input type="file" accept={SOURCES[k].accept} onChange={(e) => void pick(k, e)} hidden />
                </label>
                {k === 'msproject' && (
                  <>
                    {' '}
                    <a className="small" href={`/api/v1/projects/${projectKey}/export/msproject`}>
                      {t('Bu projeyi MS Project XML olarak dışa aktar')}
                    </a>
                  </>
                )}
              </div>
            ))}
          </div>
        </>
      )}
      {error && (
        <p className="error" role="alert">
          {t('Dosya içe aktarılamıyor: {error}', { error })}
        </p>
      )}
      {file && kind && (
        <>
          <p>
            <strong>{file.name}</strong> · {SOURCES[kind].title}{' '}
            <button className="link" onClick={reset}>
              {t('Başka dosya seç')}
            </button>
            {busy === 'check' && <span className="muted"> · {t('kontrol ediliyor…')}</span>}
          </p>
          {preview && (
            <>
              <h3>{t('1. Ne eklenecek')}</h3>
              <Summary r={preview} kind={kind} />
              <People r={preview} choices={choices} users={users} resources={resources} onChoice={setChoice} onCreateAll={createAll} addMembers={addMembers} setAddMembers={setAddMembers} />
              {kind === 'jira' && preview.sprints.length > 0 && <Sprints r={preview} opts={sprints} setOpts={setSprints} />}
              <h3>{t('{n}. Kontrol günlüğü', { n: kind === 'jira' && preview.sprints.length > 0 ? 4 : 3 })}</h3>
              <Log notes={preview.log} fileName={file.name} />
              <p className="imp-actions">
                <button className="primary" disabled={busy !== null} onClick={() => void doImport()}>
                  {busy === 'import' ? t('İçe aktarılıyor…') : t('{items} işi içe aktar', { items: preview.items })}
                </button>{' '}
                <button className="link" onClick={reset}>
                  {t('Vazgeç')}
                </button>
              </p>
            </>
          )}
        </>
      )}
    </section>
  )
}

function Summary({ r, kind }: { r: Result; kind: Kind }) {
  const warn = r.log.filter((n) => n.level === 'warning').length
  const skipped = r.people.filter((p) => p.action === 'skip').length
  return (
    <div className="imp-cards">
      <div className="imp-box stat">
        <b>{num(r.items)}</b>
        <span>{t('iş')}</span>
        <small className="muted">
          {Object.entries(r.by_type)
            .map(([k, v]) => `${num(v)} ${TYPE_LABEL[k] ?? k}`)
            .join(' · ')}
        </small>
      </div>
      <div className="imp-box stat">
        <b>{num(r.dependencies)}</b>
        <span>{t('bağımlılık')}</span>
      </div>
      <div className="imp-box stat">
        <b>{num(r.people.length)}</b>
        <span>{t('kişi / kaynak')}</span>
        <small className="muted">
          {t('{matched} eşleşti · {create} oluşturulacak · {skipped} atamasız', { matched: r.people.filter((p) => p.action === 'user' || p.action === 'resource').length, create: r.people.filter((p) => p.action === 'create').length, skipped })}
        </small>
      </div>
      <div className="imp-box stat">
        <b>{num(r.assigned)}</b>
        <span>{t('sorumlusu atanan iş')}</span>
        <small className="muted">{t('{n} kaynak ataması (planlı saat)', { n: num(r.assignments) })}</small>
      </div>
      {kind === 'jira' && (
        <div className="imp-box stat">
          <b>{num(r.sprints.length)}</b>
          <span>{t('sprint')}</span>
          <small className="muted">{t('{n} yeni', { n: r.sprints_created })}</small>
        </div>
      )}
      <div className={`imp-box stat ${warn ? 'warn' : ''}`}>
        <b>{num(warn)}</b>
        <span>{t('uyarı')}</span>
      </div>
    </div>
  )
}

function People({ r, choices, users, resources, onChoice, onCreateAll, addMembers, setAddMembers }: { r: Result; choices: Record<string, Choice>; users: User[]; resources: Resource[]; onChoice: (name: string, v: string) => void; onCreateAll: () => void; addMembers: boolean; setAddMembers: (v: boolean) => void }) {
  if (r.people.length === 0) {
    return (
      <>
        <h3>{t('2. Kişiler ve kaynaklar')}</h3>
        <p className="muted">{t('Dosyada atanmış kişi ya da kaynak yok.')}</p>
      </>
    )
  }
  const skipped = r.people.filter((p) => p.action === 'skip').length
  return (
    <>
      <h3>{t('2. Kişiler ve kaynaklar')}</h3>
      <p className="small muted">
        {t('Dosyadaki her kişi için ne yapılacağını seçin. Kullanıcıyla eşleşen kişi işlerin sorumlusu olur; kaynakla eşleşen kişinin saatleri plana (maliyet, kapasite) yazılır. Sistemde olmayan kişiler için yeni kaynak oluşturabilirsiniz; dosyadaki saatlik ücret de kaynağa eklenir.')}
      </p>
      {!r.can_create_resources && skipped > 0 && <p className="small info">{t('Yeni kaynak oluşturmak için admin veya PMO yetkisi gerekir; eşleşmeyen kişiler atamasız kalır.')}</p>}
      <table className="grid imp-people">
        <thead>
          <tr>
            <th>{t('Dosyadaki kişi')}</th>
            <th className="num">{t('İş')}</th>
            <th className="num">{t('Saat')}</th>
            <th className="num">{t('Ücret/sa')}</th>
            <th>{t('Ne yapılsın?')}</th>
          </tr>
        </thead>
        <tbody>
          {r.people.map((p) => {
            const c = choices[p.name]
            const value = c && c.action !== '' ? (c.id ? `${c.action}:${c.id}` : c.action) : ''
            const auto = p.action === 'user' ? t('Otomatik: kullanıcı {name}', { name: p.match ?? '' }) : p.action === 'resource' ? t('Otomatik: kaynak {name}', { name: p.match ?? '' }) : t('Otomatik: eşleşme yok, atamasız')
            return (
              <tr key={p.name} className={p.action === 'skip' ? 'imp-skip' : ''}>
                <td>
                  {p.name}
                  {p.email && p.email !== p.name && <div className="small muted">{p.email}</div>}
                  {p.group && <div className="small muted">{p.group}</div>}
                </td>
                <td className="num">{num(p.items)}</td>
                <td className="num">{num(p.hours)}</td>
                <td className="num">{p.rate ? num(p.rate) : '—'}</td>
                <td>
                  <select aria-label={t('{name} için eşleme', { name: p.name })} value={value} onChange={(e) => onChoice(p.name, e.target.value)}>
                    <option value="">{auto}</option>
                    <option value="create" disabled={!r.can_create_resources}>
                      {t('Yeni kaynak oluştur')}
                    </option>
                    <option value="skip">{t('Atama yapma')}</option>
                    <optgroup label={t('Kullanıcı')}>
                      {users.map((u) => (
                        <option key={u.id} value={`user:${u.id}`}>
                          {u.display_name} ({u.email})
                        </option>
                      ))}
                    </optgroup>
                    <optgroup label={t('Kaynak')}>
                      {resources.map((x) => (
                        <option key={x.id} value={`resource:${x.id}`}>
                          {x.display_name}
                        </option>
                      ))}
                    </optgroup>
                  </select>
                  {p.action === 'create' && <span className="small muted"> {t('yeni kaynak')}</span>}
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
      <p className="small">
        {r.can_create_resources && skipped > 0 && (
          <>
            <button onClick={onCreateAll}>{t('Eşleşmeyen {n} kişi için kaynak oluştur', { n: skipped })}</button>{' '}
          </>
        )}
        <label>
          <input type="checkbox" checked={addMembers} onChange={(e) => setAddMembers(e.target.checked)} /> {t('Eşleşen kullanıcıları proje ekibine üye olarak ekle (işlerini görebilmeleri için)')}
        </label>
      </p>
    </>
  )
}

function Sprints({ r, opts, setOpts }: { r: Result; opts: { on: boolean; start: string; days: number }; setOpts: (o: { on: boolean; start: string; days: number }) => void }) {
  return (
    <>
      <h3>{t('3. Sprintler')}</h3>
      <p className="small">
        <label>
          <input type="checkbox" checked={opts.on} onChange={(e) => setOpts({ ...opts, on: e.target.checked })} /> {t('Dosyadaki sprintleri oluştur ve hikâye/görev/hataları içine koy')}
        </label>
        {opts.on && (
          <>
            {' · '}
            <label>
              {t('İlk sprint başlangıcı')} <input type="date" value={opts.start} onChange={(e) => setOpts({ ...opts, start: e.target.value })} />
            </label>{' '}
            <label>
              {t('Süre (gün)')} <input type="number" min={1} max={90} size={3} value={opts.days} onChange={(e) => setOpts({ ...opts, days: Number(e.target.value) || 14 })} />
            </label>
          </>
        )}
      </p>
      {opts.on && (
        <table className="grid">
          <thead>
            <tr>
              <th>{t('Sprint')}</th>
              <th className="num">{t('İş')}</th>
              <th>{t('Tarihler')}</th>
              <th>{t('Durum')}</th>
            </tr>
          </thead>
          <tbody>
            {[...r.sprints].sort((a, b) => (a.start_date || '9').localeCompare(b.start_date || '9')).map((s) => (
              <tr key={s.name}>
                <td>{s.name}</td>
                <td className="num">{num(s.items)}</td>
                <td>{s.start_date ? `${dmy(s.start_date)} – ${dmy(s.end_date)}` : '—'}</td>
                <td>{s.exists ? (s.state === 'closed' ? t('Projede var, kapalı: işler backlog\'da kalır') : t('Projede var: işler eklenir')) : t('Yeni (planlandı)')}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </>
  )
}

// Log groups notes by kind, warnings first; each group opens to its items.
function Log({ notes, fileName }: { notes: ImportNote[]; fileName: string }) {
  const [filter, setFilter] = useState<'all' | 'warning'>('all')
  const groups = useMemo(() => {
    const m = new Map<string, ImportNote[]>()
    for (const n of notes) if (filter === 'all' || n.level === 'warning') m.set(n.code, [...(m.get(n.code) ?? []), n])
    return [...m.entries()].sort((a, b) => (a[1][0].level === b[1][0].level ? 0 : a[1][0].level === 'warning' ? -1 : 1))
  }, [notes, filter])
  function download() {
    const lines = notes.map((n) => `${n.level === 'warning' ? t('UYARI') : t('BİLGİ')}\t${n.item ?? ''}\t${noteText(n)}`)
    const blob = new Blob([`${fileName}\n\n${lines.join('\n')}\n`], { type: 'text/plain;charset=utf-8' })
    const a = document.createElement('a')
    a.href = URL.createObjectURL(blob)
    a.download = `${fileName}.log.txt`
    a.click()
    URL.revokeObjectURL(a.href)
  }
  if (notes.length === 0) return <p className="info">{t('Sorun bulunmadı: dosyadaki her şey olduğu gibi alınacak.')}</p>
  return (
    <div className="imp-log">
      <p className="small">
        <label>
          <input type="radio" checked={filter === 'all'} onChange={() => setFilter('all')} /> {t('Tümü ({n})', { n: notes.length })}
        </label>{' '}
        <label>
          <input type="radio" checked={filter === 'warning'} onChange={() => setFilter('warning')} /> {t('Yalnızca uyarılar ({n})', { n: notes.filter((n) => n.level === 'warning').length })}
        </label>
        {' · '}
        <button className="link" onClick={download}>
          {t('Günlüğü indir (.txt)')}
        </button>
      </p>
      {groups.map(([code, list]) => (
        <details key={code} className={`imp-group imp-${list[0].level}`} open={list.length <= 3}>
          <summary>
            <span className="imp-level">{list[0].level === 'warning' ? '⚠' : 'ℹ'}</span> {GROUP[code] ?? code} <span className="muted">({num(list.length)})</span>
          </summary>
          <ul>
            {list.slice(0, 200).map((n, i) => (
              <li key={i}>
                {n.item && <strong>{n.item}: </strong>}
                {noteText(n)}
              </li>
            ))}
            {list.length > 200 && <li className="muted">{t('… ve {n} tane daha (tamamı indirilen günlükte)', { n: list.length - 200 })}</li>}
          </ul>
        </details>
      ))}
    </div>
  )
}
