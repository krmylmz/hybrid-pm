import { useEffect, useRef, useState } from 'react'
import { api, type LoggableItem } from './api'
import { t } from './i18n'

// ItemPicker finds a work item to log time on by key, title or project name
// (pilot feedback: nobody remembers item keys). The caller's own items come
// first; an empty box lists them on focus. Arrow keys move, Enter picks.
export default function ItemPicker({ onPick, exclude }: { onPick: (it: LoggableItem) => void; exclude?: Set<string> }) {
  const [q, setQ] = useState('')
  const [items, setItems] = useState<LoggableItem[]>([])
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(0)
  const [loading, setLoading] = useState(false)
  const box = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    const ctrl = new AbortController()
    const timer = window.setTimeout(() => {
      setLoading(true)
      api<{ items: LoggableItem[] }>('GET', `/timesheet/items?limit=20&q=${encodeURIComponent(q.trim())}`)
        .then((r) => {
          if (ctrl.signal.aborted) return
          setItems(r.items.filter((x) => !exclude?.has(x.id)))
          setActive(0)
        })
        .catch(() => setItems([]))
        .finally(() => setLoading(false))
    }, 200)
    return () => {
      ctrl.abort()
      window.clearTimeout(timer)
    }
  }, [q, open, exclude])

  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => box.current && !box.current.contains(e.target as Node) && setOpen(false)
    window.addEventListener('mousedown', onDown)
    return () => window.removeEventListener('mousedown', onDown)
  }, [open])

  function pick(it: LoggableItem) {
    onPick(it)
    setQ('')
    setOpen(false)
  }

  return (
    <div className="picker" ref={box}>
      <input
        role="combobox"
        aria-expanded={open}
        aria-controls="item-picker-list"
        aria-label={t('İş ara')}
        placeholder={t('İş ara: anahtar, başlık veya proje adı…')}
        size={40}
        value={q}
        onFocus={() => setOpen(true)}
        onChange={(e) => {
          setQ(e.target.value)
          setOpen(true)
        }}
        onKeyDown={(e) => {
          if (e.key === 'ArrowDown') {
            e.preventDefault()
            setActive((a) => Math.min(a + 1, items.length - 1))
          } else if (e.key === 'ArrowUp') {
            e.preventDefault()
            setActive((a) => Math.max(a - 1, 0))
          } else if (e.key === 'Enter') {
            e.preventDefault()
            if (items[active]) pick(items[active])
          } else if (e.key === 'Escape') setOpen(false)
        }}
      />
      {open && (
        <ul className="picker-list" id="item-picker-list" role="listbox">
          {items.length === 0 ? (
            <li className="muted">{loading ? t('Aranıyor…') : t('Eşleşen iş yok. Yalnızca üyesi olduğunuz projelerin işleri listelenir.')}</li>
          ) : (
            items.map((it, i) => (
              <li
                key={it.id}
                role="option"
                aria-selected={i === active}
                className={i === active ? 'active' : ''}
                onMouseEnter={() => setActive(i)}
                onMouseDown={(e) => {
                  e.preventDefault()
                  pick(it)
                }}
              >
                <span className="muted">{it.key}</span>
                <span>{it.title}</span>
                <span className="small muted">
                  {it.project_name}
                  {it.mine ? ` · ${t('size atanmış')}` : ''}
                </span>
              </li>
            ))
          )}
        </ul>
      )}
    </div>
  )
}
