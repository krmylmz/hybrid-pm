import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, ApiError, money, TIME_STATUS_LABELS, type Me, type TimeEntry, type Timesheet as Sheet, type TimesheetRow, type WorkItem } from './api'

// Weekly timesheet (FR-503, FR-505..507, ADR 0017). People log hours per
// work item and day, update the remaining work, and send the week for
// approval. Project managers (admin / PMO for every project) approve or
// reject below. Approved time is locked and is the actual cost (AC).

const DAYS = ['Pzt', 'Sal', 'Çar', 'Per', 'Cum', 'Cmt', 'Paz']

function addDays(iso: string, n: number): string {
  const d = new Date(iso + 'T00:00:00Z')
  d.setUTCDate(d.getUTCDate() + n)
  return d.toISOString().slice(0, 10)
}

function hours(v: number): string {
  return v.toLocaleString('tr-TR', { maximumFractionDigits: 2 })
}

function explain(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.field === 'hours') return err.message.startsWith('more than 24') ? 'Bir günde en fazla 24 saat girilebilir.' : 'Saat 0’dan büyük ve en fazla 24 olmalı (iki ondalık).'
    if (err.field === 'work_item') return 'Bu iş bulunamadı ya da bu projeye zaman giremezsiniz.'
    if (err.field === 'note') return 'Reddetmek için bir gerekçe yazın.'
    if (err.code === 'time_submitted') return 'Bu kayıt onay bekliyor; değiştirilemez.'
    if (err.code === 'time_approved') return 'Onaylanmış zaman kilitlidir.'
    if (err.status === 403) return 'Bu işlem için yetkiniz yok (kendi zamanınızı onaylayamazsınız).'
  }
  return err instanceof Error ? err.message : String(err)
}

export default function Timesheet({ me }: { me: Me }) {
  const [today] = useState(() => new Date().toISOString().slice(0, 10))
  const [week, setWeek] = useState(today)
  const [sheet, setSheet] = useState<Sheet | null>(null)
  const [extra, setExtra] = useState<TimesheetRow[]>([])
  const [addKey, setAddKey] = useState('')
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
      setMsg({ ok: false, text: 'Saat bir sayı olmalı.' })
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
    if (v !== null && (Number.isNaN(v) || v < 0)) return setMsg({ ok: false, text: 'Kalan iş 0 ya da daha büyük olmalı.' })
    if (v === row.remaining_hours) return
    setMsg(null)
    try {
      await api('PATCH', `/work-items/${row.key}`, { remaining_hours: v })
      load()
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
    }
  }

  async function addRow(e: FormEvent) {
    e.preventDefault()
    setMsg(null)
    try {
      const w = await api<WorkItem>('GET', `/work-items/${encodeURIComponent(addKey.trim().toUpperCase())}`)
      setExtra([...extra, { work_item_id: w.id, key: w.key, title: w.title, project_key: w.key.split('-')[0], item_status: w.status, planned_hours: null, remaining_hours: null, can_write: true, entries: [] }])
      setAddKey('')
    } catch {
      setMsg({ ok: false, text: `${addKey} bulunamadı.` })
    }
  }

  async function submit() {
    setBusy(true)
    setMsg(null)
    try {
      const r = await api<{ submitted: number }>('POST', '/timesheet/submit', { week: start })
      setMsg({ ok: true, text: `${r.submitted} kayıt onaya gönderildi.` })
      load()
    } catch (err) {
      setMsg({ ok: false, text: explain(err) })
    } finally {
      setBusy(false)
    }
  }

  const days = Array.from({ length: 7 }, (_, i) => addDays(start, i))
  const open = sheet ? sheet.draft + sheet.rejected : 0

  return (
    <div className="page">
      <div className="inline-form ts-toolbar">
        <button className="chip" onClick={() => setWeek(addDays(start, -7))} aria-label="Önceki hafta">
          ‹
        </button>
        <input type="date" aria-label="Hafta" value={start} onChange={(e) => e.target.value && setWeek(e.target.value)} size={10} />
        <button className="chip" onClick={() => setWeek(addDays(start, 7))} aria-label="Sonraki hafta">
          ›
        </button>
        <button className="chip" onClick={() => setWeek(today)}>
          Bu hafta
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
          Haftayı onaya gönder
        </button>
      </div>
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      {sheet === null ? (
        <p className="muted">Yükleniyor…</p>
      ) : (
        <div className="ts-scroll">
          <table className="grid ts-grid">
            <thead>
              <tr>
                <th>İş</th>
                {days.map((d, i) => (
                  <th key={d} className={d === today ? 'num ts-today' : 'num'}>
                    {DAYS[i]} {d.slice(8)}.{d.slice(5, 7)}
                  </th>
                ))}
                <th className="num">Toplam</th>
                <th className="num" title="Size atanan planlı saat">
                  Plan
                </th>
                <th className="num" title="İşin kalan eforu (saat)">
                  Kalan
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.length === 0 && (
                <tr>
                  <td colSpan={11} className="muted">
                    Bu hafta için atanmış iş ya da kayıt yok. Aşağıdan iş anahtarıyla satır ekleyin.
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
                    {days.map((d) => {
                      const es = row.entries.filter((e) => e.date === d)
                      return (
                        <td key={d} className="num">
                          <Cell row={row} day={d} entries={es} onCommit={(entry, v) => setCell(row, d, entry, v)} />
                        </td>
                      )
                    })}
                    <td className="num">{total ? hours(total) : ''}</td>
                    <td className="num muted">{row.planned_hours != null ? hours(row.planned_hours) : ''}</td>
                    <td className="num">
                      <input
                        key={`${row.work_item_id}-${row.remaining_hours}`}
                        className="ts-input"
                        aria-label={`${row.key} kalan saat`}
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
                <th>Günlük toplam</th>
                {sheet.day_totals.map((t, i) => (
                  <th key={i} className={t > 8 ? 'num ts-over' : 'num'}>
                    {t ? hours(t) : ''}
                  </th>
                ))}
                <th className="num">{hours(sheet.total)}</th>
                <th colSpan={2} />
              </tr>
            </tfoot>
          </table>
        </div>
      )}
      {rows
        .flatMap((r) => r.entries)
        .filter((e) => e.status === 'rejected')
        .map((e) => (
          <p key={e.id} className="error small" role="alert">
            Reddedildi: {e.work_item_key} {e.date.slice(8)}.{e.date.slice(5, 7)}, {hours(e.hours)} saat{e.rejected_note ? ` (${e.rejected_note})` : ''}. Düzeltip yeniden gönderin ya da silin.
          </p>
        ))}
      <form className="inline-form" onSubmit={addRow}>
        <input aria-label="İş anahtarı" placeholder="İş anahtarı (ör. HPM-12)" value={addKey} size={22} onChange={(e) => setAddKey(e.target.value)} required />
        <button className="chip">Satır ekle</button>
        <span className="muted small">Hücreye saat yazıp çıkın; silmek için boşaltın. Onaydaki ve onaylanmış kayıtlar değiştirilemez. Reddedilen kayıt düzeltilince taslağa döner.</span>
      </form>
      <Approvals me={me} onDecided={load} />
    </div>
  )
}

