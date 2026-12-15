import { useCallback, useEffect, useState, type FormEvent } from 'react'
import NumberInput from './NumberInput'
import { api, ApiError, type FXRate, type Me } from './api'
import { t, locale } from './i18n'

// Manual exchange rates (FR-606, ADR 0005). Costs and earned value use the
// latest rate on or before the day they need, direct or inverse. Everyone
// sees the rates; admins and the PMO enter, correct and delete them.
export default function FXRates({ me }: { me: Me }) {
  const canEdit = me.user.role === 'admin' || me.user.role === 'pmo'
  const base = me.tenant.base_currency || 'TRY'
  const [rates, setRates] = useState<FXRate[] | null>(null)
  const [filter, setFilter] = useState('')
  const [form, setForm] = useState(() => ({ base: me.tenant.reporting_currency && me.tenant.reporting_currency !== base ? me.tenant.reporting_currency : 'EUR', quote: base, rate_date: new Date().toISOString().slice(0, 10), rate: '' }))
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)

  const load = useCallback(() => {
    const q = filter.trim() ? `?currency=${encodeURIComponent(filter.trim().toUpperCase())}` : ''
    api<{ items: FXRate[] }>('GET', `/fx-rates${q}`)
      .then((r) => setRates(r.items))
      .catch((e: unknown) => setMsg({ ok: false, text: e instanceof Error ? e.message : String(e) }))
  }, [filter])
  useEffect(load, [load])

  const explain = (err: unknown) => {
    if (err instanceof ApiError && err.field === 'quote') return t('Karşı para birimi geçerli bir kod olmalı ve ana para biriminden farklı olmalı.')
    if (err instanceof ApiError && err.field === 'base') return t('Para birimi 3 harfli ISO kodu olmalı (ör. EUR).')
    if (err instanceof ApiError && err.field === 'rate') return t('Kur sıfırdan büyük olmalı.')
    return err instanceof Error ? err.message : String(err)
  }

  async function save(e: FormEvent) {
    e.preventDefault()
    setMsg(null)
    try {
      const r = await api<FXRate>('PUT', '/fx-rates', { ...form, rate: Number(form.rate) })
      setMsg({ ok: true, text: t('1 {base} = {rate} {quote} ({rate_date}) kaydedildi.', { base: r.base, rate: r.rate, quote: r.quote, rate_date: r.rate_date }) })
      setForm({ ...form, rate: '' })
      load()
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
    }
  }

  async function remove(r: FXRate) {
    setMsg(null)
    try {
      await api('DELETE', `/fx-rates/${r.base}/${r.quote}/${r.rate_date}`)
      load()
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
    }
  }

  return (
    <div className="card wide-card">
      <h2>{t('Döviz kurları')}</h2>
      <p className="muted small">
        {t('Ana para birimi {base}, raporlama para birimi {reporting_currency}. Maliyet hesapları ilgili günde ya da ondan önceki en yakın kuru kullanır; ters yöndeki kur da geçerlidir (1 EUR = 36 TRY girildiyse TRY → EUR için de kullanılır). Kur yoksa tutar çevrilmez ve uyarı verilir.', { base, reporting_currency: me.tenant.reporting_currency })}
      </p>
      {canEdit && (
        <form className="inline-form" onSubmit={save}>
          <span className="muted">1</span>
          <input aria-label={t('Para birimi')} value={form.base} size={4} maxLength={3} onChange={(e) => setForm({ ...form, base: e.target.value.toUpperCase() })} required />
          <span className="muted">=</span>
          <NumberInput aria-label={t('Kur')} placeholder={t('Kur')} decimals={8} value={form.rate} size={12} onChange={(v) => setForm({ ...form, rate: v })} required />
          <input aria-label={t('Karşı para birimi')} value={form.quote} size={4} maxLength={3} onChange={(e) => setForm({ ...form, quote: e.target.value.toUpperCase() })} required />
          <input aria-label={t('Tarih')} type="date" value={form.rate_date} size={10} onChange={(e) => setForm({ ...form, rate_date: e.target.value })} required />
          <button className="primary">{t('Kaydet')}</button>
        </form>
      )}
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      <div className="inline-form">
        <input aria-label={t('Para birimine göre süz')} placeholder={t('Para birimine göre süz (ör. EUR)')} value={filter} size={28} onChange={(e) => setFilter(e.target.value)} />
      </div>
      {rates === null ? (
        <p className="muted">{t('Yükleniyor…')}</p>
      ) : rates.length === 0 ? (
        <p className="muted">{t('Henüz kur girilmedi.')}</p>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>{t('Tarih')}</th>
              <th>{t('Kur')}</th>
              <th>{t('Giren')}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {rates.map((r) => (
              <tr key={`${r.base}-${r.quote}-${r.rate_date}`}>
                <td>{r.rate_date}</td>
                <td>
                  1 {r.base} = {r.rate.toLocaleString(locale, { maximumFractionDigits: 8 })} {r.quote}
                </td>
                <td>{r.entered_by ?? r.source}</td>
                <td>
                  {canEdit && (
                    <button className="link" onClick={() => void remove(r)} aria-label={t('{base}/{quote} {rate_date} sil', { base: r.base, quote: r.quote, rate_date: r.rate_date })}>
                      {t('Sil')}
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  )
}
