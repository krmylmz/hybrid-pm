import { ApiError } from './api'
import { t } from './i18n'

// Labels for help requests (ADR 0039), shared by the pool, the panel and the report.
export const URGENCY: Record<string, string> = { normal: t('Normal'), high: t('Yüksek'), blocker: t('Engelleyici') }
export const HELP_STATUS: Record<string, string> = { open: t('Bekliyor'), in_progress: t('Üstlenildi'), resolved: t('Çözüldü'), cancelled: t('Geri çekildi') }

export function helpError(err: unknown): string {
  if (err instanceof ApiError && err.code === 'help_request_open') return t('Bu iş için zaten açık bir yardım talebiniz var.')
  if (err instanceof ApiError && err.code === 'help_request_closed') return t('Bu talep kapanmış.')
  return err instanceof Error ? err.message : String(err)
}
