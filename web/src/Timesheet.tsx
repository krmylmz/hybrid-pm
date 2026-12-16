import { useCallback, useEffect, useState } from 'react'
import { api, ApiError, money, TIME_STATUS_LABELS, type LoggableItem, type Me, type ProjectApprovers, type TimeEntry, type TimePolicy, type Timesheet as Sheet, type TimesheetRow } from './api'
import ItemPicker from './ItemPicker'
import { t, locale, dmy } from './i18n'

// Weekly timesheet (FR-503, FR-505..507, ADR 0017). People log hours per
// work item and day, update the remaining work, and send the week for
// approval. The sheet names who approves each project: its project managers,
// else admins and the PMO; they get a notification and decide on the
// "Onaylar" tab. Approved time is locked and is the actual cost (AC).

const DAYS = [t('Pzt'), t('Sal'), t('Çar'), t('Per'), t('Cum'), t('Cmt'), t('Paz')]

function addDays(iso: string, n: number): string {
  const d = new Date(iso + 'T00:00:00Z')
  d.setUTCDate(d.getUTCDate() + n)
  return d.toISOString().slice(0, 10)
}

function hours(v: number): string {
  return v.toLocaleString(locale, { maximumFractionDigits: 2 })
}

function explain(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.field === 'hours') return err.message.startsWith('more than 24') ? t('Bir günde en fazla 24 saat girilebilir.') : t('Saat 0’dan büyük ve en fazla 24 olmalı (iki ondalık).')
    if (err.field === 'work_item') return t('Bu iş bulunamadı ya da bu projeye zaman giremezsiniz.')
    if (err.field === 'note') return t('Reddetmek için bir gerekçe yazın.')
    if (err.code === 'time_submitted') return t('Bu kayıt onay bekliyor; değiştirilemez.')
    if (err.code === 'time_approved') return t('Onaylanmış zaman kilitlidir.')
    if (err.code === 'billing_closed') return t('Bu gün projenin onaylanmış bir hakediş dönemine ait; zaman artık değiştirilemez.')
    if (err.code === 'period_closed') return t('Bu ayın zaman girişi kapatıldı; kayıt eklenemez, değiştirilemez ya da onaylanamaz.')
    if (err.status === 403) return t('Bu işlem için yetkiniz yok (kendi zamanınızı onaylayamazsınız).')
  }
  return err instanceof Error ? err.message : String(err)
}

