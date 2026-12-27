import { useEffect, useState } from 'react'
import { api, type HelpRequest } from '../api'
import { num, t, dmy } from '../i18n'
import { BarList, ColumnChart, Donut, Tiles } from '../charts'
import ExportButton from '../ExportButton'
import { PrintReport } from '../PrintDialog'
import { sheet } from '../xlsx'
import { HELP_STATUS, URGENCY } from '../helpText'

// Help requests (ADR 0039): how often hands go up, how fast they are taken
// and resolved, and where. Computed in the browser from the pool list.

function daysAgo(n: number): string {
  const d = new Date(Date.now() - n * 86400000)
  return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 10)
}

function weekOf(iso: string): string {
  const d = new Date(iso)
  d.setHours(0, 0, 0, 0)
  d.setDate(d.getDate() - ((d.getDay() + 6) % 7))
  return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 10)
}

function hours(a: string, b: string): number {
  return (new Date(b).getTime() - new Date(a).getTime()) / 3600000
}

function median(xs: number[]): number | null {
  if (xs.length === 0) return null
  const s = [...xs].sort((a, b) => a - b)
  const m = Math.floor(s.length / 2)
  return s.length % 2 ? s[m] : (s[m - 1] + s[m]) / 2
}

function dur(h: number | null): string {
  if (h === null) return '—'
  if (h < 1) return t('{n} dk', { n: Math.max(1, Math.round(h * 60)) })
  if (h < 48) return t('{n} sa', { n: num(h, 1) })
  return t('{n} gün', { n: num(h / 24, 1) })
}


