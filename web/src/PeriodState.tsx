import type { TimePeriod } from './api'
import { t, locale } from './i18n'

// State of a month, shared by the organization's and the projects' month close.

function when(iso: string | null): string {
  return iso ? new Date(iso).toLocaleDateString(locale) : ''
}

export default function PeriodState({ p }: { p: TimePeriod }) {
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
