import { useState, type ChangeEvent } from 'react'
import { api } from './api'
import { t } from './i18n'

type Result = { dry_run: boolean; items: number; dependencies: number; warnings: string[] }

const KINDS = {
  msproject: { label: t('MS Project'), pick: t('İçe aktar (XML)'), accept: '.xml,application/xml,text/xml', field: 'xml', exportLink: true },
  jira: { label: t('Jira'), pick: t('İçe aktar (CSV)'), accept: '.csv,text/csv', field: 'csv', exportLink: false },
}

// File imports: MS Project XML (FR-1004) and Jira CSV (FR-1005). The file is
// checked first (dry run) and only written after the user confirms what will
// be created.
export default function FileImport({ kind, projectKey, onDone }: { kind: keyof typeof KINDS; projectKey: string; onDone: () => void }) {
  const k = KINDS[kind]
  const [xml, setXml] = useState<string | null>(null)
  const [fileName, setFileName] = useState('')
  const [check, setCheck] = useState<Result | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [done, setDone] = useState<string | null>(null)

  async function pick(e: ChangeEvent<HTMLInputElement>) {
    const f = e.target.files?.[0]
    e.target.value = ''
    if (!f) return
    setError(null)
    setDone(null)
    setCheck(null)
    if (f.size > 20 << 20) {
      setError(t('Dosya 20 MB sınırını aşıyor.'))
      return
    }
    const text = await f.text()
    setXml(text)
    setFileName(f.name)
    await run(text, true)
  }

  async function run(text: string, dryRun: boolean) {
    setBusy(true)
    setError(null)
    try {
      const r = await api<Result>('POST', `/projects/${projectKey}/import/${kind}`, { [k.field]: text, dry_run: dryRun })
      if (dryRun) setCheck(r)
      else {
        setDone(t('{items} iş ve {dependencies} bağımlılık içe aktarıldı.', { items: r.items, dependencies: r.dependencies }))
        setCheck(null)
        setXml(null)
        onDone()
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
      if (!dryRun) setCheck(null)
    } finally {
      setBusy(false)
    }
  }

  return (
    <span className="msp">
      {k.label}:{' '}
      <label className="link msp-pick">
        {k.pick}
        <input type="file" accept={k.accept} onChange={(e) => void pick(e)} hidden />
      </label>
      {k.exportLink && (
        <>
          {' '}
          · <a href={`/api/v1/projects/${projectKey}/export/${kind}`}>{t('Dışa aktar')}</a>
        </>
      )}
      {busy && <span className="muted">{' '}{t('· kontrol ediliyor…')}</span>}
      {error && (
        <span className="error" role="alert">
          {' '}
          {error}
        </span>
      )}
      {done && <span className="info" role="status"> {done}</span>}
      {check && xml && (
        <span className="msp-check" role="dialog" aria-label={t('İçe aktarma önizlemesi')}>
          <span>
            <strong>{fileName}</strong>{t(': {items} iş ve {dependencies} bağımlılık eklenecek.', { items: check.items, dependencies: check.dependencies })}
          </span>
          {check.warnings.length > 0 && (
            <ul>
              {check.warnings.map((w) => (
                <li key={w}>{w}</li>
              ))}
            </ul>
          )}
          <span>
            <button className="primary" disabled={busy} onClick={() => void run(xml, false)}>
              {t('İçe aktar')}
            </button>{' '}
            <button className="link" onClick={() => setCheck(null)}>
              {t('Vazgeç')}
            </button>
          </span>
        </span>
      )}
    </span>
  )
}
