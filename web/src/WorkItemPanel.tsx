import { useCallback, useEffect, useRef, useState, type ChangeEvent, type FormEvent } from 'react'
import { api, upload, CONSTRAINT_TYPES, type Activity, type ConstraintType, type Dependency, type WorkItem, type Attachment, type Board, type ChecklistItem, type Comment, type Me, type ProjectMember, type Watchers, type WorkItemDetail } from './api'
import { t, locale, colName } from './i18n'
import { CONSTRAINT_LABEL, DEP_LABEL } from './constraints'
import { RaiseHand } from './RaiseHand'

type Tab = 'details' | 'comments' | 'activity'

const FIELD_LABEL: Record<string, string> = {
  title: t('Başlık'), description: t('Açıklama'), status: t('Durum'), priority: t('Öncelik'), assignee: t('Sorumlu'), type: t('Tip'),
  start_date: t('Başlangıç'), finish_date: t('Bitiş'), deadline: t('Son tarih'), duration_days: t('Süre'), estimate_hours: t('Tahmin (sa)'),
  remaining_hours: t('Kalan (sa)'), story_points: 'SP', percent_complete: t('Tamamlanma %'), sprint_id: t('Sprint'), parent_id: t('Üst öğe'),
  sort_order: t('Sıra'), constraint_type: t('Kısıt'), constraint_date: t('Kısıt tarihi'),
}
const ENTITY_LABEL: Record<string, string> = { comment: 'yorum', attachment: 'dosya', checklist_item: t('kontrol maddesi'), assignment: 'atama', time_entry: t('zaman girişi'), work_item: t('iş'), help_request: t('yardım talebi') }
const ACTION_LABEL: Record<string, string> = { create: 'ekledi', update: t('değiştirdi'), delete: 'sildi', plan: t('sprint planladı'), take: t('üstlendi'), resolved: t('çözdü'), cancelled: t('geri çekti') }
const show = (v: unknown) => (v === null || v === undefined || v === '' ? '—' : typeof v === 'string' ? v : JSON.stringify(v))
const kb = (n: number) => (n < 1024 ? `${n} B` : n < 1 << 20 ? t('{v} KB', { v: (n / 1024).toFixed(1) }) : t('{v} MB', { v: (n / (1 << 20)).toFixed(1) }))
const when = (s: string) => new Date(s).toLocaleString(locale, { dateStyle: 'short', timeStyle: 'short' })

