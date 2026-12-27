import { ApiError, type ApprovalStep } from './api'
import { t } from './i18n'

// Names of the approval steps (ADR 0055).
export const STEP: Record<ApprovalStep, string> = {
  time: t('Zaman onayı'),
  overtime: t('Fazla mesai onayı'),
  budget_define: t('Bütçe tanımlama'),
  budget_increase: t('Bütçe artırma'),
  budget_decrease: t('Bütçe azaltma'),
  billing: t('Hakediş onayı'),
  period: t('Dönem kapama'),
}

// explainBudget words the errors of a budget change.
export function explainBudget(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.code === 'budget_change_pending') return t('Bu kalemin onay bekleyen bir değişikliği var; önce onu geri çekin ya da sonuçlanmasını bekleyin.')
    if (err.code === 'budget_change_decided') return t('Bu değişiklik zaten sonuçlandı.')
    if (err.code === 'budget_line_gone') return t('Bütçe kalemi artık yok; değişikliği reddedin.')
    if (err.field === 'note') return t('Reddetmek için bir gerekçe yazın.')
    if (err.status === 403) return t('Bu işlem için yetkiniz yok.')
  }
  return err instanceof Error ? err.message : String(err)
}
