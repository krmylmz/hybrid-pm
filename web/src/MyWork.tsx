import { useCallback, useEffect, useState } from 'react'
import { can, api, ApiError, type DueBucket, type Me, type MyWork as MyWorkData, type MyWorkItem } from './api'
import Leaves from './Leaves'
import MyTrips from './MyTrips'
import Approvals from './Approvals'
import Timesheet from './Timesheet'
import type { MyWorkTab } from './nav'
import WorkItemPanel from './WorkItemPanel'
import { t, locale, dmy, colName } from './i18n'

// "İşlerim" (FR-502, FR-504, ADR 0023): the caller's items from every project,
// grouped by due date, with planned / spent / remaining effort, quick time
// entry and a start / stop timer. The weekly timesheet is the second tab.

const BUCKETS: { id: DueBucket; label: string }[] = [
  { id: 'overdue', label: t('Gecikmiş') },
  { id: 'today', label: t('Bugün') },
  { id: 'this_week', label: t('Bu hafta') },
  { id: 'later', label: t('Daha sonra') },
  { id: 'none', label: t('Tarihsiz') },
]

const TIMER_KEY = 'hpm.timer'
type Timer = { key: string; started: number }

function localToday(): string {
  const d = new Date()
  return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 10)
}

function h(v: number | null | undefined): string {
  return v == null ? '—' : v.toLocaleString(locale, { maximumFractionDigits: 2 })
}

function readTimer(): Timer | null {
  try {
    const tm = JSON.parse(localStorage.getItem(TIMER_KEY) ?? 'null') as Timer | null
    return tm && typeof tm.key === 'string' && typeof tm.started === 'number' ? tm : null
  } catch {
    return null
  }
}

function elapsed(ms: number): string {
  const m = Math.floor(ms / 60000)
  return `${Math.floor(m / 60)}:${String(m % 60).padStart(2, '0')}`
}

export default function MyWork({ me, initialTab, pending, onPendingChanged }: { me: Me; initialTab?: MyWorkTab; pending: number; onPendingChanged: () => void }) {
  const [tab, setTab] = useState<MyWorkTab>(initialTab ?? 'list')
  // Approvers need not log time themselves.
  const approves = can(me, 'data.write')
  return (
    <div className="page">
      <div className="tabs" role="tablist">
        <button role="tab" aria-selected={tab === 'list'} className={tab === 'list' ? 'active' : ''} onClick={() => setTab('list')}>
          {t('İşlerim')}
        </button>
        <button role="tab" aria-selected={tab === 'sheet'} className={tab === 'sheet' ? 'active' : ''} onClick={() => setTab('sheet')}>
          {t('Zaman çizelgesi')}
        </button>
        {approves && (
          <button role="tab" aria-selected={tab === 'approvals'} className={tab === 'approvals' ? 'active' : ''} onClick={() => setTab('approvals')} title={t('Onayınızı bekleyen zaman, bütçe değişiklikleri ve hakedişler')}>
            {t('Onaylar')}
            {pending > 0 && <span className="badge">{pending}</span>}
          </button>
        )}
        <button role="tab" aria-selected={tab === 'leave'} className={tab === 'leave' ? 'active' : ''} onClick={() => setTab('leave')}>
          {t('İzinlerim')}
        </button>
        <button role="tab" aria-selected={tab === 'trips'} className={tab === 'trips' ? 'active' : ''} onClick={() => setTab('trips')}>
          {t('Seyahatlerim')}
        </button>
      </div>
      {tab === 'list' ? <MyWorkList /> : tab === 'sheet' ? <Timesheet /> : tab === 'approvals' ? <Approvals onDecided={onPendingChanged} /> : tab === 'trips' ? <MyTrips /> : <Leaves mine />}
    </div>
  )
}