// One day of one item. Several entries on the same day show as a read-only sum.
function Cell({ row, day, entries, onCommit }: { row: TimesheetRow; day: string; entries: TimeEntry[]; onCommit: (e: TimeEntry | undefined, v: string) => Promise<boolean> }) {
  const e = entries[0]
  const locked = !row.can_write || entries.length > 1 || (e && (e.status === 'submitted' || e.status === 'approved'))
  const title = e ? `${TIME_STATUS_LABELS[e.status]}${e.rejected_note ? ': ' + e.rejected_note : ''}${e.cost_amount != null ? ' · ' + money(e.cost_amount, e.currency ?? undefined) : ''}` : undefined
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
      disabled={!row.can_write}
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

// Entries waiting for the caller's decision, grouped by person.
function Approvals({ me, onDecided }: { me: Me; onDecided: () => void }) {
  const [items, setItems] = useState<TimeEntry[] | null>(null)
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const [note, setNote] = useState('')
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)

  const load = useCallback(() => {
    api<{ items: TimeEntry[] }>('GET', '/time-approvals')
      .then((r) => {
        setItems(r.items)
        setPicked(new Set())
      })
      .catch((e: unknown) => setMsg({ ok: false, text: explain(e) }))
  }, [])
  useEffect(load, [load])

  const manager = me.user.role === 'admin' || me.user.role === 'pmo'
  if (items === null || (items.length === 0 && !manager)) return null

  async function decide(action: 'approve' | 'reject') {
    setMsg(null)
    try {
      const r = await api<{ decided: number }>('POST', '/time-approvals', { ids: [...picked], action, note: action === 'reject' ? note : undefined })
      setMsg({ ok: true, text: `${r.decided} kayıt ${action === 'approve' ? 'onaylandı' : 'reddedildi'}.` })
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

  return (
    <section className="panel">
      <h2>Onay bekleyen zaman</h2>
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      {items.length === 0 ? (
        <p className="muted">Onayınızı bekleyen kayıt yok.</p>
      ) : (
        <>
          <div className="inline-form">
            <button className="primary" disabled={picked.size === 0} onClick={() => void decide('approve')}>
              Seçilenleri onayla
            </button>
            <input aria-label="Ret gerekçesi" placeholder="Ret gerekçesi" value={note} onChange={(e) => setNote(e.target.value)} />
            <button className="chip" disabled={picked.size === 0} onClick={() => void decide('reject')}>
              Reddet
            </button>
            <span className="muted small">{picked.size ? `${picked.size} kayıt, ${hours(total)} saat seçili` : ''}</span>
          </div>
          <table className="grid">
            <thead>
              <tr>
                <th />
                <th>Tarih</th>
                <th>İş</th>
                <th>Etkinlik</th>
                <th className="num">Saat</th>
                <th className="num">Maliyet</th>
                <th>Not</th>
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
                      <input type="checkbox" aria-label={`${p} tümünü seç`} checked={all} onChange={(e) => toggle(ids, e.target.checked)} />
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
                        <input type="checkbox" aria-label={`${e.work_item_key} ${e.date} seç`} checked={picked.has(e.id)} onChange={(ev) => toggle([e.id], ev.target.checked)} />
                      </td>
                      <td>{e.date}</td>
                      <td>
                        <span className="muted">{e.work_item_key}</span> {e.work_item_title}
                      </td>
                      <td>
                        {e.activity_type}
                        {e.billable ? '' : ' · faturalanmaz'}
                      </td>
                      <td className="num">{hours(e.hours)}</td>
                      <td className="num">{e.cost_amount != null ? money(e.cost_amount, e.currency ?? undefined) : <span className="muted" title="Bu gün için maliyet oranı yok">—</span>}</td>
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
