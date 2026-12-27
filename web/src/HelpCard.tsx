import { useState } from 'react'
import { api, type HelpRequest } from './api'
import { t, locale } from './i18n'
import HelpComments from './HelpComments'
import { HELP_STATUS, URGENCY, helpError as message } from './helpText'

// One help request with its actions (ADR 0039): used by the pool and the
// work item panel.

const when = (s: string) => new Date(s).toLocaleString(locale, { dateStyle: 'short', timeStyle: 'short' })

function ago(s: string, now: number): string {
  const m = Math.max(0, Math.round((now - new Date(s).getTime()) / 60000))
  if (m < 1) return t('az önce')
  if (m < 60) return t('{n} dk önce', { n: m })
  if (m < 48 * 60) return t('{n} sa önce', { n: Math.round(m / 60) })
  return t('{n} gün önce', { n: Math.round(m / 1440) })
}

// HelpCard is one request with its actions.
export function HelpCard({ h, now, onChanged, onOpen }: { h: HelpRequest; now: number; onChanged: (h: HelpRequest) => void; onOpen?: () => void }) {
  const [closing, setClosing] = useState(false)
  const [note, setNote] = useState('')
  const [talk, setTalk] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const active = h.status === 'open' || h.status === 'in_progress'
  async function act(path: string, body: object) {
    setError(null)
    try {
      onChanged(await api<HelpRequest>('POST', `/help-requests/${h.id}/${path}`, body))
      setClosing(false)
    } catch (err) {
      setError(message(err))
    }
  }
  return (
    <li className={`help-card urg-${h.urgency} st-${h.status}`}>
      <div className="help-top">
        <span className={`help-urg urg-${h.urgency}`}>{URGENCY[h.urgency]}</span>
        <span className={`help-st st-${h.status}`}>{HELP_STATUS[h.status]}</span>
        <span className="muted small">{ago(h.created_at, now)}</span>
      </div>
      <div className="help-item">
        <span className="bl-key">{h.work_item_key}</span>{' '}
        {onOpen ? (
          <button className="link" onClick={onOpen}>
            {h.work_item_title}
          </button>
        ) : (
          h.work_item_title
        )}
        <span className="muted small"> · {h.project_name}</span>
      </div>
      <p className="help-msg">{h.message}</p>
      <div className="help-who muted small">
        ✋ {h.requester}
        {h.helper && <> · {t('Yardım eden: {name}', { name: h.helper })}</>}
        {h.closed_at && <> · {when(h.closed_at)}</>}
      </div>
      {h.resolution && <p className="help-res">{h.resolution}</p>}
      {error && <p className="error small">{error}</p>}
      <button className="help-talk" aria-expanded={talk} onClick={() => setTalk(!talk)}>
        💬 {h.comments > 0 ? t('Yorumlar ({n})', { n: h.comments }) : t('Yorum yaz')}
      </button>
      {talk && <HelpComments h={h} onCount={(n) => onChanged({ ...h, comments: n })} />}
      {active && (h.can_take || h.can_close) && !closing && (
        <div className="help-actions">
          {h.can_take && (
            <button className="primary" onClick={() => void act('take', {})}>
              {h.helper ? t('Ben devralayım') : t('Ben yardım edeyim')}
            </button>
          )}
          {h.can_close && (
            <button className="chip" onClick={() => setClosing(true)}>
              {t('Çözüldü')}
            </button>
          )}
          {h.can_close && h.mine && (
            <button className="link" onClick={() => void act('cancel', {})}>
              {t('Geri çek')}
            </button>
          )}
        </div>
      )}
      {closing && (
        <form
          className="help-close"
          onSubmit={(e) => {
            e.preventDefault()
            void act('resolve', { resolution: note })
          }}
        >
          <textarea rows={2} placeholder={t('Nasıl çözüldü? (isteğe bağlı)')} value={note} onChange={(e) => setNote(e.target.value)} maxLength={2000} />
          <div className="help-actions">
            <button className="primary">{t('Çözüldü olarak kapat')}</button>
            <button type="button" className="link" onClick={() => setClosing(false)}>
              {t('Vazgeç')}
            </button>
          </div>
        </form>
      )}
    </li>
  )
}

