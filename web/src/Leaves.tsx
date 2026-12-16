import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, ApiError, LEAVE_KIND_LABELS, type Leave, type LeaveKind, type Resource } from './api'
import { t, num } from './i18n'

// Leave (FR-701, ADR 0024). mine: the caller's own leave; otherwise every
// resource's leave with a resource picker (admin / PMO).
export default function Leaves({ mine }: { mine: boolean }) {
  const [items, setItems] = useState<Leave[] | null>(null)
  const [resources, setResources] = useState<Resource[]>([])
  const [form, setForm] = useState({ resource: '', start_date: '', end_date: '', hours: '', kind: 'annual' as LeaveKind, note: '' })
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [from] = useState(() => `${new Date().getFullYear()}-01-01`)

  const load = useCallback(() => {
    api<{ items: Leave[] }>('GET', `/leaves?${mine ? 'resource=me&' : ''}from=${from}`)
      .then((r) => setItems(r.items))
      .catch((e: unknown) => setMsg({ ok: false, text: e instanceof Error ? e.message : String(e) }))
  }, [mine, from])
  useEffect(load, [load])
  useEffect(() => {
    if (!mine)
      api<{ items: Resource[] }>('GET', '/resources')
        .then((r) => setResources(r.items))
        .catch(() => setResources([]))
  }, [mine])

  async function run(fn: () => Promise<unknown>, ok: string): Promise<boolean> {
    setMsg(null)
    try {
      await fn()
      setMsg({ ok: true, text: ok })
      load()
      return true
    } catch (err) {
      let text = err instanceof Error ? err.message : String(err)
      if (err instanceof ApiError && err.code === 'leave_overlap') text = t('Bu günlerin bir kısmında zaten izin var.')
      else if (err instanceof ApiError && err.field === 'end_date') text = t('Bitiş, başlangıçtan önce olamaz (en çok bir yıl).')
      else if (err instanceof ApiError && err.field === 'hours') text = t('Saat 0’dan büyük ve en fazla 24 olmalı; tam gün için boş bırakın.')
      setMsg({ ok: false, text })
      return false
    }
  }

  async function add(e: FormEvent) {
    e.preventDefault()
    const body = { resource: mine ? 'me' : form.resource, start_date: form.start_date, end_date: form.end_date || undefined, hours: form.hours ? Number(form.hours.replace(',', '.')) : undefined, kind: form.kind, note: form.note || undefined }
    if (await run(() => api('POST', '/leaves', body), t('İzin kaydedildi.'))) setForm({ ...form, start_date: '', end_date: '', hours: '', note: '' })
  }

  return (
    <section>
      <p className="muted">{t('İzin günleri kapasiteden düşülür. Tam gün için saati boş bırakın; yarım gün için günlük izin saatini yazın.')}</p>
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      <form className="inline-form" onSubmit={add}>
        {!mine && (
          <select aria-label={t('Kaynak')} value={form.resource} onChange={(e) => setForm({ ...form, resource: e.target.value })} required>
            <option value="">{t('Kaynak…')}</option>
            {resources.map((r) => (
              <option key={r.id} value={r.id}>
                {r.display_name}
              </option>
            ))}
          </select>
        )}
        <input aria-label={t('Başlangıç')} type="date" value={form.start_date} onChange={(e) => setForm({ ...form, start_date: e.target.value })} required />
        <input aria-label={t('Bitiş')} type="date" value={form.end_date} min={form.start_date} onChange={(e) => setForm({ ...form, end_date: e.target.value })} />
        <input aria-label={t('Günlük saat')} placeholder={t('Saat/gün')} inputMode="decimal" size={6} value={form.hours} onChange={(e) => setForm({ ...form, hours: e.target.value })} />
        <select aria-label={t('Tür')} value={form.kind} onChange={(e) => setForm({ ...form, kind: e.target.value as LeaveKind })}>
          {(Object.keys(LEAVE_KIND_LABELS) as LeaveKind[]).map((k) => (
            <option key={k} value={k}>
              {LEAVE_KIND_LABELS[k]}
            </option>
          ))}
        </select>
        <input aria-label={t('Not')} placeholder={t('Not')} value={form.note} onChange={(e) => setForm({ ...form, note: e.target.value })} />
        <button className="primary">{t('İzin ekle')}</button>
      </form>
      {items && items.length === 0 ? (
        <p className="muted">{t('Bu yıl kayıtlı izin yok.')}</p>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              {!mine && <th>{t('Kaynak')}</th>}
              <th>{t('Tarih')}</th>
              <th>{t('Süre')}</th>
              <th>{t('Tür')}</th>
              <th>{t('Not')}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {(items ?? []).map((l) => (
              <tr key={l.id}>
                {!mine && <td>{l.resource}</td>}
                <td>
                  {l.start_date}
                  {l.end_date !== l.start_date ? ` – ${l.end_date}` : ''}
                </td>
                <td>{l.hours == null ? t('Tam gün') : t('{hours} sa/gün', { hours: num(l.hours) })}</td>
                <td>{LEAVE_KIND_LABELS[l.kind]}</td>
                <td>{l.note ?? ''}</td>
                <td>
                  <button className="link" onClick={() => void run(() => api('DELETE', `/leaves/${l.id}`), t('İzin silindi.'))}>
                    {t('Sil')}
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
