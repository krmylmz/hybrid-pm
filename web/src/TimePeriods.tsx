import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, ApiError, can, type Me, type TimePeriod, type TimePeriods as Periods, type TimePolicy } from './api'
import { t, locale, num } from './i18n'

// Month-end close of time entry (FR-506, ADR 0043): admins and the PMO close
// a month that has ended, after its time is approved (or force it). A closed
// month takes no new, changed, submitted or decided time; only an admin
// reopens it, with a reason. The policy can close the previous month by
// itself on a day of the month.

function monthName(m: string): string {
  const d = new Date(m + '-01T00:00:00Z')
  return d.toLocaleDateString(locale, { month: 'long', timeZone: 'UTC' })
}

function when(iso: string | null): string {
  return iso ? new Date(iso).toLocaleDateString(locale) : ''
}

function explain(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.code === 'period_closed') return t('Bu ay zaten kapalı.')
    if (err.code === 'period_open') return t('Bu ay kapalı değil.')
    if (err.field === 'reason') return t('Ayı neden yeniden açtığınızı yazın.')
    if (err.field === 'month') return t('Yalnızca bitmiş bir ay kapatılabilir.')
    if (err.field === 'auto_close_day') return t('Gün 1 ile 28 arasında olmalı.')
    if (err.field === 'overtime_daily_hours') return t('Normal gün 0’dan büyük ve en fazla 24 saat olmalı.')
    if (err.field === 'overtime_rate') return t('Çarpan 1 ile 5 arasında olmalı.')
    if (err.status === 403) return t('Bu işlem için yetkiniz yok.')
  }
  return err instanceof Error ? err.message : String(err)
}