export default function Timesheet() {
  const [today] = useState(() => new Date().toISOString().slice(0, 10))
  const [week, setWeek] = useState(today)
  const [sheet, setSheet] = useState<Sheet | null>(null)
  const [extra, setExtra] = useState<TimesheetRow[]>([])
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [busy, setBusy] = useState(false)

  const load = useCallback(() => {
    api<Sheet>('GET', `/timesheet?week=${week}`)
      .then(setSheet)
      .catch((e: unknown) => setMsg({ ok: false, text: explain(e) }))
  }, [week])
  useEffect(load, [load])

  const start = sheet?.week_start ?? week
  const rows = sheet ? [...sheet.rows, ...extra.filter((x) => !sheet.rows.some((r) => r.work_item_id === x.work_item_id))] : []

  // Returns false when the value was not saved, so the cell shows the stored one again.
  async function setCell(row: TimesheetRow, day: string, entry: TimeEntry | undefined, raw: string): Promise<boolean> {
    const v = raw.trim() === '' ? 0 : Number(raw.replace(',', '.'))
    if (Number.isNaN(v)) {
      setMsg({ ok: false, text: t('Saat bir sayı olmalı.') })
      return false
    }
    if ((entry?.hours ?? 0) === v) return true
    setMsg(null)
    try {
      if (!entry) await api('POST', '/time-entries', { work_item: row.work_item_id, date: day, hours: v })
      else if (v === 0) await api('DELETE', `/time-entries/${entry.id}`)
      else await api('PATCH', `/time-entries/${entry.id}`, { hours: v })
      load()
      return true
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
      load()
      return false
    }
  }

  async function setRemaining(row: TimesheetRow, raw: string) {
    const v = raw.trim() === '' ? null : Number(raw.replace(',', '.'))
    if (v !== null && (Number.isNaN(v) || v < 0)) return setMsg({ ok: false, text: t('Kalan iş 0 ya da daha büyük olmalı.') })
    if (v === row.remaining_hours) return
    setMsg(null)
    try {
      await api('PATCH', `/work-items/${row.key}`, { remaining_hours: v })
      load()
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
    }
  }

  function addRow(w: LoggableItem) {
    setMsg(null)
    setExtra([...extra, { work_item_id: w.id, key: w.key, title: w.title, project_key: w.project_key, item_status: w.status, planned_hours: null, remaining_hours: null, can_write: true, entries: [] }])
  }

  async function submit() {
    setBusy(true)
    setMsg(null)
    try {
      const r = await api<{ submitted: number; approvers: ProjectApprovers[] }>('POST', '/timesheet/submit', { week: start })
      const to = r.approvers.map((a) => `${a.project_key}: ${who(a)}`).join('; ')
      setMsg({ ok: true, text: r.submitted ? t('{submitted} kayıt onaya gönderildi → {to}. Onaylayanlara bildirim gitti.', { submitted: r.submitted, to }) : t('Gönderilecek taslak kayıt yok.') })
      load()
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
    } finally {
      setBusy(false)
    }
  }

  const days = Array.from({ length: 7 }, (_, i) => addDays(start, i))
  const approvers = new Map((sheet?.approvers ?? []).map((a) => [a.project_key, a]))
  const shown = new Set(rows.map((r) => r.work_item_id))
  const open = sheet ? sheet.draft + sheet.rejected : 0

  return (
    <div className="page">
      <div className="inline-form ts-toolbar">
        <button className="chip" onClick={() => setWeek(addDays(start, -7))} aria-label={t('Önceki hafta')}>
          ‹
        </button>
        <input type="date" aria-label={t('Hafta')} value={start} onChange={(e) => e.target.value && setWeek(e.target.value)} size={10} />
        <button className="chip" onClick={() => setWeek(addDays(start, 7))} aria-label={t('Sonraki hafta')}>
          ›
        </button>
        <button className="chip" onClick={() => setWeek(today)}>
          {t('Bu hafta')}
        </button>
        {sheet && (
          <span className="muted small ts-counts">
            {(['draft', 'submitted', 'approved', 'rejected'] as const).map((s) => (
              <span key={s}>
                <i className={`ts-dot ts-${s}`} /> {TIME_STATUS_LABELS[s]} {sheet[s]}
              </span>
            ))}
          </span>
        )}
        <button className="primary" disabled={busy || open === 0} onClick={() => void submit()}>
          {t('Haftayı onaya gönder')}
        </button>
      </div>
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      {sheet && sheet.approvers.length > 0 && (
        <p className="small muted ts-approvers">
          {t('Onaya kime gider:')}{' '}
          {sheet.approvers.map((a, i) => (
            <span key={a.project_key}>
              {i > 0 && ' · '}
              <strong>{a.project_key}</strong> {who(a)}
            </span>
          ))}
        </p>
      )}
      {sheet && sheet.closed.some(Boolean) && (
        <p className="small muted ts-approvers">🔒 {t('Kilitli günler kapanmış bir aya ait: bu günlere zaman girilemez, değiştirilemez ve onaylanamaz. Düzeltme gerekirse yöneticiden ayı yeniden açmasını isteyin.')}</p>
      )}
      {sheet === null ? (
        <p className="muted">{t('Yükleniyor…')}</p>
      ) : (
        <div className="ts-scroll">
          <table className="grid ts-grid">
            <thead>
              <tr>
                <th>{t('İş')}</th>
                {days.map((d, i) => (
                  <th key={d} className={`num${d === today ? ' ts-today' : ''}${sheet.closed[i] ? ' ts-closed' : ''}`} title={sheet.closed[i] ? t('Ay kapalı') : undefined}>
                    {sheet.closed[i] && <span aria-label={t('Ay kapalı')}>🔒 </span>}
                    {DAYS[i]} {d.slice(8)}.{d.slice(5, 7)}
                  </th>
                ))}
                <th className="num">{t('Toplam')}</th>
                <th className="num" title={t('Size atanan planlı saat')}>
                  {t('Plan')}
                </th>
                <th className="num" title={t('İşin kalan eforu (saat)')}>
                  {t('Kalan')}
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.length === 0 && (
                <tr>
                  <td colSpan={11} className="muted">
                    {t('Bu hafta için atanmış iş ya da kayıt yok. Aşağıdan iş arayıp satır ekleyin.')}
                  </td>
                </tr>
              )}
              {rows.map((row) => {
                const total = row.entries.reduce((s, e) => s + e.hours, 0)
                return (
                  <tr key={row.work_item_id}>
                    <td className="ts-item">
                      <span className="muted">{row.key}</span> {row.title}
                    </td>
                    {days.map((d, i) => {
                      const es = row.entries.filter((e) => e.date === d)
                      return (
                        <td key={d} className={sheet.closed[i] ? 'num ts-closed' : 'num'}>
                          <Cell row={row} day={d} entries={es} closed={sheet.closed[i] || (!!row.billed_until && d <= row.billed_until)} approver={approvers.get(row.project_key)} onCommit={(entry, v) => setCell(row, d, entry, v)} />
                        </td>
                      )
                    })}
                    <td className="num">{total ? hours(total) : ''}</td>
                    <td className="num muted">{row.planned_hours != null ? hours(row.planned_hours) : ''}</td>
                    <td className="num">
                      <input
                        key={`${row.work_item_id}-${row.remaining_hours}`}
                        className="ts-input"
                        aria-label={t('{key} kalan saat', { key: row.key })}
                        inputMode="decimal"
                        defaultValue={row.remaining_hours ?? ''}
                        disabled={!row.can_write}
                        onBlur={(e) => void setRemaining(row, e.target.value)}
                        onKeyDown={(e) => e.key === 'Enter' && e.currentTarget.blur()}
                      />
                    </td>
                  </tr>
                )
              })}
            </tbody>
            <tfoot>
              <tr>
                <th>{t('Günlük toplam')}</th>
                {sheet.day_totals.map((dt, i) => (
                  <th key={i} className={sheet.day_overtime[i] > 0 ? 'num ts-over' : 'num'}>
                    {dt ? hours(dt) : ''}
                  </th>
                ))}
                <th className="num">{hours(sheet.total)}</th>
                <th colSpan={2} />
              </tr>
              {sheet.overtime > 0 && (
                <tr className="ts-ot-row">
                  <th title={t('Normal günü aşan saatler ve tatil / hafta sonu saatleri (zaman politikası)')}>{t('Fazla mesai')}</th>
                  {sheet.day_overtime.map((o, i) => (
                    <th key={i} className="num">
                      {o ? hours(o) : ''}
                    </th>
                  ))}
                  <th className="num">{hours(sheet.overtime)}</th>
                  <th colSpan={2} />
                </tr>
              )}
            </tfoot>
          </table>
        </div>
      )}
      {rows
        .flatMap((r) => r.entries)
        .filter((e) => e.status === 'rejected')
        .map((e) => (
          <p key={e.id} className="error small" role="alert">
            {t('Reddedildi: {work_item_key} {v}.{v2}, {hours} saat', { work_item_key: e.work_item_key, v: e.date.slice(8), v2: e.date.slice(5, 7), hours: hours(e.hours) })}{e.rejected_note ? ` (${e.rejected_note})` : ''}{t('. Düzeltip yeniden gönderin ya da silin.')}
          </p>
        ))}
      <div className="inline-form">
        <ItemPicker onPick={addRow} exclude={shown} />
        <span className="muted small">{t('Satır eklemek için iş arayın. Hücreye saat yazıp çıkın; silmek için boşaltın. Onaydaki ve onaylanmış kayıtlar değiştirilemez. Reddedilen kayıt düzeltilince taslağa döner.')}</span>
      </div>
    </div>
  )
}

