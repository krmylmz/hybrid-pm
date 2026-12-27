import { useEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { api, type Me } from './api'
import { lang, locale, t } from './i18n'
import { MARGIN_MM, pageSize, type Paper, type PrintOptions } from './print'

// Print layouts (ADR 0050). PrintDialog is a full-screen preview with the
// paper settings, a title and a note; the browser's own print dialog makes
// the paper or the PDF. Printing hides everything but the sheets, always in
// the light colours whatever the user's theme.

export type PrintHead = { org: string; by: string; at: string }

export default function PrintDialog({ title, extra, onClose, children }: {
  title: string
  extra?: ReactNode // more settings in the bar
  onClose: () => void
  children: (o: PrintOptions, head: PrintHead) => ReactNode
}) {
  const [o, setO] = useState<PrintOptions>({ paper: 'A4', landscape: true, title, note: '' })
  const [me, setMe] = useState<Me | null>(null)
  const [at] = useState(() => new Date().toLocaleString(locale, { dateStyle: 'short', timeStyle: 'short' }))
  const root = useRef<HTMLDivElement>(null)

  useEffect(() => {
    api<Me>('GET', '/auth/me')
      .then(setMe)
      .catch(() => setMe(null))
  }, [])
  useEffect(() => {
    const before = document.activeElement as HTMLElement | null
    root.current?.focus()
    document.body.classList.add('printing')
    return () => {
      document.body.classList.remove('printing')
      before?.focus()
    }
  }, [])

  // The browser suggests the document title as the PDF's file name.
  function print() {
    const was = document.title
    document.title = o.title || title
    window.print()
    document.title = was
  }

  const { width } = pageSize(o)
  return createPortal(
    <div className="print-root" role="dialog" aria-modal="true" aria-label={t('Yazdırma önizlemesi')} tabIndex={-1} ref={root} onKeyDown={(e) => e.key === 'Escape' && onClose()}>
      <style>{`@page { size: ${o.paper} ${o.landscape ? 'landscape' : 'portrait'}; margin: ${MARGIN_MM}mm; }`}</style>
      <div className="print-bar">
        <label>
          {t('Kağıt')}
          <select value={o.paper} onChange={(e) => setO({ ...o, paper: e.target.value as Paper })}>
            <option value="A4">A4</option>
            <option value="A3">A3</option>
          </select>
        </label>
        <label>
          {t('Yön')}
          <select value={o.landscape ? 'l' : 'p'} onChange={(e) => setO({ ...o, landscape: e.target.value === 'l' })}>
            <option value="l">{t('Yatay')}</option>
            <option value="p">{t('Dikey')}</option>
          </select>
        </label>
        {extra}
        <label className="grow">
          {t('Başlık')}
          <input value={o.title} maxLength={120} onChange={(e) => setO({ ...o, title: e.target.value })} />
        </label>
        <label className="grow">
          {t('Not')}
          <input value={o.note} maxLength={200} placeholder={t('isteğe bağlı, başlığın altında görünür')} onChange={(e) => setO({ ...o, note: e.target.value })} />
        </label>
        <span className="print-actions">
          <button className="primary" onClick={print}>
            {t('Yazdır / PDF')}
          </button>
          <button className="chip" onClick={onClose}>
            {t('Kapat')}
          </button>
        </span>
      </div>
      <div className="print-stage">
        <div className="print-sheets" lang={lang} style={{ width }}>
          {children(o, { org: me?.tenant.name ?? '', by: me?.user.display_name ?? '', at })}
        </div>
      </div>
    </div>,
    document.body,
  )
}

// PrintHeader is the letterhead every printout starts with.
export function PrintHeader({ o, head, subtitle, right }: { o: PrintOptions; head: PrintHead; subtitle?: string; right?: ReactNode }) {
  return (
    <header className="print-header">
      <div>
        <div className="print-org">{head.org}</div>
        <h1>{o.title}</h1>
        {subtitle && <div className="print-sub">{subtitle}</div>}
        {o.note && <div className="print-note">{o.note}</div>}
      </div>
      <div className="print-meta">
        {right}
        <div>{t('{at} · {by}', { at: head.at, by: head.by })}</div>
      </div>
    </header>
  )
}

export function PrintButton({ onClick, disabled }: { onClick: () => void; disabled?: boolean }) {
  return (
    <button type="button" className="chip tool" disabled={disabled} title={t('Yazdırma önizlemesini aç (PDF olarak da kaydedilir)')} onClick={onClick}>
      <svg viewBox="0 0 16 16" aria-hidden="true">
        <path d="M4.5 6V2h7v4M4.5 12H2.5V6h11v6h-2M4.5 9.5h7V14h-7z" />
      </svg>
      {t('Yazdır')}
    </button>
  )
}

// PrintReport is the print button of a report plus its layout: the
// letterhead, then the report itself flowing over as many pages as it needs
// (table headers repeat, cards and rows are not split).
export function PrintReport({ title, subtitle, disabled, children }: { title: string; subtitle?: string; disabled?: boolean; children: ReactNode }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <PrintButton disabled={disabled} onClick={() => setOpen(true)} />
      {open && (
        <PrintDialog title={title} onClose={() => setOpen(false)}>
          {(o, head) => (
            <article className="print-page print-flow">
              <style>{`@page { @bottom-right { content: counter(page) " / " counter(pages); font: 8pt sans-serif; color: #5f6673; } }`}</style>
              <PrintHeader o={o} head={head} subtitle={subtitle} />
              {children}
            </article>
          )}
        </PrintDialog>
      )}
    </>
  )
}