export default function TimePeriods({ me }: { me: Me }) {
  const isAdmin = can(me, 'period.reopen')
  const [year, setYear] = useState(() => new Date().getFullYear())
  const [data, setData] = useState<Periods | null>(null)
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [day, setDay] = useState<string | null>(null) // policy form; null = as loaded
  const [force, setForce] = useState<TimePeriod | null>(null) // close despite open entries?
  const [reopen, setReopen] = useState<{ month: string; reason: string } | null>(null)
  const [busy, setBusy] = useState(false)

  const load = useCallback(() => {
    api<Periods>('GET', `/time-periods?year=${year}`)
      .then(setData)
      .catch((e: unknown) => setMsg({ ok: false, text: explain(e) }))
  }, [year])
  useEffect(load, [load])

  const saved = data?.policy.auto_close_day != null ? String(data.policy.auto_close_day) : ''
  const dayValue = day ?? saved

  async function savePolicy(e: FormEvent) {
    e.preventDefault()
    setMsg(null)
    try {
      await api('PUT', '/time-policy', { auto_close_day: dayValue === '' ? null : Number(dayValue) })
      setDay(null)
      setMsg({ ok: true, text: t('Kaydedildi.') })
      load()
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
    }
  }

  async function close(p: TimePeriod, forced: boolean) {
    setMsg(null)
    setBusy(true)
    try {
      await api('POST', `/time-periods/${p.month}/close`, { force: forced })
      setForce(null)
      setMsg({ ok: true, text: t('{month} kapatıldı.', { month: `${monthName(p.month)} ${year}` }) })
      load()
    } catch (err) {
      if (err instanceof ApiError && err.code === 'period_has_open_time') setForce(p)
      else setMsg({ ok: false, text: explain(err) })
    } finally {
      setBusy(false)
    }
  }

  async function doReopen(e: FormEvent) {
    e.preventDefault()
    if (!reopen) return
    setMsg(null)
    setBusy(true)
    try {
      await api('POST', `/time-periods/${reopen.month}/reopen`, { reason: reopen.reason })
      setMsg({ ok: true, text: t('{month} yeniden açıldı.', { month: `${monthName(reopen.month)} ${year}` }) })
      setReopen(null)
      load()
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
    } finally {
      setBusy(false)
    }
  }

  const open = (p: TimePeriod) => p.draft + p.submitted + p.rejected

  return (
    <div className="settings-stack">
      <form className="settings-panel tp-policy" onSubmit={savePolicy}>
        <label>
          {t('Otomatik ay kapanışı')}
          <select value={dayValue} onChange={(e) => setDay(e.target.value)}>
            <option value="">{t('Kapalı (ayları elle kapatın)')}</option>
            {Array.from({ length: 28 }, (_, i) => String(i + 1)).map((d) => (
              <option key={d} value={d}>
                {t('Her ayın {day}. günü önceki ay kapanır', { day: d })}
              </option>
            ))}
          </select>
        </label>
        <button className="primary" disabled={dayValue === saved}>
          {t('Kaydet')}
        </button>
        <p className="muted small">{t('Otomatik kapanış onaylanmamış kayıtları olduğu gibi kilitler. Elle kapatılan ya da yeniden açılan aya dokunmaz.')}</p>
      </form>

      {data && <OvertimeRules key={JSON.stringify(data.policy)} policy={data.policy} onSaved={load} onMsg={setMsg} />}

      <div className="tp-head">
        <h3 className="settings-sub">{t('Aylar')}</h3>
        <div className="tp-year">
          <button className="chip" aria-label={t('Önceki yıl')} onClick={() => setYear(year - 1)}>
            ‹
          </button>
          <strong>{year}</strong>
          <button className="chip" aria-label={t('Sonraki yıl')} onClick={() => setYear(year + 1)}>
            ›
          </button>
        </div>
      </div>
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      {force && (
        <div className="tp-confirm" role="alertdialog" aria-label={t('Kapanışı onayla')}>
          <p>
            {t('{month} ayında henüz onaylanmamış {n} kayıt var (taslak, onayda ya da reddedilmiş). Kapatırsanız olduğu gibi kilitlenir ve gerçekleşen maliyete girmez.', { month: `${monthName(force.month)} ${year}`, n: open(force) })}
          </p>
          <div className="row-actions">
            <button className="primary" disabled={busy} onClick={() => void close(force, true)}>
              {t('Yine de kapat')}
            </button>
            <button className="chip" onClick={() => setForce(null)}>
              {t('Vazgeç')}
            </button>
          </div>
        </div>
      )}
      {reopen && (
        <form className="tp-confirm" onSubmit={doReopen}>
          <label>
            {t('{month} neden yeniden açılıyor?', { month: `${monthName(reopen.month)} ${year}` })}
            <input value={reopen.reason} onChange={(e) => setReopen({ ...reopen, reason: e.target.value })} required maxLength={2000} autoFocus />
          </label>
          <div className="row-actions">
            <button className="primary" disabled={busy || reopen.reason.trim() === ''}>
              {t('Yeniden aç')}
            </button>
            <button type="button" className="chip" onClick={() => setReopen(null)}>
              {t('Vazgeç')}
            </button>
          </div>
        </form>
      )}
      {data === null ? (
        <p className="muted">{t('Yükleniyor…')}</p>
      ) : (
        <table className="grid tp-grid">
          <thead>
            <tr>
              <th>{t('Ay')}</th>
              <th>{t('Durum')}</th>
              <th className="num">{t('Taslak')}</th>
              <th className="num">{t('Onayda')}</th>
              <th className="num">{t('Reddedildi')}</th>
              <th className="num">{t('Onaylandı')}</th>
              <th className="num">{t('Saat')}</th>
              <th className="num">{t('Fazla mesai')}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {data.months.map((p) => (
              <tr key={p.month} className={p.ended ? undefined : 'muted'}>
                <td>{monthName(p.month)}</td>
                <td>
                  <State p={p} />
                </td>
                <td className={p.ended && !p.closed && p.draft > 0 ? 'num tp-warn' : 'num'}>{p.draft || ''}</td>
                <td className={p.ended && !p.closed && p.submitted > 0 ? 'num tp-warn' : 'num'}>{p.submitted || ''}</td>
                <td className={p.ended && !p.closed && p.rejected > 0 ? 'num tp-warn' : 'num'}>{p.rejected || ''}</td>
                <td className="num">{p.approved || ''}</td>
                <td className="num">{p.hours ? num(p.hours) : ''}</td>
                <td className="num">{p.overtime ? num(p.overtime) : ''}</td>
                <td className="tp-action">
                  {p.ended && !p.closed && (
                    <button className="chip" disabled={busy} onClick={() => void close(p, false)}>
                      🔒 {t('Kapat')}
                    </button>
                  )}
                  {p.closed && isAdmin && (
                    <button className="chip" disabled={busy} onClick={() => setReopen({ month: p.month, reason: '' })}>
                      {t('Yeniden aç')}
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <p className="muted small">{t('Kapalı bir aya zaman girilemez; kayıtlar değiştirilemez, gönderilemez, onaylanamaz ya da silinemez. Ayı yalnızca yönetici, gerekçe yazarak yeniden açabilir; kapanış ve yeniden açılış denetim kaydına yazılır.')}</p>
    </div>
  )
}

function State({ p }: { p: TimePeriod }) {
  if (p.closed) {
    const by = p.auto ? t('otomatik') : (p.closed_by ?? '')
    return (
      <span className="tp-state tp-closed" title={`${by} · ${when(p.closed_at)}`}>
        🔒 {t('Kapalı')} <span className="muted small">{by}, {when(p.closed_at)}</span>
      </span>
    )
  }
  if (p.reopened_at) {
    return (
      <span className="tp-state tp-reopened" title={p.reopen_reason ?? ''}>
        {t('Yeniden açıldı')} <span className="muted small">{p.reopened_by}, {when(p.reopened_at)}: {p.reopen_reason}</span>
      </span>
    )
  }
  return <span className="tp-state">{p.ended ? t('Açık') : t('Sürüyor')}</span>
}

// Overtime rules (FR-508, ADR 0044): which hours count as overtime, what
// they cost and who approves them.
function OvertimeRules({ policy, onSaved, onMsg }: { policy: TimePolicy; onSaved: () => void; onMsg: (m: { ok: boolean; text: string }) => void }) {
  const [daily, setDaily] = useState(policy.overtime_daily_hours != null ? String(policy.overtime_daily_hours) : '')
  const [nonWorking, setNonWorking] = useState(policy.overtime_non_working)
  const [rate, setRate] = useState(policy.overtime_rate.toLocaleString(locale))
  const [approval, setApproval] = useState(policy.overtime_approval)
  const dirty = daily !== (policy.overtime_daily_hours != null ? String(policy.overtime_daily_hours) : '') || nonWorking !== policy.overtime_non_working || Number(rate.replace(',', '.')) !== policy.overtime_rate || approval !== policy.overtime_approval

  async function save(e: FormEvent) {
    e.preventDefault()
    try {
      await api('PUT', '/time-policy', {
        overtime_daily_hours: daily.trim() === '' ? null : Number(daily.replace(',', '.')),
        overtime_non_working: nonWorking,
        overtime_rate: Number(rate.replace(',', '.')),
        overtime_approval: approval,
      })
      onMsg({ ok: true, text: t('Fazla mesai kuralları kaydedildi. Bundan sonra girilen ya da değiştirilen kayıtlara uygulanır.') })
      onSaved()
    } catch (err) {
      onMsg({ ok: false, text: explain(err) })
    }
  }

  return (
    <>
      <h3 className="settings-sub">{t('Fazla mesai kuralları')}</h3>
      <form className="settings-panel tp-overtime" onSubmit={save}>
        <label>
          {t('Normal gün (saat)')}
          <input inputMode="decimal" value={daily} placeholder={t('Kişinin günlük kapasitesi')} onChange={(e) => setDaily(e.target.value)} />
        </label>
        <label>
          {t('Maliyet çarpanı')}
          <input inputMode="decimal" value={rate} onChange={(e) => setRate(e.target.value)} />
        </label>
        <label>
          {t('Fazla mesaiyi kim onaylar')}
          <select value={approval} onChange={(e) => setApproval(e.target.value as TimePolicy['overtime_approval'])}>
            <option value="pm">{t('Proje yöneticisi (diğer kayıtlar gibi)')}</option>
            <option value="admin_pmo">{t('Yalnızca yönetici ya da PMO')}</option>
          </select>
        </label>
        <label className="tp-check">
          <input type="checkbox" checked={nonWorking} onChange={(e) => setNonWorking(e.target.checked)} />
          {t('Hafta sonu ve tatil günlerindeki tüm saatler fazla mesaidir')}
        </label>
        <div>
          <button className="primary" disabled={!dirty}>
            {t('Kaydet')}
          </button>
        </div>
        <p className="muted small">
          {t('Bir kişinin gününde normal günü aşan saatler fazla mesai sayılır; normal gün boşsa kişinin günlük kapasitesi, takvimdeki kısa günlerde o günün saati kullanılır. Fazla mesai saatlerinin maliyeti çarpanla hesaplanır (ör. 1,5). Onaydaki ve onaylanmış kayıtlar değişmez.')}
        </p>
      </form>
    </>
  )
}
