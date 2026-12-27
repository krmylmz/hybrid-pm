import { locale, t } from './i18n'

// @mentions in comments (ADR 0022, ADR 0049): plain text in which "@Name" of
// a project member counts as a mention.

export type Mentionable = { user_id: string; display_name: string }

// Highlighted marks @mentions of known members in a comment.
export function Highlighted({ text, members }: { text: string; members: Mentionable[] }) {
  const names = members.map((m) => m.display_name).sort((a, b) => b.length - a.length)
  if (names.length === 0) return <>{text}</>
  const esc = names.map((n) => n.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
  const parts = text.split(new RegExp(`(@(?:${esc.join('|')}))`, 'g'))
  return <>{parts.map((p, i) => (i % 2 ? <mark key={i}>{p}</mark> : p))}</>
}

// MentionBox is a comment box that suggests members after "@".
export function MentionBox({ value, onChange, members, rows = 3, maxLength }: { value: string; onChange: (v: string) => void; members: Mentionable[]; rows?: number; maxLength?: number }) {
  const query = /@([^\s@]*)$/.exec(value)?.[1]
  const suggestions = query === undefined ? [] : members.filter((m) => m.display_name.toLocaleLowerCase(locale).startsWith(query.toLocaleLowerCase(locale))).slice(0, 6)
  return (
    <>
      <textarea aria-label={t('Yorum')} rows={rows} maxLength={maxLength} placeholder={t('Yorum yazın; birini anmak için @ yazın')} value={value} onChange={(e) => onChange(e.target.value)} required />
      {suggestions.length > 0 && (
        <div className="wp-suggest">
          {suggestions.map((m) => (
            <button type="button" key={m.user_id} onClick={() => onChange(value.replace(/@([^\s@]*)$/, `@${m.display_name} `))}>
              @{m.display_name}
            </button>
          ))}
        </div>
      )}
    </>
  )
}
