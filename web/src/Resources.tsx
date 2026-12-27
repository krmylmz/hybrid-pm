import { Fragment, useCallback, useEffect, useState, type FormEvent } from 'react'
import NumberInput from './NumberInput'
import { can, api, ApiError, money, type Me, type RateCard, type Resource, type User } from './api'
import { t, num } from './i18n'
import { UserDocuments } from './TravelDocuments'

// Resources and rate cards (FR-601). Everyone sees the resource list;
// admins and the PMO add resources, link them to users (a person's resource
// carries their cost rate and capacity) and manage cost rates.
export default function Resources({ me }: { me: Me }) {
  const canManage = can(me, 'resources.manage')
  const [resources, setResources] = useState<Resource[] | null>(null)
  const [rates, setRates] = useState<RateCard[]>([])
  const [form, setForm] = useState({ user_id: '', display_name: '', role_name: '', department: '' })
  const canDocs = can(me, 'travel.documents')
  const [docsOf, setDocsOf] = useState<string | null>(null)
  const [users, setUsers] = useState<User[]>([])
  const [editing, setEditing] = useState<string | null>(null)
  const [rate, setRate] = useState({ target: '', cost_rate: '', currency: me.tenant.base_currency || 'TRY', valid_from: '', valid_to: '' })
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)

  const load = useCallback(() => {
    api<{ items: Resource[] }>('GET', '/resources')
      .then((r) => setResources(r.items))
      .catch((e: unknown) => setMsg({ ok: false, text: e instanceof Error ? e.message : String(e) }))
    if (canManage)
      api<{ items: User[] }>('GET', '/users')
        .then((r) => setUsers(r.items))
        .catch(() => setUsers([]))
    if (canManage)
      api<{ items: RateCard[] }>('GET', '/rate-cards')
        .then((r) => setRates(r.items))
        .catch(() => setRates([]))
  }, [canManage])
  useEffect(load, [load])

  const explain = (err: unknown) => {
    if (err instanceof ApiError && err.code === 'rate_period_overlap') return t('Bu kaynak veya rol için bu dönemle çakışan bir oran var.')
    if (err instanceof ApiError && err.code === 'resource_user_taken') return t('Bu kullanıcı başka bir kaynağa bağlı. Önce oradaki bağlantıyı kaldırın.')
    if (err instanceof ApiError && err.field) return `${err.field}: ${err.message}`
    return err instanceof Error ? err.message : String(err)
  }

  async function run(fn: () => Promise<unknown>, ok: string) {
    setMsg(null)
    try {
      await fn()
      setMsg({ ok: true, text: ok })
      load()
      return true
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
      return false
    }
  }

  async function addResource(e: FormEvent) {
    e.preventDefault()
    const body = { user_id: form.user_id || undefined, display_name: form.display_name, role_name: form.role_name || undefined, department: form.department || undefined }
    if (await run(() => api('POST', '/resources', body), t('{display_name} eklendi.', { display_name: form.display_name }))) setForm({ user_id: '', display_name: '', role_name: '', department: '' })
  }

  async function addRate(e: FormEvent) {
    e.preventDefault()
    // target is "r:<resource id>" or "role:<role name>".
    const [kind, ...rest] = rate.target.split(':')
    const value = rest.join(':')
    const body = {
      resource_id: kind === 'r' ? value : undefined,
      role_name: kind === 'role' ? value : undefined,
      cost_rate: Number(rate.cost_rate),
      currency: rate.currency.toUpperCase(),
      valid_from: rate.valid_from,
      valid_to: rate.valid_to || undefined,
    }
    if (await run(() => api('POST', '/rate-cards', body), t('Oran eklendi.'))) setRate({ ...rate, cost_rate: '', valid_from: '', valid_to: '' })
  }

  const roles = [...new Set((resources ?? []).map((r) => r.role_name).filter((r): r is string => !!r))].sort()
  const linked = new Set((resources ?? []).map((r) => r.user_id).filter(Boolean))
  const freeUsers = users.filter((u) => !linked.has(u.id))
  const nameOf = (rc: RateCard) => (rc.resource_id ? (resources ?? []).find((r) => r.id === rc.resource_id)?.display_name ?? rc.resource_id : t('Rol: {role_name}', { role_name: rc.role_name }))

  return (
    <section className="page">
      {canManage && (
        <form className="inline-form" onSubmit={addResource}>
          <select
            aria-label={t('Kullanıcı')}
            value={form.user_id}
            onChange={(e) => {
              const u = users.find((x) => x.id === e.target.value)
              setForm({ ...form, user_id: e.target.value, display_name: u && !form.display_name ? u.display_name : form.display_name })
            }}
          >
            <option value="">{t('Kullanıcı yok (genel kaynak)')}</option>
            {freeUsers.map((u) => (
              <option key={u.id} value={u.id}>
                {u.display_name} ({u.email})
              </option>
            ))}
          </select>
          <input aria-label={t('Ad')} placeholder={t('Ad (kişi veya genel rol)')} value={form.display_name} onChange={(e) => setForm({ ...form, display_name: e.target.value })} required />
          <input aria-label={t('Rol')} list="role-list" placeholder={t('Rol (ör. Developer)')} value={form.role_name} onChange={(e) => setForm({ ...form, role_name: e.target.value })} />
          <datalist id="role-list">
            {roles.map((r) => (
              <option key={r} value={r} />
            ))}
          </datalist>
          <input aria-label={t('Departman')} placeholder={t('Departman')} value={form.department} onChange={(e) => setForm({ ...form, department: e.target.value })} />
          <button className="primary">{t('Kaynak ekle')}</button>
        </form>
      )}
      {msg && (
        <p className={msg.ok ? 'muted' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      {resources === null ? (
        <p className="muted">{t('Yükleniyor…')}</p>
      ) : resources.length === 0 ? (
        <p className="muted">{t('Henüz kaynak yok.')}</p>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>{t('Ad')}</th>
              <th>{t('Kullanıcı')}</th>
              <th>{t('Rol (maliyet oranı)')}</th>
              <th>{t('Departman')}</th>
              <th className="num">{t('Günlük kapasite (sa)')}</th>
              {(canManage || canDocs) && <th />}
            </tr>
          </thead>
          <tbody>
            {resources.map((r) =>
              editing === r.id ? (
                <EditRow
                  key={r.id}
                  r={r}
                  users={users.filter((u) => u.id === r.user_id || !linked.has(u.id))}
                  onCancel={() => setEditing(null)}
                  onSave={async (body) => {
                    if (await run(() => api('PATCH', `/resources/${r.id}`, body), t('{display_name} güncellendi.', { display_name: r.display_name }))) setEditing(null)
                  }}
                />
              ) : (
                <Fragment key={r.id}>
                <tr>
                  <td>{r.display_name}</td>
                  <td>{r.user_id ? `${r.user_name ?? ''}${r.user_email ? ` (${r.user_email})` : ''}` : <span className="muted">{t('genel kaynak')}</span>}</td>
                  <td>{r.role_name ?? ''}</td>
                  <td>{r.department ?? ''}</td>
                  <td className="num">{num(r.daily_capacity_hours)}</td>
                  {(canManage || canDocs) && (
                    <td className="trip-actions">
                      {canDocs && r.user_id && (
                        <button className="link" aria-expanded={docsOf === r.id} onClick={() => setDocsOf(docsOf === r.id ? null : r.id)}>
                          {t('Seyahat belgeleri')}
                        </button>
                      )}
                      {canManage && (
                        <button className="link" onClick={() => setEditing(r.id)}>
                          {t('Düzenle')}
                        </button>
                      )}
                    </td>
                  )}
                </tr>
                {docsOf === r.id && r.user_id && (
                  <tr className="trip-detail">
                    <td colSpan={6}>
                      <UserDocuments userId={r.user_id} />
                    </td>
                  </tr>
                )}
                </Fragment>
              ),
            )}
          </tbody>
        </table>
      )}

      {canManage && (
        <>
          <h3>{t('Maliyet oranları')}</h3>
          <p className="muted">{t('Kaynağın kendi oranı yoksa rolünün oranı kullanılır. Dönemler çakışamaz; açık uçlu bir oranı kapatmak için silip bitiş tarihiyle yeniden ekleyin.')}</p>
          <form className="inline-form" onSubmit={addRate}>
            <select aria-label={t('Kaynak veya rol')} value={rate.target} onChange={(e) => setRate({ ...rate, target: e.target.value })} required>
              <option value="">{t('Kaynak veya rol…')}</option>
              {(resources ?? []).map((r) => (
                <option key={r.id} value={`r:${r.id}`}>
                  {r.display_name}
                </option>
              ))}
              {roles.map((r) => (
                <option key={r} value={`role:${r}`}>
                  {t('Rol:')}{' '}{r}
                </option>
              ))}
            </select>
            <NumberInput aria-label={t('Saatlik maliyet')} placeholder={t('Saatlik maliyet')} size={12} value={rate.cost_rate} onChange={(v) => setRate({ ...rate, cost_rate: v })} required />
            <input aria-label={t('Para birimi')} value={rate.currency} maxLength={3} size={4} onChange={(e) => setRate({ ...rate, currency: e.target.value })} required />
            <input aria-label={t('Başlangıç')} type="date" value={rate.valid_from} onChange={(e) => setRate({ ...rate, valid_from: e.target.value })} required />
            <input aria-label={t('Bitiş')} type="date" value={rate.valid_to} onChange={(e) => setRate({ ...rate, valid_to: e.target.value })} />
            <button className="primary">{t('Oran ekle')}</button>
          </form>
          <table className="grid">
            <thead>
              <tr>
                <th>{t('Kaynak / rol')}</th>
                <th>{t('Saatlik maliyet')}</th>
                <th>{t('Geçerlilik')}</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {rates.map((rc) => (
                <tr key={rc.id}>
                  <td>{nameOf(rc)}</td>
                  <td>{money(rc.cost_rate, rc.currency)}</td>
                  <td>
                    {rc.valid_from} – {rc.valid_to ?? '…'}
                  </td>
                  <td>
                    <button className="link" onClick={() => void run(() => api('DELETE', `/rate-cards/${rc.id}`), t('Oran silindi.'))}>
                      {t('Sil')}
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}
    </section>
  )
}

// EditRow edits one resource in place: its user, name, role, department and capacity.
function EditRow({ r, users, onSave, onCancel }: { r: Resource; users: User[]; onSave: (body: Record<string, unknown>) => Promise<void>; onCancel: () => void }) {
  const [f, setF] = useState({ user_id: r.user_id ?? '', display_name: r.display_name, role_name: r.role_name ?? '', department: r.department ?? '', cap: String(r.daily_capacity_hours) })
  function save(e: FormEvent) {
    e.preventDefault()
    const body: Record<string, unknown> = {}
    if (f.user_id !== (r.user_id ?? '')) body.user_id = f.user_id || null
    if (f.display_name !== r.display_name) body.display_name = f.display_name
    if (f.role_name !== (r.role_name ?? '')) body.role_name = f.role_name || null
    if (f.department !== (r.department ?? '')) body.department = f.department || null
    if (f.cap !== String(r.daily_capacity_hours)) body.daily_capacity_hours = Number(f.cap)
    if (Object.keys(body).length === 0) return onCancel()
    void onSave(body)
  }
  return (
    <tr>
      <td>
        <input aria-label={t('Ad')} value={f.display_name} onChange={(e) => setF({ ...f, display_name: e.target.value })} required form={`res-${r.id}`} />
      </td>
      <td>
        <select aria-label={t('Kullanıcı')} value={f.user_id} onChange={(e) => setF({ ...f, user_id: e.target.value })} form={`res-${r.id}`}>
          <option value="">{t('Kullanıcı yok (genel kaynak)')}</option>
          {users.map((u) => (
            <option key={u.id} value={u.id}>
              {u.display_name} ({u.email})
            </option>
          ))}
        </select>
      </td>
      <td>
        <input aria-label={t('Rol')} list="role-list" value={f.role_name} size={14} onChange={(e) => setF({ ...f, role_name: e.target.value })} form={`res-${r.id}`} />
      </td>
      <td>
        <input aria-label={t('Departman')} value={f.department} size={12} onChange={(e) => setF({ ...f, department: e.target.value })} form={`res-${r.id}`} />
      </td>
      <td className="num">
        <NumberInput aria-label={t('Günlük kapasite (sa)')} value={f.cap} size={5} onChange={(v) => setF({ ...f, cap: v })} form={`res-${r.id}`} />
      </td>
      <td>
        <form id={`res-${r.id}`} onSubmit={save} className="inline-form">
          <button className="primary">{t('Kaydet')}</button>
          <button type="button" className="link" onClick={onCancel}>
            {t('Vazgeç')}
          </button>
        </form>
      </td>
    </tr>
  )
}
