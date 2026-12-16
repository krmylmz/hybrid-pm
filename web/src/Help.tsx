import { useCallback, useEffect, useState } from 'react'
import { api, type HelpRequest, type Project } from './api'
import { t } from './i18n'
import WorkItemPanel from './WorkItemPanel'
import { HelpCard } from './HelpCard'
import { helpError as message } from './helpText'

// Raise your hand (ADR 0039). HelpPool is the team's pool of hands that are
// up: everyone who can see a project sees its requests, anyone with write
// access takes one, the requester / helper / a manager closes it. The hand
// goes up from the work item panel (RaiseHand.tsx).

export default function HelpPool({ onCount }: { onCount: () => void }) {
  const [status, setStatus] = useState<'active' | 'closed'>('active')
  const [mine, setMine] = useState(false)
  const [items, setItems] = useState<HelpRequest[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [now, setNow] = useState(() => Date.now())
  const [open, setOpen] = useState<{ ref: string; project: string; canWrite: boolean } | null>(null)

  const load = useCallback(() => {
    api<{ items: HelpRequest[] }>('GET', `/help-requests?status=${status}${mine ? '&mine=true' : ''}`)
      .then((r) => {
        setItems(r.items)
        setNow(Date.now())
        setError(null)
      })
      .catch((e: Error) => setError(e.message))
  }, [status, mine])
  useEffect(() => {
    load()
    const timer = window.setInterval(load, 60_000)
    return () => window.clearInterval(timer)
  }, [load])

  function changed(h: HelpRequest) {
    setItems((xs) => (xs ?? []).map((x) => (x.id === h.id ? h : x)).filter((x) => status === 'closed' || x.status === 'open' || x.status === 'in_progress'))
    onCount()
  }
  async function openItem(h: HelpRequest) {
    try {
      const p = await api<Project>('GET', `/projects/${h.project_key}`)
      setOpen({ ref: h.work_item_key, project: h.project_key, canWrite: p.access !== 'read' })
    } catch (err) {
      setError(message(err))
    }
  }

  const waiting = (items ?? []).filter((x) => x.status === 'open')
  const taken = (items ?? []).filter((x) => x.status === 'in_progress')
  return (
    <section className="page">
      <p className="muted">{t('Bir işte takılan herkes iş panelindeki “Elini kaldır” ile destek ister. Talepler burada tüm ekibe görünür ve biri üstlenene kadar bekler.')}</p>
      <div className="inline-form">
        <div className="tabs compact" role="tablist">
          <button role="tab" aria-selected={status === 'active'} className={status === 'active' ? 'active' : ''} onClick={() => setStatus('active')}>
            {t('Açık talepler')}
          </button>
          <button role="tab" aria-selected={status === 'closed'} className={status === 'closed' ? 'active' : ''} onClick={() => setStatus('closed')}>
            {t('Kapananlar')}
          </button>
        </div>
        <label className="small help-mine">
          <input type="checkbox" checked={mine} onChange={(e) => setMine(e.target.checked)} /> {t('Yalnızca benimkiler')}
        </label>
      </div>
      {error && <p className="error">{error}</p>}
      {items && items.length === 0 && <p className="muted help-empty">{status === 'active' ? t('Şu an kalkmış el yok. 🎉') : t('Kapanmış talep yok.')}</p>}
      {items && status === 'active' && items.length > 0 && (
        <div className="help-columns">
          <div>
            <h3>
              {t('Yardım bekleyen')} <span className="help-count">{waiting.length}</span>
            </h3>
            <ul className="help-list">
              {waiting.map((h) => (
                <HelpCard key={h.id} h={h} now={now} onChanged={changed} onOpen={() => void openItem(h)} />
              ))}
            </ul>
          </div>
          <div>
            <h3>
              {t('Üstlenilen')} <span className="help-count">{taken.length}</span>
            </h3>
            <ul className="help-list">
              {taken.map((h) => (
                <HelpCard key={h.id} h={h} now={now} onChanged={changed} onOpen={() => void openItem(h)} />
              ))}
            </ul>
          </div>
        </div>
      )}
      {items && status === 'closed' && items.length > 0 && (
        <ul className="help-list">
          {items.map((h) => (
            <HelpCard key={h.id} h={h} now={now} onChanged={changed} onOpen={() => void openItem(h)} />
          ))}
        </ul>
      )}
      {open && <WorkItemPanel itemRef={open.ref} projectKey={open.project} canWrite={open.canWrite} onClose={() => setOpen(null)} onChanged={load} />}
    </section>
  )
}