// Work item detail panel (FR-309, FR-311): opens from the right on every
// project screen. Fields save on change; comments mention project members.
export default function WorkItemPanel({ itemRef, projectKey, canWrite, onClose, onChanged }: { itemRef: string; projectKey: string; canWrite: boolean; onClose: () => void; onChanged: () => void }) {
  const [item, setItem] = useState<WorkItemDetail | null>(null)
  const [tab, setTab] = useState<Tab>('details')
  const [members, setMembers] = useState<ProjectMember[]>([])
  const [statuses, setStatuses] = useState<{ status: string; name: string }[]>([])
  const [error, setError] = useState<string | null>(null)
  const [watchers, setWatchers] = useState<Watchers | null>(null)

  const load = useCallback(() => {
    api<WorkItemDetail>('GET', `/work-items/${itemRef}`)
      .then(setItem)
      .catch((e: Error) => setError(e.message))
  }, [itemRef])
  useEffect(load, [load])
  useEffect(() => {
    api<Watchers>('GET', `/work-items/${itemRef}/watchers`)
      .then(setWatchers)
      .catch(() => setWatchers(null))
  }, [itemRef])

  async function toggleWatch() {
    if (!watchers) return
    try {
      setWatchers(await api<Watchers>(watchers.watching ? 'DELETE' : 'PUT', `/work-items/${itemRef}/watch`, watchers.watching ? undefined : {}))
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }
  useEffect(() => {
    api<{ items: ProjectMember[] }>('GET', `/projects/${projectKey}/members`)
      .then((r) => setMembers(r.items.filter((m) => m.status !== 'disabled')))
      .catch(() => setMembers([]))
    api<Board>('GET', `/projects/${projectKey}/board`)
      .then((b) => setStatuses(b.columns.map((c) => ({ status: c.status, name: colName(c.name) }))))
      .catch(() => setStatuses([]))
  }, [projectKey])
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])

  async function patch(body: Record<string, unknown>) {
    setError(null)
    try {
      setItem(await api<WorkItemDetail>('PATCH', `/work-items/${itemRef}`, body))
      onChanged()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
      load()
    }
  }

  const statusOptions = item && !statuses.some((s) => s.status === item.status) ? [...statuses, { status: item.status, name: item.status }] : statuses
  const num = (v: string) => (v === '' ? null : Number(v))

  return (
    <aside className="wp-panel" role="dialog" aria-label={t('İş öğesi ayrıntısı')}>
      <header className="wp-head">
        <span className="bl-key">{item?.key ?? itemRef}</span>
        <span className="wp-watch">
          {watchers && (
            <button className="link" aria-pressed={watchers.watching} onClick={() => void toggleWatch()} title={watchers.items.map((w) => w.display_name).join(', ')}>
              {watchers.watching ? t('İzlemeyi bırak') : t('İzle')} · {watchers.items.length}
            </button>
          )}
          <button className="link" onClick={onClose} aria-label={t('Kapat')}>
            ✕
          </button>
        </span>
      </header>
      {error && <p className="error" role="alert">{error}</p>}
      {!item ? (
        <p className="muted">{t('Yükleniyor…')}</p>
      ) : (
        <>
          <RaiseHand itemId={item.id} canWrite={canWrite} />
          <input className="wp-title" aria-label={t('Başlık')} defaultValue={item.title} key={`t-${item.updated_at}`} disabled={!canWrite} onBlur={(e) => e.target.value !== item.title && void patch({ title: e.target.value })} />
          <div className="tabs compact" role="tablist">
            {(
              [
                ['details', t('Ayrıntılar')],
                ['comments', t('Yorumlar')],
                ['activity', t('Geçmiş')],
              ] as const
            ).map(([k, label]) => (
              <button key={k} role="tab" aria-selected={tab === k} className={tab === k ? 'active' : ''} onClick={() => setTab(k)}>
                {label}
              </button>
            ))}
          </div>
          {tab === 'details' && (
            <>
              <dl className="wp-fields">
                <dt>{t('Durum')}</dt>
                <dd>
                  <select aria-label={t('Durum')} value={item.status} disabled={!canWrite} onChange={(e) => void patch({ status: e.target.value })}>
                    {statusOptions.map((s) => (
                      <option key={s.status} value={s.status}>
                        {s.name}
                      </option>
                    ))}
                  </select>
                </dd>
                <dt>{t('Sorumlu')}</dt>
                <dd>
                  <select aria-label={t('Sorumlu')} value={item.assignee_id ?? ''} disabled={!canWrite} onChange={(e) => void patch({ assignee_id: e.target.value || null })}>
                    <option value="">{t('Atanmadı')}</option>
                    {members.map((m) => (
                      <option key={m.user_id} value={m.user_id}>
                        {m.display_name}
                      </option>
                    ))}
                  </select>
                  {item.assignee_id && <AssigneeResource m={members.find((x) => x.user_id === item.assignee_id)} />}
                </dd>
                <dt>{t('Öncelik')}</dt>
                <dd>
                  <select aria-label={t('Öncelik')} value={item.priority} disabled={!canWrite} onChange={(e) => void patch({ priority: Number(e.target.value) })}>
                    {[1, 2, 3, 4, 5].map((p) => (
                      <option key={p} value={p}>
                        {p} {p === 1 ? t('(en yüksek)') : p === 5 ? t('(en düşük)') : ''}
                      </option>
                    ))}
                  </select>
                </dd>
                <dt>{t('Son tarih')}</dt>
                <dd>
                  <input type="date" aria-label={t('Son tarih')} defaultValue={item.deadline ?? ''} key={`d-${item.updated_at}`} disabled={!canWrite} onBlur={(e) => e.target.value !== (item.deadline ?? '') && void patch({ deadline: e.target.value || null })} />
                </dd>
                <dt>{t('Plan')}</dt>
                <dd className="muted">
                  {item.start_date ?? '—'} – {item.finish_date ?? '—'}
                  {item.duration_days !== null && t(' · {duration_days} gün', { duration_days: item.duration_days })}
                </dd>
                <dt>{t('Kısıt')}</dt>
                <dd>
                  <ConstraintField key={item.updated_at} item={item} disabled={!canWrite} onSave={(b) => void patch(b)} />
                </dd>
                {(
                  [
                    ['estimate_hours', t('Tahmin (sa)'), item.estimate_hours],
                    ['remaining_hours', t('Kalan (sa)'), item.remaining_hours],
                    ['story_points', t('Story point'), item.story_points],
                    ['percent_complete', t('Tamamlanma %'), item.percent_complete],
                  ] as const
                ).map(([f, label, v]) => (
                  <NumField key={f} label={label} value={v} stamp={item.updated_at} disabled={!canWrite} onSave={(s) => void patch({ [f]: num(s) })} />
                ))}
              </dl>
              <Links item={item} projectKey={projectKey} canWrite={canWrite} onChanged={onChanged} />
              <h4>{t('Açıklama')}</h4>
              <textarea className="wp-desc" aria-label={t('Açıklama')} rows={5} defaultValue={item.description ?? ''} key={`x-${item.updated_at}`} disabled={!canWrite} placeholder={canWrite ? t('Açıklama ekleyin…') : ''} onBlur={(e) => e.target.value !== (item.description ?? '') && void patch({ description: e.target.value || null })} />
              <Checklist itemRef={itemRef} canWrite={canWrite} />
              <Files itemRef={itemRef} canWrite={canWrite} />
            </>
          )}
          {tab === 'comments' && <Comments itemRef={itemRef} members={members} />}
          {tab === 'activity' && <History itemRef={itemRef} />}
        </>
      )}
    </aside>
  )
}

