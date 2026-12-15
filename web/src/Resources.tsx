import { useCallback, useEffect, useState, type FormEvent } from 'react'
import NumberInput from './NumberInput'
import { api, ApiError, money, type Me, type RateCard, type Resource } from './api'
import { t, num } from './i18n'

// Resources and rate cards (FR-601). Everyone sees the resource list;
// admins and the PMO add resources and manage their cost rates.
export default function Resources({ me }: { me: Me }) {
  const canManage = me.user.role === 'admin' || me.user.role === 'pmo'
  const [resources, setResources] = useState<Resource[] | null>(null)
  const [rates, setRates] = useState<RateCard[]>([])
  const [form, setForm] = useState({ display_name: '', role_name: '', department: '' })
  const [rate, setRate] = useState({ target: '', cost_rate: '', currency: me.tenant.base_currency || 'TRY', valid_from: '', valid_to: '' })
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)

  const load = useCallback(() => {
    api<{ items: Resource[] }>('GET', '/resources')
      .then((r) => setResources(r.items))
      .catch((e: unknown) => setMsg({ ok: false, text: e instanceof Error ? e.message : String(e) }))
    if (canManage)
      api<{ items: RateCard[] }>('GET', '/rate-cards')
        .then((r) => setRates(r.items))
        .catch(() => setRates([]))
  }, [canManage])
  useEffect(load, [load])

  const explain = (err: unknown) => {
    if (err instanceof ApiError && err.code === 'rate_period_overlap') return t('Bu kaynak veya rol için bu dönemle çakışan bir oran var.')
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
    const body = { display_name: form.display_name, role_name: form.role_name || undefined, department: form.department || undefined }
    if (await run(() => api('POST', '/resources', body), t('{display_name} eklendi.', { display_name: form.display_name }))) setForm({ display_name: '', role_name: '', department: '' })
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
  const nameOf = (rc: RateCard) => (rc.resource_id ? (resources ?? []).find((r) => r.id === rc.resource_id)?.display_name ?? rc.resource_id : t('Rol: {role_name}', { role_name: rc.role_name }))

  return (
    <section className="page">
      {canManage && (
        <form className="inline-form" onSubmit={addResource}>
          <input aria-label={t('Ad')} placeholder={t('Ad (kişi veya genel rol)')} value={form.display_name} onChange={(e) => setForm({ ...form, display_name: e.target.value })} required />
          <input aria-label={t('Rol')} placeholder={t('Rol (ör. Developer)')} value={form.role_name} onChange={(e) => setForm({ ...form, role_name: e.target.value })} />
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
              <th>{t('Rol')}</th>
              <th>{t('Departman')}</th>
              <th>{t('Günlük kapasite (sa)')}</th>
            </tr>
          </thead>
          <tbody>
            {resources.map((r) => (
              <tr key={r.id}>
                <td>{r.display_name}</td>
                <td>{r.role_name ?? ''}</td>
                <td>{r.department ?? ''}</td>
                <td className="num">{num(r.daily_capacity_hours)}</td>
              </tr>
            ))}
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
