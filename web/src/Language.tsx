import { useState } from 'react'
import { api } from './api'
import { lang, setLang, t, type Lang } from './i18n'

const NAMES: Record<Lang, string> = { tr: 'Türkçe', en: 'English' }

// Language choice (phase 3 multilingual UI). Signed in, it is saved on the user (also used
// for e-mails); on the sign-in screen it only lives in this browser.
export default function Language({ signedIn }: { signedIn: boolean }) {
  const [error, setError] = useState<string | null>(null)

  async function pick(l: Lang) {
    setError(null)
    try {
      if (signedIn) await api('PATCH', '/auth/me', { locale: l })
      setLang(l)
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }

  if (!signedIn)
    return (
      <p className="small lang-switch">
        {(Object.keys(NAMES) as Lang[]).map((l, i) => (
          <span key={l}>
            {i > 0 && ' · '}
            {l === lang ? <strong>{NAMES[l]}</strong> : <button type="button" className="link" lang={l} onClick={() => void pick(l)}>{NAMES[l]}</button>}
          </span>
        ))}
      </p>
    )
  return (
    <div className="card settings-card">
      <h2>{t('Dil')}</h2>
      <label>
        {t('Arayüz ve e-posta dili')}
        <select value={lang} onChange={(e) => void pick(e.target.value as Lang)}>
          {(Object.keys(NAMES) as Lang[]).map((l) => (
            <option key={l} value={l}>
              {NAMES[l]}
            </option>
          ))}
        </select>
      </label>
      {error && <p className="error" role="alert">{error}</p>}
    </div>
  )
}
