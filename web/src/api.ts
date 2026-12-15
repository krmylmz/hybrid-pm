// Thin client for /api/v1. The session lives in an HttpOnly cookie, so
// requests only need same-origin credentials and a JSON content type.

export type ApiErrorBody = { error: { code: string; message: string; field?: string } }

export class ApiError extends Error {
  status: number
  code: string
  field?: string
  constructor(status: number, body: ApiErrorBody | null) {
    super(body?.error.message ?? `HTTP ${status}`)
    this.status = status
    this.code = body?.error.code ?? 'http_error'
    this.field = body?.error.field
  }
}

export async function api<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(`/api/v1${path}`, {
    method,
    credentials: 'same-origin',
    headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  const text = await res.text()
  const data: unknown = text ? JSON.parse(text) : null
  if (!res.ok) throw new ApiError(res.status, data as ApiErrorBody | null)
  return data as T
}

export type User = { id: string; email: string; display_name: string; role: string }
export type Tenant = { id: string; slug: string; name: string; base_currency: string; reporting_currency: string }
export type Me = { user: User; tenant: Tenant }

export type Project = {
  id: string
  key: string
  name: string
  methodology: 'waterfall' | 'agile' | 'hybrid'
  status: 'planned' | 'active' | 'on_hold' | 'closed'
  health: 'green' | 'amber' | 'red' | null
  start_date: string | null
  finish_date: string | null
  currency: string
  archived_at: string | null
  // The caller's effective access (FR-106).
  access: ProjectAccess
}

export type ProjectAccess = 'read' | 'write' | 'manage'
export const PROJECT_ROLES = ['pm', 'member', 'viewer'] as const
export type ProjectRole = (typeof PROJECT_ROLES)[number]
export const PROJECT_ROLE_LABELS: Record<ProjectRole, string> = {
  pm: 'Proje yöneticisi',
  member: 'Üye',
  viewer: 'İzleyici',
}
// System roles that may create projects; admin and PMO see every project.
export const PROJECT_CREATORS: readonly string[] = ['admin', 'pmo', 'pm']

export type ProjectMember = {
  user_id: string
  email: string
  display_name: string
  system_role: string
  status: 'invited' | 'active' | 'disabled'
  role: ProjectRole
  access: ProjectAccess
}

export const ITEM_TYPES = ['phase', 'epic', 'feature', 'story', 'task', 'subtask', 'bug', 'milestone'] as const
export type ItemType = (typeof ITEM_TYPES)[number]

export type WorkItem = {
  id: string
  key: string
  parent_id: string | null
  wbs: string
  type: ItemType
  title: string
  status: string
  estimate_hours: number | null
  story_points: number | null
  duration_days: number | null
  start_date: string | null
  finish_date: string | null
}

export type ScheduleResult = {
  finish_date: string
  saved: boolean
  changed: number
  warnings?: string[]
  items: { id: string; key: string; critical: boolean; total_float: number; warnings?: string[] }[]
}

export const ROLES = ['admin', 'pmo', 'pm', 'member', 'viewer', 'guest'] as const
export type Role = (typeof ROLES)[number]
export const ROLE_LABELS: Record<Role, string> = {
  admin: 'Yönetici',
  pmo: 'PMO',
  pm: 'Proje yöneticisi',
  member: 'Üye',
  viewer: 'İzleyici',
  guest: 'Misafir',
}

export type UserAdmin = User & {
  status: 'invited' | 'active' | 'disabled'
  created_at: string
  last_login_at: string | null
}

export type InviteInfo = { email: string; display_name: string; tenant_name: string; tenant_slug: string; invited_by?: string }