function MyWorkList() {
  const [today] = useState(localToday)
  const [data, setData] = useState<MyWorkData | null>(null)
  const [withDone, setWithDone] = useState(false)
  const [open, setOpen] = useState<MyWorkItem | null>(null)
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [timer, setTimer] = useState<Timer | null>(readTimer)
  const [now, setNow] = useState(() => Date.now())
  const [prefill, setPrefill] = useState<Record<string, string>>({})

  const load = useCallback(() => {
    api<MyWorkData>('GET', `/my-work?today=${today}${withDone ? '&done=true' : ''}`)
      .then(setData)
      .catch((e: Error) => setMsg({ ok: false, text: e.message }))
  }, [today, withDone])
  useEffect(load, [load])
  useEffect(() => {
    if (!timer) return
    const id = window.setInterval(() => setNow(Date.now()), 15000)
    return () => window.clearInterval(id)
  }, [timer])

  function startTimer(it: MyWorkItem) {
    const tm = { key: it.key, started: Date.now() }
    localStorage.setItem(TIMER_KEY, JSON.stringify(tm))
    setTimer(tm)
    setNow(Date.now())
    setMsg({ ok: true, text: t('{key} için zamanlayıcı başladı.', { key: it.key }) })
  }

  function stopTimer() {
    if (!timer) return
    const hrs = Math.max(0.25, Math.round((Date.now() - timer.started) / 900000) / 4)
    localStorage.removeItem(TIMER_KEY)
    setPrefill((p) => ({ ...p, [timer.key]: String(hrs) }))
    setMsg({ ok: true, text: t('{key}: {hrs} saat (çeyrek saate yuvarlandı). Kaydetmek için Ekle\'ye basın.', { key: timer.key, hrs: h(hrs) }) })
    setTimer(null)
  }

  async function log(it: MyWorkItem, raw: string, remaining: string): Promise<boolean> {
    const v = Number(raw.replace(',', '.'))
    if (!raw.trim() || Number.isNaN(v) || v <= 0 || v > 24) {
      setMsg({ ok: false, text: t('Saat 0’dan büyük ve en fazla 24 olmalı.') })
      return false
    }
    setMsg(null)
    try {
      await api('POST', '/time-entries', { work_item: it.key, date: today, hours: v })
      if (remaining.trim() !== '') {
        const r = Number(remaining.replace(',', '.'))
        if (Number.isNaN(r) || r < 0) throw new Error(t('Kalan saat 0 ya da daha büyük bir sayı olmalı.'))
        await api('PATCH', `/work-items/${it.key}`, { remaining_hours: r })
      }
      setMsg({ ok: true, text: t('{key}: bugüne {v} saat taslak olarak girildi.', { key: it.key, v: h(v) }) })
      setPrefill((p) => ({ ...p, [it.key]: '' }))
      load()
      return true
    } catch (e) {
      const text = e instanceof ApiError && e.field === 'hours' ? t('Bir günde en fazla 24 saat girilebilir.') : e instanceof Error ? e.message : String(e)
      setMsg({ ok: false, text })
      return false
    }
  }

  if (!data) return msg ? <p className="error">{msg.text}</p> : <p className="muted">{t('Yükleniyor…')}</p>

  return (
    <section>
      <div className="mw-summary">
        {BUCKETS.slice(0, 3).map((b) => (
          <span key={b.id} className={`mw-count mw-${b.id}`}>
            {b.label}: <strong>{data.counts[b.id]}</strong>
          </span>
        ))}
        <span className="muted">
          {t('Planlanan {planned_hours} s · Harcanan {spent_hours} s · Kalan {remaining_hours} s', { planned_hours: h(data.planned_hours), spent_hours: h(data.spent_hours), remaining_hours: h(data.remaining_hours) })}
        </span>
        <label className="small">
          <input type="checkbox" checked={withDone} onChange={(e) => setWithDone(e.target.checked)} />{' '}{t('Bitenleri göster')}
        </label>
      </div>
      {timer && (
        <p className="info mw-timer" role="status">
          ⏱ {timer.key} · {elapsed(now - timer.started)}{' '}
          <button className="chip" onClick={stopTimer}>
            {t('Durdur')}
          </button>
        </p>
      )}
      {msg && (
        <p className={msg.ok ? 'info' : 'error'} role={msg.ok ? 'status' : 'alert'}>
          {msg.text}
        </p>
      )}
      {data.items.length === 0 ? (
        <p className="muted">{t('Size atanmış açık iş yok. İşler, atanan kişi siz olduğunda ya da kaynağınıza planlandığında burada görünür.')}</p>
      ) : (
        <table className="grid mw-table">
          <thead>
            <tr>
              <th>{t('İş')}</th>
              <th>{t('Proje')}</th>
              <th>{t('Durum')}</th>
              <th>{t('Bitiş')}</th>
              <th className="num" title={t('Size planlanan saat')}>
                {t('Planlanan')}
              </th>
              <th className="num" title={t('Sizin girdiğiniz saat (bugün)')}>
                {t('Harcanan')}
              </th>
              <th className="num">{t('Kalan')}</th>
              <th>{t('Hızlı efor girişi (bugün)')}</th>
            </tr>
          </thead>
          {BUCKETS.filter((b) => data.items.some((i) => i.due_bucket === b.id)).map((b) => (
            <tbody key={b.id}>
              <tr className="mw-group">
                <td colSpan={8}>
                  <strong className={`mw-${b.id}`}>{b.label}</strong> <span className="muted">({data.items.filter((i) => i.due_bucket === b.id).length})</span>
                </td>
              </tr>
              {data.items
                .filter((i) => i.due_bucket === b.id)
                .map((it) => (
                  <Row key={`${it.id}:${prefill[it.key] ?? ''}`} it={it} timer={timer} prefill={prefill[it.key]} onOpen={() => setOpen(it)} onStart={() => startTimer(it)} onStop={stopTimer} onLog={log} />
                ))}
            </tbody>
          ))}
        </table>
      )}
      {open && <WorkItemPanel key={open.key} itemRef={open.key} projectKey={open.project_key} canWrite={open.can_write} onClose={() => setOpen(null)} onChanged={load} />}
    </section>
  )
}

