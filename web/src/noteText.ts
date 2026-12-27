import type { AppNotification } from './api'
import { t, num, fixed, pct, dmy, colName } from './i18n'

// Notification wording (ADR 0042): system-made notifications carry params
// and are worded here in the reader's language; the stored title / body are
// the fallback (old rows, user-written text such as comments).

const LEVEL: Record<string, string> = { amber: t('Uyarı eşiği'), red: t('Alarm eşiği') }

function s(p: Record<string, unknown>, k: string): string {
  const v = p[k]
  return typeof v === 'string' ? v : ''
}

function n(p: Record<string, unknown>, k: string): number {
  const v = p[k]
  return typeof v === 'number' ? v : 0
}

// legacyTime words old rows' "2 × 13.5 h" time summaries.
function legacyTime(x: AppNotification): string {
  const m = /^(\d+) × ([\d.]+) h$/.exec(x.body ?? '')
  if (!m || !x.kind.startsWith('time_')) return x.body ?? ''
  return t('{n} kayıt · {hours} saat', { n: m[1], hours: num(Number(m[2])) })
}

export function noteText(x: AppNotification): { title: string; body: string } {
  const p = x.params
  if (!p) return { title: x.title, body: legacyTime(x) }
  switch (x.kind) {
    case 'status':
      return { title: x.title, body: `${colName(s(p, 'from'))} → ${colName(s(p, 'to'))}` }
    case 'deadline_soon':
      return { title: x.title, body: t('Son tarih: {date}', { date: dmy(s(p, 'date')) }) }
    case 'milestone_soon':
      return { title: x.title, body: t('Tarih: {date}', { date: dmy(s(p, 'date')) }) }
    case 'budget_threshold':
      return { title: x.title, body: t('{level}: bütçenin {pct} kadarı kullanıldı (eşik {threshold})', { level: LEVEL[s(p, 'level')] ?? s(p, 'level'), pct: pct(num(n(p, 'pct'))), threshold: pct(num(n(p, 'threshold'))) }) }
    case 'time_submitted':
      return {
        title: `${s(p, 'who')} · ${s(p, 'project')} · ${dmy(s(p, 'from'))}–${dmy(s(p, 'to'))}`,
        body: t('{n} kayıt · {hours} saat', { n: n(p, 'entries'), hours: num(n(p, 'hours')) }),
      }
    case 'time_approved':
      return { title: x.title, body: t('{n} kayıt · {hours} saat', { n: n(p, 'entries'), hours: num(n(p, 'hours')) }) }
    case 'trip_proposed':
    case 'trip_accepted':
    case 'trip_activated':
    case 'trip_cancelled':
      return { title: x.title, body: `${s(p, 'place')} · ${dmy(s(p, 'from'))}–${dmy(s(p, 'to'))}` }
    case 'budget_requested':
    case 'budget_approved':
    case 'budget_rejected': {
      if (x.kind === 'budget_rejected' && s(p, 'reason')) return { title: x.title, body: s(p, 'reason') }
      const from = 'from' in p ? `${fixed(n(p, 'from'))} ${s(p, 'from_currency')}` : ''
      const to = 'to' in p ? `${fixed(n(p, 'to'))} ${s(p, 'currency')}` : ''
      if (!from) return { title: x.title, body: t('Yeni kalem: {to}', { to }) }
      if (!to) return { title: x.title, body: x.kind === 'budget_approved' ? t('Kalem silindi: {from}', { from }) : t('Kalem silinecek: {from}', { from }) }
      return { title: x.title, body: `${from} → ${to}` }
    }
    case 'billing_due':
      return { title: x.title, body: t('Hakediş tarihi: {date}', { date: dmy(s(p, 'date')) }) }
    case 'time_rejected':
      return { title: `${s(p, 'item')} · ${dmy(s(p, 'date'))}`, body: x.body ?? '' }
  }
  return { title: x.title, body: x.body ?? '' }
}
