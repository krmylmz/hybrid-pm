import { useCallback, useEffect, useState, type FormEvent } from 'react'
import NumberInput from './NumberInput'
import { api, money, type CostItem, type ProjectCosts, type Resource } from './api'
import { t, num } from './i18n'
import ExportButton from './ExportButton'
import { sheet } from './xlsx'

// Planned cost per work item (FR-603): assignments (planned hours per
// resource) x the cost rate valid on the item's planned start, rolled up
// to summaries. Members with write access plan resources on items.
export default function Costs({ projectKey, canWrite }: { projectKey: string; canWrite: boolean }) {
  const [costs, setCosts] = useState<ProjectCosts | null>(null)
  const [resources, setResources] = useState<Resource[]>([])
  const [selected, setSelected] = useState<string | null>(null)
  const [form, setForm] = useState({ resource_id: '', hours: '' })
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(() => {
    api<ProjectCosts>('GET', `/projects/${projectKey}/costs`)
      .then(setCosts)
      .catch((e: Error) => setError(e.message))
  }, [projectKey])
  useEffect(load, [load])
  useEffect(() => {
    api<{ items: Resource[] }>('GET', '/resources')
      .then((r) => setResources(r.items))
      .catch(() => setResources([]))
  }, [])

  async function run(fn: () => Promise<unknown>) {
    setError(null)
    try {
      await fn()
      load()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }

  async function assign(e: FormEvent, item: CostItem) {
    e.preventDefault()
    await run(() => api('PUT', `/work-items/${item.id}/assignments/${form.resource_id}`, { planned_hours: Number(form.hours) }))
    setForm({ resource_id: '', hours: '' })
  }

  if (!costs) return error ? <p className="error" role="alert">{error}</p> : <p className="muted">{t('Yükleniyor…')}</p>
  const cur = costs.currency
  const item = costs.items.find((i) => i.id === selected) ?? null

  const exportSheets = () => [
    sheet(t('Maliyet'), [
      { label: t('WBS'), width: 10, value: (c) => c.wbs },
      { label: t('Anahtar'), width: 12, value: (c) => c.key },
      { label: t('Başlık'), width: 48, value: (c) => c.title },
      { label: t('Oran tarihi'), kind: 'date', value: (c) => c.rate_date },
      { label: t('Planlanan (sa)'), kind: 'num', value: (c) => c.planned_hours },
      { label: t('Planlanan maliyet ({cur})', { cur }), kind: 'money', width: 24, value: (c) => (c.planned_hours ? c.planned_cost : null) },
      { label: t('Uyarı'), width: 40, value: (c) => c.warnings?.join('; ') },
    ], costs.items),
    sheet(t('Atamalar'), [
      { label: t('Anahtar'), width: 12, value: (x) => x.item.key },
      { label: t('Başlık'), width: 48, value: (x) => x.item.title },
      { label: t('Kaynak'), width: 26, value: (x) => x.a.resource },
      { label: t('Saat'), kind: 'num', value: (x) => x.a.planned_hours },
      { label: t('Oran'), kind: 'money', value: (x) => x.a.rate },
      { label: t('Oran para birimi'), value: (x) => x.a.rate_currency },
      { label: t('Maliyet ({cur})', { cur }), kind: 'money', value: (x) => x.a.cost },
    ], costs.items.flatMap((i) => i.assignments.map((a) => ({ item: i, a })))),
  ]

  return (
    <>
      <div className="tab-tools">
        <ExportButton name={`${projectKey}-${t('maliyet')}`} sheets={exportSheets} />
      </div>
      <p className="muted">
        {t('Planlanan toplam:')}{' '}<strong>{money(costs.planned_cost, cur)}</strong>{' '}{t('· {planned_hours} sa', { planned_hours: num(costs.planned_hours) })}
        {!costs.complete && t(' · ⚠ bazı atamaların oranı veya kuru yok, toplam eksik')}
      </p>
      {error && <p className="error" role="alert">{error}</p>}
      <table className="grid">
        <thead>
          <tr>
            <th>{t('WBS')}</th>
            <th>{t('Anahtar')}</th>
            <th>{t('Başlık')}</th>
            <th>{t('Oran tarihi')}</th>
            <th>{t('Planlanan (sa)')}</th>
            <th>{t('Planlanan maliyet')}</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {costs.items.map((c) => (
            <tr key={c.id} style={c.summary ? { fontWeight: 600 } : undefined} title={c.warnings?.join('; ')}>
              <td>{c.wbs}</td>
              <td>{c.key}</td>
              <td style={{ paddingLeft: 8 + (c.wbs.split('.').length - 1) * 16 }}>{c.title}</td>
              <td>{c.rate_date}</td>
              <td className="num">{c.planned_hours ? num(c.planned_hours) : ''}</td>
              <td>
                {c.planned_hours ? money(c.planned_cost, cur) : ''}
                {!c.complete || c.warnings?.length ? ' ⚠' : ''}
              </td>
              <td>
                <button className="link" onClick={() => setSelected(selected === c.id ? null : c.id)}>
                  {selected === c.id ? t('Kapat') : t('Atamalar')}
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {item && (
        <div className="panel">
          <h3>
            {item.key} {item.title}{t(': atamalar')}
          </h3>
          {item.warnings?.map((w) => (
            <p key={w} className="muted">
              ⚠ {w}
            </p>
          ))}
          <table className="grid">
            <thead>
              <tr>
                <th>{t('Kaynak')}</th>
                <th>{t('Saat')}</th>
                <th>{t('Oran')}</th>
                <th>{t('Maliyet')}</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {item.assignments.map((a) => (
                <tr key={a.resource_id}>
                  <td>{a.resource}</td>
                  <td className="num">{num(a.planned_hours)}</td>
                  <td>{a.rate === null ? t('oran yok') : money(a.rate, a.rate_currency ?? undefined)}</td>
                  <td>{a.cost === null ? '—' : money(a.cost, cur)}</td>
                  <td>
                    {canWrite && (
                      <button className="link" onClick={() => void run(() => api('DELETE', `/work-items/${item.id}/assignments/${a.resource_id}`))}>
                        {t('Kaldır')}
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {canWrite && (
            <form className="inline-form" onSubmit={(e) => void assign(e, item)}>
              <select aria-label={t('Kaynak')} value={form.resource_id} onChange={(e) => setForm({ ...form, resource_id: e.target.value })} required>
                <option value="">{t('Kaynak…')}</option>
                {resources.map((r) => (
                  <option key={r.id} value={r.id}>
                    {r.display_name}
                    {r.user_name && r.user_name !== r.display_name ? ` · ${r.user_name}` : ''}
                    {r.role_name ? ` (${r.role_name})` : ''}
                  </option>
                ))}
              </select>
              <NumberInput aria-label={t('Planlanan saat')} placeholder={t('Saat')} size={8} value={form.hours} onChange={(v) => setForm({ ...form, hours: v })} required />
              <button className="primary">{t('Ata / güncelle')}</button>
            </form>
          )}
        </div>
      )}
    </>
  )
}