// ConstraintField edits the scheduling constraint: the type, and the date
// for every type but ASAP/ALAP. A dated type waits for its date.
function ConstraintField({ item, disabled, onSave }: { item: WorkItemDetail; disabled: boolean; onSave: (b: Record<string, unknown>) => void }) {
  const [typ, setTyp] = useState<ConstraintType>(item.constraint_type)
  const dated = typ !== 'asap' && typ !== 'alap'
  return (
    <span className="wp-constraint">
      <select aria-label={t('Kısıt')} value={typ} disabled={disabled} onChange={(e) => {
        const v = e.target.value as ConstraintType
        setTyp(v)
        if (v === 'asap' || v === 'alap') onSave({ constraint_type: v, constraint_date: null })
        else if (item.constraint_date) onSave({ constraint_type: v, constraint_date: item.constraint_date })
      }}>
        {CONSTRAINT_TYPES.map((c) => (
          <option key={c} value={c}>
            {CONSTRAINT_LABEL[c]}
          </option>
        ))}
      </select>
      {dated && (
        <input type="date" aria-label={t('Kısıt tarihi')} defaultValue={item.constraint_date ?? ''} key={`c-${item.updated_at}-${typ}`} disabled={disabled} required onBlur={(e) => e.target.value && (e.target.value !== item.constraint_date || typ !== item.constraint_type) && onSave({ constraint_type: typ, constraint_date: e.target.value })} />
      )}
    </span>
  )
}

