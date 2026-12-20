import { useState } from 'react'
import { api, type Me } from './api'
import { t } from './i18n'
import { THEMES, applyTheme } from './themes'

// Theme picker for Settings > Profile (palettes in index.css, helpers in themes.ts).
export function ThemePicker({ me, onMe }: { me: Me; onMe: (me: Me) => void }) {
  const [error, setError] = useState<string | null>(null)
  const current = me.user.theme ?? 'light'
  async function pick(id: string) {
    setError(null)
    applyTheme(id)
    try {
      onMe(await api<Me>('PATCH', '/auth/me', { theme: id }))
    } catch (err) {
      applyTheme(current)
      setError(err instanceof Error ? err.message : String(err))
    }
  }
  return (
    <div className="settings-panel">
      <div className="theme-picker" role="group" aria-label={t('Renk teması')}>
        {THEMES.map((th) => (
          <button key={th.id} className="theme-swatch" aria-pressed={current === th.id} onClick={() => void pick(th.id)}>
            <span className="theme-preview" aria-hidden>
              <span style={{ background: th.colors[0] }} />
              <span style={{ background: th.colors[1] }}>
                <i style={{ background: th.colors[2], width: '70%' }} />
                <i style={{ background: th.colors[2], opacity: 0.35, width: '90%' }} />
                <i style={{ background: th.colors[2], opacity: 0.35, width: '50%' }} />
              </span>
            </span>
            {th.label}
          </button>
        ))}
      </div>
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
    </div>
  )
}
