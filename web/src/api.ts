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

export type ScheduledItem = {
  id: string
  key: string
  parent_id: string | null
  wbs: string
  title: string
  type: ItemType
  summary: boolean
  duration_days: number
  duration_estimated?: boolean
  start_date: string
  finish_date: string
  late_start: string
  late_finish: string
  total_float: number
  critical: boolean
  deadline: string | null
  warnings?: string[]
}

export type ScheduleResult = {
  start_date: string
  finish_date: string
  saved: boolean
  changed: number
  warnings?: string[]
  items: ScheduledItem[]
  calendar: { non_working_weekdays: number[]; exceptions: Record<string, boolean> } | null
}

export type Dependency = {
  id: string
  predecessor_id: string
  predecessor_key: string
  successor_id: string
  successor_key: string
  predecessor_project: string
  successor_project: string
  type: 'FS' | 'SS' | 'FF' | 'SF'
  lag_days: number
  // A link between projects (FR-208); the successor uses predecessor_finish.
  external: boolean
  predecessor_finish?: string | null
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

// Baselines (FR-405): frozen copies of a project's plan.
export type Baseline = {
  id: string
  project_key: string
  name: string
  note: string | null
  start_date: string
  finish_date: string
  items: number
  created_by: string | null
  created_at: string
}

export type BaselineRow = {
  id: string
  key: string
  wbs: string
  title: string
  state: 'unchanged' | 'changed' | 'added' | 'removed'
  baseline_start: string | null
  baseline_finish: string | null
  baseline_duration_days: number | null
  start_date: string | null
  finish_date: string | null
  start_variance_days: number | null
  finish_variance_days: number | null
  duration_variance_days: number | null
}

export type BaselineComparison = {
  baseline: Baseline
  finish_date: string
  finish_variance_days: number
  items: BaselineRow[]
}