// Links lists the item's predecessors and successors (FR-207): type and lag
// are edited in place, new links pick an item of the project by key or title.
function Links({ item, projectKey, canWrite, onChanged }: { item: WorkItemDetail; projectKey: string; canWrite: boolean; onChanged: () => void }) {
  const [deps, setDeps] = useState<Dependency[] | null>(null)
  const [items, setItems] = useState<WorkItem[]>([])
  const [error, setError] = useState<string | null>(null)
  const [adding, setAdding] = useState<{ side: 'pred' | 'succ'; ref: string; type: Dependency['type']; lag: string } | null>(null)
  const load = useCallback(() => {
    api<{ items: Dependency[] }>('GET', `/projects/${projectKey}/dependencies`)
      .then((r) => setDeps(r.items.filter((d) => d.predecessor_id === item.id || d.successor_id === item.id)))
      .catch((e: Error) => setError(e.message))
  }, [projectKey, item.id])
  useEffect(load, [load])
  useEffect(() => {
    if (!adding || items.length) return
    api<{ items: WorkItem[] }>('GET', `/projects/${projectKey}/work-items`)
      .then((r) => setItems(r.items))
      .catch(() => setItems([]))
  }, [adding, items.length, projectKey])
  const title = new Map(items.map((w) => [w.id, w.title]))

  async function run(fn: () => Promise<unknown>) {
    setError(null)
    try {
      await fn()
      load()
      onChanged()
      return true
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
      return false
    }
  }
  async function add(e: FormEvent) {
    e.preventDefault()
    if (!adding) return
    const ref = adding.ref.split(' ')[0].trim().toUpperCase()
    const body = { predecessor: adding.side === 'pred' ? ref : item.id, successor: adding.side === 'pred' ? item.id : ref, type: adding.type, lag_days: Number(adding.lag) || 0 }
    if (await run(() => api('POST', `/projects/${projectKey}/dependencies`, body))) setAdding(null)
  }

  const side = (kind: 'pred' | 'succ') => {
    const rows = (deps ?? []).filter((d) => (kind === 'pred' ? d.successor_id === item.id : d.predecessor_id === item.id))
    return (
      <div className="wp-links">
        <h5>{kind === 'pred' ? t('Öncüller') : t('Ardıllar')}</h5>
        {rows.length === 0 && <p className="muted small">{t('Yok')}</p>}
        {rows.map((d) => {
          const other = kind === 'pred' ? { id: d.predecessor_id, key: d.predecessor_key, project: d.predecessor_project } : { id: d.successor_id, key: d.successor_key, project: d.successor_project }
          return (
            <div key={d.id} className="wp-link">
              <span className="bl-key" title={title.get(other.id) ?? ''}>
                {other.key}
                {d.external && <span className="muted"> · {other.project}</span>}
              </span>
              <select aria-label={t('Bağlantı türü')} value={d.type} disabled={!canWrite || d.external} onChange={(e) => void run(() => api('PATCH', `/dependencies/${d.id}`, { type: e.target.value }))}>
                {(['FS', 'SS', 'FF', 'SF'] as const).map((x) => (
                  <option key={x} value={x}>
                    {DEP_LABEL[x]}
                  </option>
                ))}
              </select>
              <input type="number" step="1" size={4} aria-label={t('Gecikme (iş günü)')} title={t('Gecikme (iş günü); eksi değer öne çeker')} defaultValue={d.lag_days} key={`${d.id}-${d.lag_days}`} disabled={!canWrite} onBlur={(e) => Number(e.target.value) !== d.lag_days && void run(() => api('PATCH', `/dependencies/${d.id}`, { lag_days: Number(e.target.value) || 0 }))} />
              {canWrite && (
                <button className="link" aria-label={t('Bağlantıyı sil')} onClick={() => void run(() => api('DELETE', `/dependencies/${d.id}`))}>
                  ✕
                </button>
              )}
            </div>
          )
        })}
        {canWrite && adding?.side !== kind && (
          <button className="link" onClick={() => setAdding({ side: kind, ref: '', type: 'FS', lag: '0' })}>
            {kind === 'pred' ? t('+ Öncül ekle') : t('+ Ardıl ekle')}
          </button>
        )}
        {adding?.side === kind && (
          <form className="wp-link" onSubmit={(e) => void add(e)}>
            <input list={`wp-items-${kind}`} aria-label={t('İş')} placeholder={t('Anahtar veya başlık')} value={adding.ref} autoFocus required onChange={(e) => setAdding({ ...adding, ref: e.target.value })} />
            <datalist id={`wp-items-${kind}`}>
              {items
                .filter((w) => w.id !== item.id)
                .map((w) => (
                  <option key={w.id} value={`${w.key} ${w.title}`} />
                ))}
            </datalist>
            <select aria-label={t('Bağlantı türü')} value={adding.type} onChange={(e) => setAdding({ ...adding, type: e.target.value as Dependency['type'] })}>
              {(['FS', 'SS', 'FF', 'SF'] as const).map((x) => (
                <option key={x} value={x}>
                  {DEP_LABEL[x]}
                </option>
              ))}
            </select>
            <input type="number" step="1" size={4} aria-label={t('Gecikme (iş günü)')} value={adding.lag} onChange={(e) => setAdding({ ...adding, lag: e.target.value })} />
            <button type="submit">{t('Ekle')}</button>
            <button type="button" className="link" onClick={() => setAdding(null)}>
              {t('Vazgeç')}
            </button>
          </form>
        )}
      </div>
    )
  }

  return (
    <section className="wp-deps">
      <h4>{t('Bağımlılıklar')}</h4>
      {error && <p className="error" role="alert">{error}</p>}
      {deps === null ? (
        <p className="muted">{t('Yükleniyor…')}</p>
      ) : (
        <>
          {side('pred')}
          {side('succ')}
        </>
      )}
    </section>
  )
}

