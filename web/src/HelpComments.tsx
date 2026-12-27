import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { api, type HelpComment, type HelpRequest, type Me, type ProjectMember } from './api'
import { locale, t } from './i18n'
import { Highlighted, MentionBox } from './mentions'

// The conversation under a help request (ADR 0049): everyone who sees the
// request reads and writes, authors edit and delete their own comments.

const when = (s: string) => new Date(s).toLocaleString(locale, { dateStyle: 'short', timeStyle: 'short' })
const text = (err: unknown) => (err instanceof Error ? err.message : String(err))

export default function HelpComments({ h, onCount }: { h: HelpRequest; onCount: (n: number) => void }) {
  const [list, setList] = useState<HelpComment[] | null>(null)
  const [members, setMembers] = useState<ProjectMember[]>([])
  const [me, setMe] = useState('')
  const [body, setBody] = useState('')
  const [editing, setEditing] = useState<{ id: string; body: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(
    () =>
      api<{ items: HelpComment[] }>('GET', `/help-requests/${h.id}/comments`)
        .then((r) => setList(r.items))
        .catch((e: Error) => setError(e.message)),
    [h.id],
  )
  // h.comments changes when the pool refreshes and someone else has written.
  useEffect(() => void load(), [load, h.comments])
  useEffect(() => {
    api<{ items: ProjectMember[] }>('GET', `/projects/${h.project_key}/members`)
      .then((r) => setMembers(r.items.filter((m) => m.status !== 'disabled' && !m.blocked)))
      .catch(() => setMembers([]))
    api<Me>('GET', '/auth/me')
      .then((m) => setMe(m.user.id))
      .catch(() => setMe(''))
  }, [h.project_key])

  const mentionsIn = (s: string) => members.filter((m) => s.includes(`@${m.display_name}`)).map((m) => m.user_id)
  async function run(fn: () => Promise<unknown>, count: number): Promise<void> {
    setError(null)
    setBusy(true)
    try {
      await fn()
      await load()
      if (count !== list?.length) onCount(count)
    } catch (err) {
      setError(text(err))
    } finally {
      setBusy(false)
    }
  }
  const n = list?.length ?? 0

  function send(e: FormEvent) {
    e.preventDefault()
    void run(async () => {
      await api('POST', `/help-requests/${h.id}/comments`, { body, mentions: mentionsIn(body) })
      setBody('')
    }, n + 1)
  }
  function save(e: FormEvent) {
    e.preventDefault()
    if (!editing) return
    void run(async () => {
      await api('PATCH', `/help-comments/${editing.id}`, { body: editing.body, mentions: mentionsIn(editing.body) })
      setEditing(null)
    }, n)
  }

  return (
    <div className="help-comments">
      {list && n > 0 && (
        <ul className="wp-comments">
          {list.map((c) => (
            <li key={c.id}>
              <div className="muted small">
                <strong>{c.author}</strong> · {when(c.created_at)}
                {c.edited_at && t(' · düzenlendi')}
                {c.author_id === me && !editing && (
                  <span className="help-comment-actions">
                    <button className="link" onClick={() => setEditing({ id: c.id, body: c.body })}>
                      {t('Düzenle')}
                    </button>
                    <button className="link" disabled={busy} onClick={() => void run(() => api('DELETE', `/help-comments/${c.id}`), n - 1)}>
                      {t('Sil')}
                    </button>
                  </span>
                )}
              </div>
              {editing?.id === c.id ? (
                <form onSubmit={save}>
                  <MentionBox value={editing.body} onChange={(v) => setEditing({ ...editing, body: v })} members={members} rows={2} maxLength={5000} />
                  <div className="help-actions">
                    <button className="primary" disabled={busy}>
                      {t('Kaydet')}
                    </button>
                    <button type="button" className="link" onClick={() => setEditing(null)}>
                      {t('Vazgeç')}
                    </button>
                  </div>
                </form>
              ) : (
                <p className="wp-body">
                  <Highlighted text={c.body} members={members} />
                </p>
              )}
            </li>
          ))}
        </ul>
      )}
      {list && n === 0 && <p className="muted small">{t('Henüz yorum yok.')}</p>}
      {error && <p className="error small">{error}</p>}
      {!editing && (
        <form onSubmit={send} className="wp-new-comment">
          <MentionBox value={body} onChange={setBody} members={members} rows={2} maxLength={5000} />
          <button className="primary" disabled={busy || !body.trim()}>
            {t('Gönder')}
          </button>
        </form>
      )}
    </div>
  )
}
