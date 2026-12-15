import { useState, type ChangeEvent } from 'react'
import { api } from './api'

type Result = { dry_run: boolean; items: number; dependencies: number; warnings: string[] }

// MS Project XML import (FR-1004): the file is checked first (dry run) and
// only written after the user confirms what will be created.
export default function MSProjectImport({ projectKey, onDone }: { projectKey: string; onDone: () => void }) {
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
      setError('Dosya 20 MB sınırını aşıyor.')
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
      const r = await api<Result>('POST', `/projects/${projectKey}/import/msproject`, { xml: text, dry_run: dryRun })
      if (dryRun) setCheck(r)
      else {
        setDone(`${r.items} iş ve ${r.dependencies} bağımlılık içe aktarıldı.`)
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
      MS Project:{' '}
      <label className="link msp-pick">
        İçe aktar (XML)
        <input type="file" accept=".xml,application/xml,text/xml" onChange={(e) => void pick(e)} hidden />
      </label>{' '}
      · <a href={`/api/v1/projects/${projectKey}/export/msproject`}>Dışa aktar</a>
      {busy && <span className="muted"> · kontrol ediliyor…</span>}
      {error && (
        <span className="error" role="alert">
          {' '}
          {error}
        </span>
      )}
      {done && <span className="info" role="status"> {done}</span>}
      {check && xml && (
        <span className="msp-check" role="dialog" aria-label="İçe aktarma önizlemesi">
          <span>
            <strong>{fileName}</strong>: {check.items} iş ve {check.dependencies} bağımlılık eklenecek.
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
              İçe aktar
            </button>{' '}
            <button className="link" onClick={() => setCheck(null)}>
              Vazgeç
            </button>
          </span>
        </span>
      )}
    </span>
  )
}