function NumField({ label, value, stamp, disabled, onSave }: { label: string; value: number | null; stamp: string; disabled: boolean; onSave: (v: string) => void }) {
  return (
    <>
      <dt>{label}</dt>
      <dd>
        <input type="number" min="0" step="0.5" size={6} aria-label={label} defaultValue={value ?? ''} key={stamp} disabled={disabled} onBlur={(e) => e.target.value !== String(value ?? '') && onSave(e.target.value)} />
      </dd>
    </>
  )
}

function Checklist({ itemRef, canWrite }: { itemRef: string; canWrite: boolean }) {
  const [items, setItems] = useState<ChecklistItem[]>([])
  const [text, setText] = useState({ acceptance: '', check: '' })
  const load = useCallback(() => {
    api<{ items: ChecklistItem[] }>('GET', `/work-items/${itemRef}/checklist`)
      .then((r) => setItems(r.items))
      .catch(() => setItems([]))
  }, [itemRef])
  useEffect(load, [load])

  async function add(e: FormEvent, kind: 'acceptance' | 'check') {
    e.preventDefault()
    await api('POST', `/work-items/${itemRef}/checklist`, { kind, text: text[kind] })
    setText({ ...text, [kind]: '' })
    load()
  }

  return (
    <>
      {(['acceptance', 'check'] as const).map((kind) => {
        const list = items.filter((i) => i.kind === kind)
        const done = list.filter((i) => i.done).length
        return (
          <section key={kind}>
            <h4>
              {kind === 'acceptance' ? t('Kabul kriterleri') : t('Kontrol listesi')}
              {list.length > 0 && (
                <span className="muted">
                  {' '}
                  {done}/{list.length}
                </span>
              )}
            </h4>
            <ul className="wp-check">
              {list.map((i) => (
                <li key={i.id}>
                  <label>
                    <input type="checkbox" checked={i.done} disabled={!canWrite} onChange={() => void api('PATCH', `/checklist/${i.id}`, { done: !i.done }).then(load)} /> <span className={i.done ? 'done' : ''}>{i.text}</span>
                  </label>
                  {canWrite && (
                    <button className="link" aria-label={t('Sil')} onClick={() => void api('DELETE', `/checklist/${i.id}`).then(load)}>
                      ✕
                    </button>
                  )}
                </li>
              ))}
            </ul>
            {canWrite && (
              <form className="inline-form" onSubmit={(e) => void add(e, kind)}>
                <input aria-label={kind === 'acceptance' ? t('Yeni kabul kriteri') : t('Yeni kontrol maddesi')} placeholder={kind === 'acceptance' ? t('Yeni kabul kriteri') : t('Yeni madde')} value={text[kind]} onChange={(e) => setText({ ...text, [kind]: e.target.value })} required />
                <button>{t('Ekle')}</button>
              </form>
            )}
          </section>
        )
      })}
    </>
  )
}