function Row({ it, timer, prefill, onOpen, onStart, onStop, onLog }: { it: MyWorkItem; timer: Timer | null; prefill?: string; onOpen: () => void; onStart: () => void; onStop: () => void; onLog: (it: MyWorkItem, hours: string, remaining: string) => Promise<boolean> }) {
  // A new prefill (timer stopped) remounts the row through its key.
  const [hours, setHours] = useState(prefill ?? '')
  const [remaining, setRemaining] = useState('')
  const running = timer?.key === it.key
  return (
    <tr className={it.done ? 'muted' : ''}>
      <td>
        <span className="muted">{it.key}</span>{' '}
        <button className="link" onClick={onOpen}>
          {it.title}
        </button>
        {!it.assigned_to_me && <span className="muted small" title={t('Kaynağınıza planlanmış')}>{' '}{t('· planlı')}</span>}
      </td>
      <td title={it.project_name}>{it.project_key}</td>
      <td>{colName(it.status_name)}</td>
      <td className={`mw-${it.due_bucket}`} title={it.deadline ? t('Son tarih') : it.finish_date ? t('Planlanan bitiş') : undefined}>
        {dmy(it.due)}
        {it.deadline ? ' ⚑' : ''}
      </td>
      <td className="num">{h(it.my_planned_hours ?? it.estimate_hours)}</td>
      <td className="num">
        {h(it.my_spent_hours)}
        {it.my_spent_today > 0 && <span className="muted small"> ({h(it.my_spent_today)})</span>}
      </td>
      <td className="num" title={it.remaining_estimated ? t('Tahmin − harcanan') : undefined}>
        {h(it.remaining_hours)}
        {it.remaining_estimated ? '*' : ''}
      </td>
      <td>
        {it.can_write && !it.done ? (
          <form
            className="mw-entry"
            onSubmit={(e) => {
              e.preventDefault()
              void onLog(it, hours, remaining).then((ok) => {
                if (ok) {
                  setHours('')
                  setRemaining('')
                }
              })
            }}
          >
            <input aria-label={t('{key} saat', { key: it.key })} placeholder={t('Saat')} inputMode="decimal" size={4} value={hours} onChange={(e) => setHours(e.target.value)} />
            <input aria-label={t('{key} kalan', { key: it.key })} placeholder={t('Kalan')} inputMode="decimal" size={6} value={remaining} onChange={(e) => setRemaining(e.target.value)} title={t('İsteğe bağlı: yeni kalan saat')} />
            <button className="chip">{t('Ekle')}</button>
            {running ? (
              <button type="button" className="chip active" onClick={onStop} title={t('Zamanlayıcıyı durdur')} aria-label={t('{key} zamanlayıcıyı durdur', { key: it.key })}>
                ■
              </button>
            ) : (
              <button type="button" className="chip" onClick={onStart} disabled={timer !== null} aria-label={t('{key} zamanlayıcıyı başlat', { key: it.key })} title={timer ? t('Başka bir zamanlayıcı çalışıyor') : t('Zamanlayıcıyı başlat')}>
                ▶
              </button>
            )}
          </form>
        ) : (
          <span className="muted small">{it.done ? t('Bitti') : t('Salt okunur')}</span>
        )}
      </td>
    </tr>
  )
}