// who names a project's approvers ("Ayşe, Mehmet" or "admins / PMO: …").
function who(a: ProjectApprovers): string {
  if (a.names.length === 0) return t('yönetici / PMO')
  return a.fallback ? t('proje yöneticisi yok, yönetici / PMO: {names}', { names: a.names.join(', ') }) : a.names.join(', ')
}

// One day of one item. Several entries on the same day show as a read-only sum.
function Cell({ row, day, entries, closed, approver, onCommit }: { row: TimesheetRow; day: string; entries: TimeEntry[]; closed: boolean; approver?: ProjectApprovers; onCommit: (e: TimeEntry | undefined, v: string) => Promise<boolean> }) {
  const e = entries[0]
  const locked = closed || !row.can_write || entries.length > 1 || (e && (e.status === 'submitted' || e.status === 'approved'))
  const status = e ? (e.status === 'submitted' && approver ? t('Onayda, bekleyen: {names}', { names: who(approver) }) : e.status === 'approved' && e.approved_by ? t('{who} onayladı', { who: e.approved_by }) : TIME_STATUS_LABELS[e.status]) : ''
  const title = e ? `${status}${e.overtime_hours > 0 ? ' · ' + t('{h} saat fazla mesai', { h: hours(e.overtime_hours) }) : ''}${e.rejected_note ? ': ' + e.rejected_note : ''}${e.cost_amount != null ? ' · ' + money(e.cost_amount, e.currency ?? undefined) : ''}` : undefined
  if (locked && entries.length > 0) {
    const sum = entries.reduce((s, x) => s + x.hours, 0)
    return (
      <span className={`ts-cell ts-${e.status}`} title={title}>
        {hours(sum)}
      </span>
    )
  }
  return (
    <input
      key={`${day}-${e?.id ?? 'new'}-${e?.hours ?? ''}`}
      className={e ? `ts-input ts-${e.status}` : 'ts-input'}
      aria-label={`${row.key} ${day}`}
      title={title}
      inputMode="decimal"
      defaultValue={e ? e.hours : ''}
      disabled={closed || !row.can_write}
      onBlur={(ev) => {
        const el = ev.currentTarget
        void onCommit(e, el.value).then((ok) => {
          if (!ok) el.value = e ? String(e.hours) : ''
        })
      }}
      onKeyDown={(ev) => ev.key === 'Enter' && ev.currentTarget.blur()}
    />
  )
}