function Files({ itemRef, canWrite }: { itemRef: string; canWrite: boolean }) {
  const [files, setFiles] = useState<Attachment[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const input = useRef<HTMLInputElement>(null)
  const load = useCallback(() => {
    api<{ items: Attachment[] }>('GET', `/work-items/${itemRef}/attachments`)
      .then((r) => setFiles(r.items))
      .catch(() => setFiles([]))
  }, [itemRef])
  useEffect(load, [load])

  async function onPick(e: ChangeEvent<HTMLInputElement>) {
    const picked = Array.from(e.target.files ?? [])
    setError(null)
    setBusy(true)
    try {
      for (const f of picked) {
        if (f.size > 10 << 20) throw new Error(t('{name}: dosya en fazla 10 MB olabilir', { name: f.name }))
        await upload(`/work-items/${itemRef}/attachments`, f)
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
      if (input.current) input.current.value = ''
      load()
    }
  }

  return (
    <section>
      <h4>{t('Dosyalar')}</h4>
      <ul className="wp-files">
        {files.map((f) => (
          <li key={f.id}>
            <a href={`/api/v1/attachments/${f.id}`} target="_blank" rel="noopener noreferrer">
              {f.file_name}
            </a>{' '}
            <span className="muted">
              {kb(f.size_bytes)} · {f.uploader ?? ''} · {when(f.created_at)}
            </span>
            {canWrite && (
              <button className="link" aria-label={t('{file_name} sil', { file_name: f.file_name })} onClick={() => void api('DELETE', `/attachments/${f.id}`).then(load)}>
                ✕
              </button>
            )}
          </li>
        ))}
      </ul>
      {error && <p className="error">{error}</p>}
      {canWrite && <input ref={input} type="file" multiple aria-label={t('Dosya ekle')} disabled={busy} onChange={(e) => void onPick(e)} />}
    </section>
  )
}

function Comments({ itemRef, members }: { itemRef: string; members: ProjectMember[] }) {
  const [list, setList] = useState<Comment[]>([])
  const [me, setMe] = useState<string>('')
  const [body, setBody] = useState('')
  const [editing, setEditing] = useState<{ id: string; body: string } | null>(null)
  const [error, setError] = useState<string | null>(null)
  const load = useCallback(() => {
    api<{ items: Comment[] }>('GET', `/work-items/${itemRef}/comments`)
      .then((r) => setList(r.items))
      .catch((e: Error) => setError(e.message))
  }, [itemRef])
  useEffect(load, [load])
  useEffect(() => {
    api<Me>('GET', '/auth/me')
      .then((m) => setMe(m.user.id))
      .catch(() => setMe(''))
  }, [])

  // Mentions are the members whose "@Name" appears in the text.
  const mentionsIn = (text: string) => members.filter((m) => text.includes(`@${m.display_name}`)).map((m) => m.user_id)
  const query = /@([^\s@]*)$/.exec(body)?.[1]
  const suggestions = query === undefined ? [] : members.filter((m) => m.display_name.toLocaleLowerCase(locale).startsWith(query.toLocaleLowerCase(locale))).slice(0, 6)

  async function send(e: FormEvent) {
    e.preventDefault()
    setError(null)
    try {
      await api('POST', `/work-items/${itemRef}/comments`, { body, mentions: mentionsIn(body) })
      setBody('')
      load()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }

  return (
    <section>
      {list.length === 0 && <p className="muted">{t('Henüz yorum yok.')}</p>}
      <ul className="wp-comments">
        {list.map((c) => (
          <li key={c.id}>
            <div className="muted">
              <strong>{c.author}</strong> · {when(c.created_at)}
              {c.edited_at && t(' · düzenlendi')}
              {c.author_id === me && !editing && (
                <>
                  {' '}
                  <button className="link" onClick={() => setEditing({ id: c.id, body: c.body })}>
                    {t('Düzenle')}
                  </button>{' '}
                  <button className="link" onClick={() => void api('DELETE', `/comments/${c.id}`).then(load)}>
                    {t('Sil')}
                  </button>
                </>
              )}
            </div>
            {editing?.id === c.id ? (
              <form
                onSubmit={(e) => {
                  e.preventDefault()
                  void api('PATCH', `/comments/${c.id}`, { body: editing.body, mentions: mentionsIn(editing.body) }).then(() => {
                    setEditing(null)
                    load()
                  })
                }}
              >
                <textarea rows={3} value={editing.body} onChange={(e) => setEditing({ ...editing, body: e.target.value })} />
                <button className="primary">{t('Kaydet')}</button> <button type="button" onClick={() => setEditing(null)}>{t('Vazgeç')}</button>
              </form>
            ) : (
              <p className="wp-body">{highlight(c.body, members)}</p>
            )}
          </li>
        ))}
      </ul>
      {error && <p className="error">{error}</p>}
      <form onSubmit={(e) => void send(e)} className="wp-new-comment">
        <textarea aria-label={t('Yorum')} rows={3} placeholder={t('Yorum yazın; birini anmak için @ yazın')} value={body} onChange={(e) => setBody(e.target.value)} required />
        {suggestions.length > 0 && (
          <div className="wp-suggest">
            {suggestions.map((m) => (
              <button type="button" key={m.user_id} onClick={() => setBody(body.replace(/@([^\s@]*)$/, `@${m.display_name} `))}>
                @{m.display_name}
              </button>
            ))}
          </div>
        )}
        <button className="primary">{t('Gönder')}</button>
      </form>
    </section>
  )
}

// highlight marks @mentions of known members in a comment.
function highlight(text: string, members: ProjectMember[]) {
  const names = members.map((m) => m.display_name).sort((a, b) => b.length - a.length)
  if (names.length === 0) return text
  const esc = names.map((n) => n.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
  const parts = text.split(new RegExp(`(@(?:${esc.join('|')}))`, 'g'))
  return parts.map((p, i) => (i % 2 ? <mark key={i}>{p}</mark> : p))
}

function History({ itemRef }: { itemRef: string }) {
  const [items, setItems] = useState<Activity[] | null>(null)
  useEffect(() => {
    api<{ items: Activity[] }>('GET', `/work-items/${itemRef}/activity`)
      .then((r) => setItems(r.items))
      .catch(() => setItems([]))
  }, [itemRef])
  if (!items) return <p className="muted">{t('Yükleniyor…')}</p>
  return (
    <ul className="wp-history">
      {items.map((a, i) => (
        <li key={i}>
          <div className="muted">
            <strong>{a.actor ?? 'sistem'}</strong> · {when(a.at)}
          </div>
          {a.entity === 'work_item' && a.changes ? (
            <ul>
              {a.changes.map((c) => (
                <li key={c.field}>
                  {FIELD_LABEL[c.field] ?? c.field}: <s>{show(c.from)}</s> → {show(c.to)}
                </li>
              ))}
            </ul>
          ) : (
            <div>
              {ENTITY_LABEL[a.entity] ?? a.entity} {ACTION_LABEL[a.action] ?? a.action}
              {a.summary && <span className="muted"> {summaryText(a.entity, a.summary)}</span>}
            </div>
          )}
        </li>
      ))}
    </ul>
  )
}

function summaryText(entity: string, s: Record<string, unknown>): string {
  const pick = (k: string) => (typeof s[k] === 'string' || typeof s[k] === 'number' ? String(s[k]) : '')
  switch (entity) {
    case 'comment':
      return `"${pick('body').slice(0, 80)}"`
    case 'attachment':
      return pick('file_name')
    case 'checklist_item':
      return `${pick('text')}${s.done ? ' ✓' : ''}`
    case 'assignment':
      return t('{pick} {pick2} sa', { pick: pick('resource'), pick2: pick('planned_hours') })
    case 'time_entry':
      return t('{pick} {pick2} sa', { pick: pick('date'), pick2: pick('hours') })
    default:
      return ''
  }
}

// AssigneeResource says which resource (and rate role) the assignee is, so
// cost assignments can use the same person (pilot feedback).
function AssigneeResource({ m }: { m: ProjectMember | undefined }) {
  if (!m) return null
  return (
    <span className="small muted wp-resource">
      {m.resource_id ? t('Kaynak: {name}{role}', { name: m.resource_name, role: m.resource_role ? ` · ${m.resource_role}` : '' }) : t('Kaynak tanımlı değil (Kaynaklar ekranından bağlanır)')}
    </span>
  )
}
