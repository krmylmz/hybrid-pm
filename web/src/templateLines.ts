import { useCallback, useEffect, useState } from 'react'
import { api, type BillingKind } from './api'
import { t, num } from './i18n'
import { builtin } from './i18n/server'

// Hakediş templates (ADR 0048): types and helpers shared by the template
// editor and the project's Hakediş tab.

export type TemplateLine = { name: string; kind: BillingKind; percent: number; position: number; offset_days: number }
export type BillingTemplate = { id: string; name: string; description: string | null; lines: TemplateLine[]; percent: number; updated_at: string }

// "Ortası + 15 gün": where a line falls, in words.
export function placeText(l: TemplateLine): string {
  const at = l.position === 0 ? t('Sözleşme başı') : l.position === 100 ? t('Sözleşme sonu') : t('Dönemin %{p} noktası', { p: num(l.position) })
  if (!l.offset_days) return at
  return l.offset_days > 0 ? t('{at} + {n} gün', { at, n: l.offset_days }) : t('{at} − {n} gün', { at, n: -l.offset_days })
}

export function useTemplates(): [BillingTemplate[], () => void] {
  const [items, setItems] = useState<BillingTemplate[]>([])
  const load = useCallback(() => {
    api<{ items: BillingTemplate[] }>('GET', '/billing-templates')
      .then((r) => setItems(r.items.map((x) => ({ ...x, name: builtin(x.name), description: builtin(x.description) ?? null, lines: x.lines.map((l) => ({ ...l, name: builtin(l.name) })) }))))
      .catch(() => setItems([]))
  }, [])
  useEffect(load, [load])
  return [items, load]
}

