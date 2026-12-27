import { useCallback, useEffect, useRef, useState } from 'react'
import { api, NOTIFICATION_LABEL, type AppNotification, type NotificationPage, type Project } from './api'
import WorkItemPanel from './WorkItemPanel'
import { goProject, goTo } from './nav'
import { t, locale } from './i18n'
import { noteText } from './noteText'

const POLL_MS = 60_000

function ago(s: string): string {
  const min = Math.round((Date.now() - new Date(s).getTime()) / 60_000)
  if (min < 1) return t('şimdi')
  if (min < 60) return t('{min} dk önce', { min })
  if (min < 24 * 60) return t('{v} sa önce', { v: Math.round(min / 60) })
  return new Date(s).toLocaleDateString(locale, { day: 'numeric', month: 'short' })
}


// Notification center (FR-901): a bell with the unread count in the top
// bar; the list opens below it, a click opens the work item panel.
export default function Notifications() {
  const [page, setPage] = useState<NotificationPage>({ items: [], unread: 0 })
  const [open, setOpen] = useState(false)
  const [onlyUnread, setOnlyUnread] = useState(false)
  const [item, setItem] = useState<{ ref: string; project: string; canWrite: boolean } | null>(null)
  const box = useRef<HTMLDivElement>(null)

  const load = useCallback(() => {
    api<NotificationPage>('GET', `/notifications?limit=50${onlyUnread ? '&unread=true' : ''}`)
      .then(setPage)
      .catch(() => {})
  }, [onlyUnread])
  useEffect(() => {
    load()
    const timer = window.setInterval(load, POLL_MS)
    return () => window.clearInterval(timer)
  }, [load])
  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => box.current && !box.current.contains(e.target as Node) && setOpen(false)
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false)
    window.addEventListener('mousedown', onDown)
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('mousedown', onDown)
      window.removeEventListener('keydown', onKey)
    }
  }, [open])

  async function markRead(body: { ids?: string[]; all?: boolean }) {
    await api('POST', '/notifications/read', body).catch(() => {})
    load()
  }

  async function openItem(n: AppNotification) {
    if (!n.read_at) void markRead({ ids: [n.id] })
    // Time notifications open İşlerim: approvers the approvals, owners their sheet.
    if (n.kind === 'time_submitted' || n.kind === 'time_approved' || n.kind === 'time_rejected') {
      setOpen(false)
      goTo(n.kind === 'time_submitted' ? 'approvals' : 'sheet')
      return
    }
    // Budget changes and due billings: approvers decide in İşlerim, the
    // requester looks at the budget.
    if (n.kind === 'budget_requested' || n.kind === 'billing_due') {
      setOpen(false)
      goTo('approvals')
      return
    }
    if ((n.kind === 'budget_approved' || n.kind === 'budget_rejected') && n.project_key) {
      setOpen(false)
      goProject({ key: n.project_key, tab: 'budget' })
      return
    }
    // Trips: the traveller answers in İşlerim, managers see the answer in the project.
    if (n.kind === 'trip_proposed' || n.kind === 'trip_activated' || n.kind === 'trip_cancelled') {
      setOpen(false)
      goTo('trips')
      return
    }
    if ((n.kind === 'trip_accepted' || n.kind === 'trip_declined') && n.project_key) {
      setOpen(false)
      goProject({ key: n.project_key, tab: 'travel' })
      return
    }
    if (!n.work_item_key || !n.project_key) return
    setOpen(false)
    try {
      const p = await api<Project>('GET', `/projects/${n.project_key}`)
      setItem({ ref: n.work_item_key, project: n.project_key, canWrite: p.access !== 'read' })
    } catch {
      // The item or project is gone or hidden now; the entry stays as text.
    }
  }

  return (
    <div className="notif" ref={box}>
      <button className="notif-bell" aria-label={t('Bildirimler, {unread} okunmamış', { unread: page.unread })} aria-expanded={open} onClick={() => setOpen(!open)}>
        <svg width="18" height="18" viewBox="0 0 24 24" aria-hidden="true">
          <path d="M12 3a6 6 0 0 0-6 6v3.6L4.3 16a1 1 0 0 0 .9 1.5h13.6a1 1 0 0 0 .9-1.5L18 12.6V9a6 6 0 0 0-6-6Zm-2.5 16a2.5 2.5 0 0 0 5 0" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinejoin="round" />
        </svg>
        {page.unread > 0 && <span className="notif-count">{page.unread > 99 ? '99+' : page.unread}</span>}
      </button>
      {open && (
        <div className="notif-menu" role="dialog" aria-label={t('Bildirimler')}>
          <div className="notif-head">
            <strong>{t('Bildirimler')}</strong>
            <label className="muted">
              <input type="checkbox" checked={onlyUnread} onChange={(e) => setOnlyUnread(e.target.checked)} />{' '}{t('Yalnızca okunmamış')}
            </label>
            <button className="link" disabled={page.unread === 0} onClick={() => void markRead({ all: true })}>
              {t('Tümünü okundu say')}
            </button>
          </div>
          {page.items.length === 0 ? (
            <p className="muted notif-empty">{t('Bildirim yok.')}</p>
          ) : (
            <ul className="notif-list">
              {page.items.map((n) => (
                <li key={n.id} className={n.read_at ? '' : 'unread'}>
                  <button className="notif-item" onClick={() => void openItem(n)}>
                    <span className="notif-kind">
                      {NOTIFICATION_LABEL[n.kind] ?? n.kind}
                      {n.actor && <span className="muted"> · {n.actor}</span>}
                      <span className="muted notif-ago">{ago(n.created_at)}</span>
                    </span>
                    <span className="notif-title">{noteText(n).title}</span>
                    {noteText(n).body && <span className="notif-body">{noteText(n).body}</span>}
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
      {item && <WorkItemPanel itemRef={item.ref} projectKey={item.project} canWrite={item.canWrite} onClose={() => setItem(null)} onChanged={() => {}} />}
    </div>
  )
}
