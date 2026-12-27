import { useCallback, useEffect, useState, type FormEvent } from 'react'
import NumberInput from './NumberInput'
import { ApiError, api, can, money, type Me, type PerDiemRate } from './api'
import { COUNTRIES, countryName } from './travelText'
import { t, dmy } from './i18n'

// Per diem table (ADR 0054): one daily amount per country. Trip plans follow
// it until they are activated. Everyone sees it; fx.manage edits it.
export default function PerDiem({ me }: { me: Me }) {
  const canEdit = can(me, 'fx.manage')
  const base = me.tenant.base_currency || 'TRY'
  const [rates, setRates] = useState<PerDiemRate[] | null>(null)
  const [form, setForm] = useState({ country: 'TR', amount: '', currency: base })
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)

  const fail = (err: unknown) => {
    let text = err instanceof Error ? err.message : String(err)
    if (err instanceof ApiError && err.field === 'amount') text = t('Tutar sıfırdan büyük olmalı.')
    if (err instanceof ApiError && err.field === 'currency') text = t('Para birimi 3 harfli ISO kodu olmalı (ör. EUR).')
    setMsg({ ok: false, text })
  }
  const load = useCallback(() => {
    api<{ items: PerDiemRate[] }>('GET', '/per-diem-rates')
      .then((r) => setRates(r.items))
      .catch(fail)
  }, [])
  useEffect(load, [load])

  // Picking a country that has a rate opens it for correction.
  const pick = (country: string) => {
    const r = rates?.find((x) => x.country === country)
    setForm(r ? { country, amount: String(r.amount), currency: r.currency } : { ...form, country, amount: '' })
  }

  async function save(e: FormEvent) {
    e.preventDefault()
    setMsg(null)
    try {
      const r = await api<PerDiemRate>('PUT', `/per-diem-rates/${form.country}`, { amount: Number(form.amount), currency: form.currency })
      setMsg({ ok: true, text: t('{country}: günde {amount} kaydedildi.', { country: countryName(r.country), amount: money(r.amount, r.currency) }) })
      load()
    } catch (err) {
      fail(err)
    }
  }

  async function remove(country: string) {
    setMsg(null)
    try {
      await api('DELETE', `/per-diem-rates/${country}`)
      load()
    } catch (err) {
      fail(err)
    }
  }

  return (
    <div className="settings-panel">
      <p className="muted small">{t('Seyahat planındaki harcırah bu tablodan gelir. Plan aktifleşene kadar tablodaki değişikliği izler, aktifleştiği gün tutar sabitlenir. Planı yapan isterse tutarı elle girebilir.')}</p>
      {canEdit && (
        <form className="inline-form" onSubmit={(e) => void save(e)}>
          <select aria-label={t('Ülke')} value={form.country} onChange={(e) => pick(e.target.value)}>
            {COUNTRIES.map((c) => (
              <option key={c.code} value={c.code}>
                {c.name}
              </option>
            ))}
          </select>
          <NumberInput aria-label={t('Günlük tutar')} placeholder={t('Günlük tutar')} size={12} value={form.amount} onChange={(v) => setForm({ ...form, amount: v })} required />
          <input aria-label={t('Para birimi')} value={form.currency} size={4} maxLength={3} onChange={(e) => setForm({ ...form, currency: e.target.value.toUpperCase() })} required />
          <button className="primary">{t('Kaydet')}</button>
        </form>
      )}
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      {rates === null ? (
        <p className="muted">{t('Yükleniyor…')}</p>
      ) : rates.length === 0 ? (
        <p className="muted">{t('Henüz harcırah tutarı girilmedi.')}</p>
      ) : (
        <table className="grid">
          <thead>
            <tr>
              <th>{t('Ülke')}</th>
              <th>{t('Günlük tutar')}</th>
              <th>{t('Giren')}</th>
              <th>{t('Tarih')}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {[...rates].sort((a, b) => countryName(a.country).localeCompare(countryName(b.country))).map((r) => (
              <tr key={r.country}>
                <td>{countryName(r.country)}</td>
                <td>{money(r.amount, r.currency)}</td>
                <td>{r.updated_by ?? '—'}</td>
                <td>{dmy(r.updated_at.slice(0, 10))}</td>
                <td>
                  {canEdit && (
                    <>
                      <button className="link" aria-label={t('{name}: düzenle', { name: countryName(r.country) })} onClick={() => pick(r.country)}>
                        {t('Düzenle')}
                      </button>{' '}
                      <button className="link" aria-label={t('{name}: kaldır', { name: countryName(r.country) })} onClick={() => void remove(r.country)}>
                        {t('Sil')}
                      </button>
                    </>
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
