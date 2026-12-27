import { useCallback, useEffect, useState } from 'react'
import { api, type RoleDef } from './api'
import { builtin } from './i18n/server'

// The organization's roles (ADR 0046), for pickers and the role editor.
export function useRoles(enabled = true): [RoleDef[], () => void] {
  const [roles, setRoles] = useState<RoleDef[]>([])
  const load = useCallback(() => {
    if (!enabled) return
    api<{ items: RoleDef[] }>('GET', '/roles')
      .then((r) => setRoles(r.items.map((x) => ({ ...x, name: builtin(x.name) }))))
      .catch(() => setRoles([]))
  }, [enabled])
  useEffect(load, [load])
  return [roles, load]
}

// Permissions a service account's role may never hold.
export const ADMIN_ONLY = ['users.manage', 'roles.manage', 'tokens.all']