export default function HelpReport() {
  const [days, setDays] = useState(90)
  const [now] = useState(() => new Date())
  const [items, setItems] = useState<HelpRequest[] | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    api<{ items: HelpRequest[] }>('GET', `/help-requests?status=all&since=${daysAgo(days)}`)
      .then((r) => {
        setItems(r.items)
        setError(null)
      })
      .catch((e: Error) => setError(e.message))
  }, [days])

  const xs = items ?? []
  const active = xs.filter((x) => x.status === 'open' || x.status === 'in_progress')
  const resolved = xs.filter((x) => x.status === 'resolved')
  const toTake = median(xs.filter((x) => x.taken_at).map((x) => hours(x.created_at, x.taken_at!)))
  const toResolve = median(resolved.map((x) => hours(x.created_at, x.closed_at!)))
  // Weekly raised vs resolved.
  const weeks: string[] = []
  for (let d = new Date(weekOf(daysAgo(days))); d <= now; d.setDate(d.getDate() + 7)) weeks.push(weekOf(d.toISOString()))
  const raised = weeks.map((w) => xs.filter((x) => weekOf(x.created_at) === w).length)
  const closed = weeks.map((w) => resolved.filter((x) => weekOf(x.closed_at!) === w).length)
  const byProject = new Map<string, { label: string; open: number; done: number }>()
  for (const x of xs) {
    const p = byProject.get(x.project_key) ?? { label: `${x.project_key} · ${x.project_name}`, open: 0, done: 0 }
    if (x.status === 'open' || x.status === 'in_progress') p.open++
    else if (x.status === 'resolved') p.done++
    byProject.set(x.project_key, p)
  }
  const byPerson = new Map<string, number>()
  for (const x of resolved) if (x.helper) byPerson.set(x.helper, (byPerson.get(x.helper) ?? 0) + 1)

  const body = items && xs.length > 0 && (
    <div className="viz">
      <Tiles
        items={[
          { k: t('Talep'), v: xs.length },
          { k: t('Açık'), v: active.length, tone: active.some((x) => x.urgency === 'blocker') ? 'red' : active.length ? 'amber' : undefined },
          { k: t('Çözülen'), v: resolved.length },
          { k: t('Üstlenme süresi (medyan)'), v: dur(toTake) },
          { k: t('Çözüm süresi (medyan)'), v: dur(toResolve) },
        ]}
      />
      <div className="viz-card">
        <h3>{t('Haftalık açılan ve çözülen')}</h3>
        <ColumnChart
          label={t('Haftalık açılan ve çözülen yardım talepleri')}
          categories={weeks}
          catLabel={(c) => dmy(c).slice(0, 5)}
          series={[
            { key: 'raised', label: t('Açılan'), color: 'var(--series-2)' },
            { key: 'resolved', label: t('Çözülen'), color: 'var(--series-3)' },
          ]}
          values={[raised, closed]}
          integer
          format={(v) => num(v, 0)}
        />
      </div>
      <div className="viz-grid" style={{ marginTop: 16 }}>
        <div className="viz-card">
          <h3>{t('Proje bazında')}</h3>
          <BarList
            label={t('Proje bazında yardım talepleri')}
            series={[
              { key: 'open', label: t('Açık'), color: 'var(--series-2)' },
              { key: 'done', label: t('Çözülen'), color: 'var(--series-3)' },
            ]}
            stacked
            format={(v) => num(v, 0)}
            rows={[...byProject.entries()].sort((a, b) => b[1].open + b[1].done - a[1].open - a[1].done).map(([k, p]) => ({ key: k, label: p.label, values: [p.open, p.done] }))}
          />
        </div>
        <div className="viz-card">
          <h3>{t('Aciliyet')}</h3>
          <Donut
            label={t('Aciliyete göre talepler')}
            format={(v) => num(v, 0)}
            parts={[
              { key: 'normal', label: URGENCY.normal, value: xs.filter((x) => x.urgency === 'normal').length, color: 'var(--series-1)' },
              { key: 'high', label: URGENCY.high, value: xs.filter((x) => x.urgency === 'high').length, color: 'var(--series-4)' },
              { key: 'blocker', label: URGENCY.blocker, value: xs.filter((x) => x.urgency === 'blocker').length, color: 'var(--series-2)' },
            ]}
          />
        </div>
        {byPerson.size > 0 && (
          <div className="viz-card">
            <h3>{t('En çok yardım edenler')}</h3>
            <BarList
              label={t('Kişi bazında çözülen yardım talebi')}
              series={[{ key: 'n', label: t('Çözülen'), color: 'var(--series-3)' }]}
              format={(v) => num(v, 0)}
              rows={[...byPerson.entries()].sort((a, b) => b[1] - a[1]).slice(0, 10).map(([k, n]) => ({ key: k, label: k, values: [n] }))}
            />
          </div>
        )}
      </div>
    </div>
  )
  const exportSheets = () => [
    sheet(t('Yardım talepleri'), [
      { label: t('Proje'), width: 30, value: (x) => `${x.project_key} · ${x.project_name}` },
      { label: t('Anahtar'), width: 12, value: (x) => x.work_item_key },
      { label: t('İş'), width: 40, value: (x) => x.work_item_title },
      { label: t('Talep'), width: 60, value: (x) => x.message },
      { label: t('Aciliyet'), value: (x) => URGENCY[x.urgency] },
      { label: t('Durum'), value: (x) => HELP_STATUS[x.status] },
      { label: t('İsteyen'), width: 24, value: (x) => x.requester },
      { label: t('Yardım eden'), width: 24, value: (x) => x.helper },
      { label: t('Açılış'), kind: 'date', value: (x) => x.created_at },
      { label: t('Kapanış'), kind: 'date', value: (x) => x.closed_at },
      { label: t('Üstlenme süresi (sa)'), kind: 'num', width: 20, value: (x) => (x.taken_at ? Math.round(hours(x.created_at, x.taken_at) * 10) / 10 : null) },
      { label: t('Çözüm süresi (sa)'), kind: 'num', width: 20, value: (x) => (x.status === 'resolved' ? Math.round(hours(x.created_at, x.closed_at!) * 10) / 10 : null) },
      { label: t('Çözüm'), width: 40, value: (x) => x.resolution },
      { label: t('Yorum sayısı'), kind: 'int', value: (x) => x.comments },
    ], xs),
  ]

  return (
    <section>
      <div className="inline-form">
        <select aria-label={t('Dönem')} value={days} onChange={(e) => setDays(Number(e.target.value))}>
          {[30, 90, 180, 365].map((d) => (
            <option key={d} value={d}>
              {t('Son {days} gün', { days: d })}
            </option>
          ))}
        </select>
        <span className="tools">
          <ExportButton name={t('yardim-talepleri')} disabled={xs.length === 0} sheets={exportSheets} />
          <PrintReport title={t('Yardım talepleri raporu')} subtitle={t('Son {days} gün', { days })} disabled={xs.length === 0}>
            {body}
          </PrintReport>
        </span>
      </div>
      {error && <p className="error">{error}</p>}
      {items && xs.length === 0 && <p className="muted">{t('Bu dönemde yardım talebi yok.')}</p>}
      {body}
    </section>
  )
}