// Entries waiting for the caller's decision, grouped by person ("Onaylar"
// tab of İşlerim; approvers also get a notification when time is submitted).
export function Approvals({ me, onDecided }: { me: Me; onDecided: () => void }) {
  const [items, setItems] = useState<TimeEntry[] | null>(null)
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const [note, setNote] = useState('')
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [policy, setPolicy] = useState<TimePolicy | null>(null)
  useEffect(() => {
    api<TimePolicy>('GET', '/time-policy')
      .then(setPolicy)
      .catch(() => undefined)
  }, [])

  const load = useCallback(() => {
    api<{ items: TimeEntry[] }>('GET', '/time-approvals')
      .then((r) => {
        setItems(r.items)
        setPicked(new Set())
      })
      .catch((e: unknown) => setMsg({ ok: false, text: explain(e) }))
  }, [])
  useEffect(load, [load])

  if (items === null) return <p className="muted">{t('Yükleniyor…')}</p>
  const manager = me.user.role === 'admin' || me.user.role === 'pmo'

  async function decide(action: 'approve' | 'reject') {
    setMsg(null)
    try {
      const r = await api<{ decided: number }>('POST', '/time-approvals', { ids: [...picked], action, note: action === 'reject' ? note : undefined })
      setMsg({ ok: true, text: action === 'approve' ? t('{n} kayıt onaylandı.', { n: r.decided }) : t('{n} kayıt reddedildi.', { n: r.decided }) })
      setNote('')
      load()
      onDecided()
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
    }
  }

  const toggle = (ids: string[], on: boolean) => {
    const next = new Set(picked)
    ids.forEach((id) => (on ? next.add(id) : next.delete(id)))
    setPicked(next)
  }
  const people = [...new Set(items.map((e) => e.resource))]
  const total = items.filter((e) => picked.has(e.id)).reduce((s, e) => s + e.hours, 0)
  // Overtime approved by admins / PMO only (policy, ADR 0044).
  const otLocked = (e: TimeEntry) => e.overtime_hours > 0 && policy?.overtime_approval === 'admin_pmo' && !manager
  const pickedLocked = items.some((e) => picked.has(e.id) && otLocked(e))

  return (
    <section className="panel">
      <h2>{t('Onay bekleyen zaman')}</h2>
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      {items.length === 0 ? (
        <p className="muted">{manager ? t('Onayınızı bekleyen kayıt yok.') : t('Onayınızı bekleyen kayıt yok. Yöneticisi olduğunuz projelerde gönderilen zaman burada görünür.')}</p>
      ) : (
        <>
          <div className="inline-form">
            <button className="primary" disabled={picked.size === 0 || pickedLocked} title={pickedLocked ? t('Fazla mesaili kayıtları yalnızca yönetici ya da PMO onaylar.') : undefined} onClick={() => void decide('approve')}>
              {t('Seçilenleri onayla')}
            </button>
            <input aria-label={t('Ret gerekçesi')} placeholder={t('Ret gerekçesi')} value={note} onChange={(e) => setNote(e.target.value)} />
            <button className="chip" disabled={picked.size === 0} onClick={() => void decide('reject')}>
              {t('Reddet')}
            </button>
            <span className="muted small">{picked.size ? t('{size} kayıt, {total} saat seçili', { size: picked.size, total: hours(total) }) : ''}</span>
            {pickedLocked && <span className="small ts-ot-text">{t('Fazla mesaili kayıtları yalnızca yönetici ya da PMO onaylar; bunları reddedebilir ya da seçimden çıkarabilirsiniz.')}</span>}
          </div>
          <table className="grid">
            <thead>
              <tr>
                <th />
                <th>{t('Tarih')}</th>
                <th>{t('İş')}</th>
                <th>{t('Etkinlik')}</th>
                <th className="num">{t('Saat')}</th>
                <th className="num">{t('Maliyet')}</th>
                <th>{t('Not')}</th>
              </tr>
            </thead>
            {people.map((p) => {
              const mine = items.filter((e) => e.resource === p)
              const ids = mine.map((e) => e.id)
              const all = ids.every((id) => picked.has(id))
              return (
                <tbody key={p}>
                  <tr className="ts-person">
                    <td>
                      <input type="checkbox" aria-label={t('{p} tümünü seç', { p })} checked={all} onChange={(e) => toggle(ids, e.target.checked)} />
                    </td>
                    <td colSpan={3}>
                      <strong>{p}</strong>
                    </td>
                    <td className="num">
                      <strong>{hours(mine.reduce((s, e) => s + e.hours, 0))}</strong>
                    </td>
                    <td colSpan={2} />
                  </tr>
                  {mine.map((e) => (
                    <tr key={e.id}>
                      <td>
                        <input type="checkbox" aria-label={t('{work_item_key} {date} seç', { work_item_key: e.work_item_key, date: e.date })} checked={picked.has(e.id)} onChange={(ev) => toggle([e.id], ev.target.checked)} />
                      </td>
                      <td>{dmy(e.date)}</td>
                      <td>
                        <span className="muted">{e.work_item_key}</span> {e.work_item_title}
                      </td>
                      <td>
                        {e.activity_type}
                        {e.billable ? '' : t(' · faturalanmaz')}
                      </td>
                      <td className="num">
                        {hours(e.hours)}
                        {e.overtime_hours > 0 && (
                          <span className="ts-ot-badge" title={t('{h} saat fazla mesai', { h: hours(e.overtime_hours) })}>
                            {t('FM {h}', { h: hours(e.overtime_hours) })}
                          </span>
                        )}
                      </td>
                      <td className="num">{e.cost_amount != null ? money(e.cost_amount, e.currency ?? undefined) : <span className="muted" title={t('Bu gün için maliyet oranı yok')}>—</span>}</td>
                      <td>{e.note ?? ''}</td>
                    </tr>
                  ))}
                </tbody>
              )
            })}
          </table>
        </>
      )}
    </section>
  )
}
