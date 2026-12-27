import { t } from './i18n'
import { download, type Sheet } from './xlsx'

// ExportButton downloads what the tab shows as an Excel file (ADR 0050).
export default function ExportButton({ name, sheets, disabled }: { name: string; sheets: () => Sheet[]; disabled?: boolean }) {
  return (
    <button type="button" className="chip tool" disabled={disabled} title={t('Ekrandaki veriyi Excel dosyası olarak indir')} onClick={() => download(name, sheets())}>
      <svg viewBox="0 0 16 16" aria-hidden="true">
        <path d="M8 2v8m0 0L5 7m3 3 3-3M3 13h10" />
      </svg>
      {t('Excel\'e aktar')}
    </button>
  )
}
