import { t, locale } from './i18n'
import { serverText, worded } from './i18n/server'

// Thin client for /api/v1. The session lives in an HttpOnly cookie, so
// requests only need same-origin credentials and a JSON content type.

export type ApiErrorBody = { error: { code: string; message: string; field?: string } }

// message is worded in the reader's language (i18n/server.ts); raw is what
// the server sent, for code that tells cases apart.
export class ApiError extends Error {
  status: number
  code: string
  field?: string
  raw: string
  constructor(status: number, body: ApiErrorBody | null) {
    super(body?.error ? serverText(body.error.message, body.error.field) : t('Sunucu yanıt veremedi (HTTP {status}). Lütfen biraz sonra tekrar deneyin.', { status }))
    this.raw = body?.error?.message ?? ''
    this.status = status
    this.code = body?.error?.code ?? 'http_error'
    this.field = body?.error?.field
  }
}

// request sends one call and reads the JSON answer; its warnings are worded
// in the reader's language.
async function request<T>(path: string, init: RequestInit): Promise<T> {
  let res: Response
  let text: string
  try {
    res = await fetch(`/api/v1${path}`, { credentials: 'same-origin', ...init })
    text = await res.text()
  } catch {
    throw new Error(t('Sunucuya ulaşılamıyor. Bağlantınızı kontrol edip tekrar deneyin.'))
  }
  let data: unknown = null
  try {
    if (text) data = JSON.parse(text, text.includes('"warnings":["') ? worded : undefined)
  } catch {
    // Not the API's answer, e.g. a proxy's error page.
    throw new ApiError(res.status, null)
  }
  if (!res.ok) throw new ApiError(res.status, data as ApiErrorBody | null)
  return data as T
}

export async function api<T>(method: string, path: string, body?: unknown): Promise<T> {
  // The API takes only JSON writes (CSRF guard), so a POST/PUT/PATCH without
  // a body still says it is JSON and sends an empty object.
  const write = method === 'POST' || method === 'PUT' || method === 'PATCH'
  if (write && body === undefined) body = {}
  return request<T>(path, {
    method,
    headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
}

export type User = { id: string; email: string; display_name: string; role: string; locale?: string }
export type Tenant = { id: string; slug: string; name: string; base_currency: string; reporting_currency: string }
export type MeUser = User & {
  role_name?: string
  // What the caller's role allows (ADR 0046): permission keys from GET /permissions.
  permissions?: string[]
  username?: string | null
  theme?: string
  must_change_password?: boolean
}
export type Me = { user: MeUser; tenant: Tenant }

// can reports whether the caller's role grants a permission (ADR 0046).
// The server checks again; this only hides what would be refused.
export const can = (me: Me, key: string) => !!me.user.permissions?.includes(key)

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
  reporting_currency: string
  portfolio_id: string | null
  owner_id: string | null
  customer_name: string | null
  calendar_id: string | null
  created_at: string
  archived_at: string | null
  // The caller's effective access (FR-106).
  access: ProjectAccess
  // Names of the project managers (project list only).
  managers?: string[]
}

export type ProjectAccess = 'read' | 'write' | 'manage'
export const PROJECT_ROLES = ['pm', 'member', 'viewer'] as const
export type ProjectRole = (typeof PROJECT_ROLES)[number]
export const PROJECT_ROLE_LABELS: Record<ProjectRole, string> = {
  pm: t('Proje yöneticisi'),
  member: t('Üye'),
  viewer: t('İzleyici'),
}
// Currencies offered in pickers; any ISO 4217 code can be typed.
export const CURRENCIES = ['TRY', 'USD', 'EUR', 'GBP', 'KRW', 'CHF', 'JPY', 'CNY', 'AED', 'SAR', 'RUB', 'AZN', 'KZT', 'UZS']

export type ProjectMember = {
  user_id: string
  email: string
  display_name: string
  system_role: string
  system_role_name?: string
  status: 'invited' | 'active' | 'disabled'
  role: ProjectRole
  access: ProjectAccess | 'none'
  // Blocked in this project (ADR 0047): no access until unblocked.
  blocked?: boolean
  // The member's resource: cost rate and capacity come from it.
  resource_id: string | null
  resource_name: string | null
  resource_role: string | null
}

// A user blocked in one project (ADR 0047).
export type ProjectBlock = { user_id: string; display_name: string; email: string; reason: string | null; blocked_by: string | null; created_at: string }

export const ITEM_TYPES = ['phase', 'epic', 'feature', 'story', 'task', 'subtask', 'bug', 'milestone'] as const
export type ItemType = (typeof ITEM_TYPES)[number]
export const ITEM_TYPE_LABEL: Record<ItemType, string> = {
  phase: t('Faz'),
  epic: t('Epic'),
  feature: t('Feature'),
  story: t('Story'),
  task: t('Görev'),
  subtask: t('Subtask'),
  bug: t('Bug'),
  milestone: t('Milestone'),
}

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
  percent_complete: number | null
  duration_days: number | null
  start_date: string | null
  finish_date: string | null
  assignee_id?: string | null
  assignee?: string | null
  sprint_id?: string | null
  priority?: number
  deadline?: string | null
}

export type ScheduledItem = {
  id: string
  key: string
  // Multi-project Gantt (FR-410): the item's project; project rows have type 'project'.
  project_key?: string
  parent_id: string | null
  wbs: string
  title: string
  type: ItemType | 'project'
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

// A role of the organization (ADR 0046): tenant data, nothing built in.
export type RoleDef = { key: string; name: string; description: string | null; permissions: string[]; users: number; updated_at: string }
export type PermissionDef = { key: string; group: 'screens' | 'projects' | 'people' | 'time' | 'finance' }

export type UserAdmin = User & {
  role_name: string
  username: string | null
  can_write: boolean
  status: 'invited' | 'active' | 'disabled'
  blocked_reason: string | null
  must_change_password: boolean
  kind?: 'human' | 'service'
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
  // Frozen planned cost; null for baselines taken before costs existed.
  currency: string | null
  planned_cost: number | null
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
  baseline_cost: number | null
  planned_cost: number | null
  cost_variance: number | null
}

export type BaselineComparison = {
  baseline: Baseline
  finish_date: string
  finish_variance_days: number
  planned_cost: number
  cost_variance: number | null
  items: BaselineRow[]
}

// Resources and rate cards (FR-601).
export type Resource = {
  id: string
  user_id: string | null
  display_name: string
  role_name: string | null
  department: string | null
  daily_capacity_hours: number
  generic: boolean
  calendar_id: string | null
  user_name: string | null
  user_email: string | null
}

export type RateCard = {
  id: string
  resource_id: string | null
  role_name: string | null
  cost_rate: number
  bill_rate: number | null
  currency: string
  valid_from: string
  valid_to: string | null
}

// Planned cost (FR-603): assignments x rate on the item's planned start.
export type CostLine = { resource_id: string; resource: string; planned_hours: number; rate: number | null; rate_currency: string | null; cost: number | null }

export type CostItem = {
  id: string
  key: string
  wbs: string
  title: string
  type: ItemType
  summary: boolean
  rate_date: string
  planned_hours: number
  planned_cost: number
  direct_hours: number
  direct_cost: number
  assignments: CostLine[]
  complete: boolean
  warnings?: string[]
}

export type ProjectCosts = { project_key: string; currency: string; planned_hours: number; planned_cost: number; complete: boolean; items: CostItem[] }

export function money(v: number | null | undefined, currency?: string): string {
  if (v === null || v === undefined) return ''
  const s = v.toLocaleString(locale, { minimumFractionDigits: 2, maximumFractionDigits: 2 })
  return currency ? `${s} ${currency}` : s
}

// Earned value (FR-607) and its S-curve (FR-805).
export type EVItem = {
  id: string
  key: string
  wbs: string
  title: string
  in_baseline: boolean
  baseline_start: string | null
  baseline_finish: string | null
  percent_complete: number
  bac: number
  pv: number
  ev: number
  ac: number
}

export type EVPoint = { date: string; pv: number; ac: number | null; ev: number | null }

export type EarnedValue = {
  project_key: string
  currency: string
  baseline: Baseline
  status_date: string
  bac: number
  pv: number
  ev: number
  ac: number
  sv: number
  cv: number
  spi: number | null
  cpi: number | null
  eac: number | null
  etc: number | null
  vac: number | null
  tcpi: number | null
  percent_planned: number
  percent_complete: number
  items: EVItem[]
  series: EVPoint[]
  warnings?: string[]
}

// Manual exchange rates (FR-606, ADR 0005): 1 base = rate quote on rate_date.
export type FXRate = { base: string; quote: string; rate_date: string; rate: number; source: string; entered_by: string | null; updated_at: string }

// Portfolios and programs (FR-201): a program sits under a portfolio or program.
export type Portfolio = { id: string; parent_id: string | null; kind: 'portfolio' | 'program'; name: string; owner_id: string | null; owner: string | null; projects: number }

// Timesheet (FR-503, FR-505..507, ADR 0017).
export type TimeStatus = 'draft' | 'submitted' | 'approved' | 'rejected'
export type TimeEntry = {
  id: string
  work_item_id: string
  work_item_key: string
  work_item_title: string
  project_key: string
  resource_id: string
  resource: string
  date: string
  hours: number
  note: string | null
  activity_type: string
  billable: boolean
  status: TimeStatus
  cost_rate: number | null
  cost_amount: number | null
  currency: string | null
  submitted_at: string | null
  approved_at: string | null
  approved_by: string | null
  rejected_note: string | null
  overtime_hours: number // part of hours above the normal day (ADR 0044)
}
export type TimesheetRow = { work_item_id: string; key: string; title: string; project_key: string; item_status: string; planned_hours: number | null; remaining_hours: number | null; can_write: boolean; entries: TimeEntry[]; billed_until?: string | null; closed?: boolean[] }
export type Timesheet = { week_start: string; week_end: string; resource_id: string | null; rows: TimesheetRow[]; day_totals: number[]; total: number; draft: number; submitted: number; approved: number; rejected: number; approvers: ProjectApprovers[]; closed: boolean[]; day_overtime: number[]; overtime: number }
// Who approves time or overtime of a project by its approval rule (ADR 0055);
// fallback: nobody the rule names can, so the permission holders do.
export type ProjectApprovers = { project_key: string; project_name: string; names: string[]; fallback: boolean; step: 'time' | 'overtime' }
// A work item the caller can log time on (timesheet picker).
export type LoggableItem = { id: string; key: string; title: string; type: string; status: string; project_key: string; project_name: string; mine: boolean }
// Month-end close of time entry (FR-506, ADR 0043).
export type TimePolicy = { auto_close_day: number | null; overtime_daily_hours: number | null; overtime_non_working: boolean; overtime_rate: number }
export type TimePeriod = { month: string; closed: boolean; ended: boolean; closed_at: string | null; closed_by: string | null; auto: boolean; reopened_at: string | null; reopened_by: string | null; reopen_reason: string | null; draft: number; submitted: number; approved: number; rejected: number; hours: number; overtime: number; projects?: number; projects_closed?: number }
export type TimePeriods = { year: number; policy: TimePolicy; months: TimePeriod[] }
export const TIME_STATUS_LABELS: Record<TimeStatus, string> = { draft: t('Taslak'), submitted: t('Onayda'), approved: t('Onaylandı'), rejected: t('Reddedildi') }

// Approval rules (ADR 0055): who decides each step, for the organization and per project.
export type ApprovalStep = 'time' | 'overtime' | 'budget_define' | 'budget_increase' | 'budget_decrease' | 'billing' | 'period'
export type ApprovalLevel = 'pm' | 'program' | 'portfolio' | 'pmo'
export type ApprovalRule = { step: ApprovalStep; levels: ApprovalLevel[]; inherited: boolean; approvers: string[]; fallback: boolean; can_decide: boolean }
export type ApprovalRules = { items: ApprovalRule[]; can_edit: boolean; program_manager: string | null; portfolio_manager: string | null; portfolio_locked: boolean }
export type BudgetChange = {
  id: string
  project_key: string
  project_name: string
  budget_line_id: string | null
  step: ApprovalStep
  before: BudgetLine | null // null: a new line
  after: BudgetLine | null // null: the line goes away
  status: 'pending' | 'approved' | 'rejected' | 'withdrawn'
  requested_by: string | null
  requested_at: string
  decided_by: string | null
  decided_at: string | null
  decision_note: string | null
  can_decide: boolean
  can_withdraw: boolean
  approvers: string[]
}
export type BillingDue = { id: string; project_key: string; project_name: string; name: string; kind: BillingKind; percent: number; amount: number; currency: string; due_date: string }
// Month close of one project.
export type ProjectPeriod = TimePeriod & { org_closed: boolean }
export type ProjectPeriods = { year: number; can_close: boolean; can_reopen: boolean; months: ProjectPeriod[] }

// Budget (FR-602) and budget vs planned vs actual with thresholds (FR-604).
export type BudgetLevel = 'none' | 'green' | 'amber' | 'red'
export type BudgetLine = {
  id: string
  work_item_id: string | null
  work_item_key: string | null
  work_item_title: string | null
  category: 'labor' | 'expense'
  travel_kind: TravelKind | null
  label: string
  amount: number
  hours: number | null
  currency: string
  note: string | null
  updated_at: string
}
export type BudgetFigures = {
  labor_budget: number
  labor_budget_hours: number
  expense_budget: number
  budget: number
  planned_cost: number
  planned_hours: number
  actual_cost: number
  actual_hours: number
  actual_expense: number
  remaining: number
  plan_variance: number
  planned_pct: number | null
  actual_pct: number | null
  planned_hours_pct: number | null
  actual_hours_pct: number | null
  level: BudgetLevel
  warnings?: string[]
}
export type BudgetRow = BudgetFigures & { id: string; key: string; wbs: string; title: string; type: string }
export type ProjectBudget = {
  project_key: string
  currency: string
  as_of: string
  warn_pct: number
  alert_pct: number
  lines: BudgetLine[]
  total: BudgetFigures
  items: BudgetRow[]
  travel: TravelSummary | null
  complete: boolean
  warnings?: string[]
}

// Backlog and sprints (FR-407, FR-408).
export type SprintState = 'planned' | 'active' | 'closed'
export type Sprint = {
  id: string
  name: string
  goal: string | null
  start_date: string
  end_date: string
  state: SprintState
  capacity_points: number | null
  capacity_hours: number | null
  committed_points: number | null
  committed_hours: number | null
  completed_points: number | null
  completed_hours: number | null
  started_at: string | null
  closed_at: string | null
  items: number
  done_items: number
  points: number
  done_points: number
  hours: number
  remaining: number
}
export type BacklogItem = {
  id: string
  key: string
  type: ItemType
  title: string
  status: string
  status_name: string
  priority: number
  story_points: number | null
  estimate_hours: number | null
  remaining_hours: number | null
  assignee_id: string | null
  assignee: string | null
  epic_id: string | null
  epic_key: string | null
  epic_title: string | null
  sprint_id: string | null
  done: boolean
}
export type Backlog = {
  project_key: string
  done_statuses: string[]
  sprints: (Sprint & { entries: BacklogItem[] })[]
  backlog: BacklogItem[]
}

// Board (FR-409).
export type BoardColumn = { status: string; name: string; category: 'todo' | 'in_progress' | 'done'; wip_limit: number | null; count: number; over_wip: boolean }
export type BoardCard = BacklogItem & { column: string }
export type Board = { project_key: string; mode: 'scrum' | 'kanban'; sprint: Sprint | null; custom: boolean; columns: BoardColumn[]; cards: BoardCard[] }

// Sprint reports (FR-803).
export type SprintDay = {
  date: string
  working: boolean
  ideal_points: number
  ideal_hours: number
  scope_points: number | null
  done_points: number | null
  remaining_points: number | null
  remaining_hours: number | null
}
export type SprintReport = { sprint: Sprint; days: SprintDay[]; added_points: number; items: BacklogItem[]; warnings?: string[] }
export type Velocity = {
  project_key: string
  sprints: { sprint_id: string; name: string; end_date: string; committed_points: number; completed_points: number; committed_hours: number; completed_hours: number }[]
  average: number | null
}

// Work item detail panel (FR-309, FR-311).
export type WorkItemDetail = WorkItem & {
  description: string | null
  priority: number
  deadline: string | null
  remaining_hours: number | null
  constraint_type: ConstraintType
  constraint_date: string | null
  updated_at: string
}

// Scheduling constraints, as in MS Project. asap and alap carry no date.
export const CONSTRAINT_TYPES = ['asap', 'alap', 'must_start_on', 'must_finish_on', 'start_no_earlier_than', 'start_no_later_than', 'finish_no_earlier_than', 'finish_no_later_than'] as const
export type ConstraintType = (typeof CONSTRAINT_TYPES)[number]
export type Comment = { id: string; work_item_id: string; author_id: string; author: string; body: string; mentions: string[]; created_at: string; edited_at: string | null }
export type Attachment = { id: string; work_item_id: string; file_name: string; content_type: string; size_bytes: number; sha256: string; uploader: string | null; created_at: string }
export type ChecklistItem = { id: string; work_item_id: string; kind: 'acceptance' | 'check'; text: string; done: boolean; position: number }
export type Activity = { at: string; actor: string | null; entity: string; action: string; changes?: { field: string; from: unknown; to: unknown }[]; summary?: Record<string, unknown> }

// upload sends a file as the raw body (the API's one non-JSON write).
export async function upload<T>(path: string, file: File): Promise<T> {
  return request<T>(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/octet-stream', 'X-File-Name': encodeURIComponent(file.name), 'X-File-Type': file.type || 'application/octet-stream' },
    body: file,
  })
}

// My work (FR-502): the caller's items across projects.
export type DueBucket = 'overdue' | 'today' | 'this_week' | 'later' | 'none'
export type MyWorkItem = {
  id: string
  key: string
  title: string
  type: string
  project_key: string
  project_name: string
  status: string
  status_name: string
  done: boolean
  priority: number
  start_date: string | null
  finish_date: string | null
  deadline: string | null
  due: string | null
  due_bucket: DueBucket
  assigned_to_me: boolean
  estimate_hours: number | null
  my_planned_hours: number | null
  my_spent_hours: number
  my_spent_today: number
  spent_hours: number
  remaining_hours: number | null
  remaining_estimated: boolean
  story_points: number | null
  percent_complete: number | null
  sprint: string | null
  can_write: boolean
}
export type MyWork = {
  today: string
  week_end: string
  items: MyWorkItem[]
  counts: Record<DueBucket, number>
  planned_hours: number
  spent_hours: number
  remaining_hours: number
  resource_id: string | null
}

// Working calendars (FR-404) and leave (FR-701).
export type Calendar = {
  id: string
  name: string
  parent_id: string | null
  working_days: number[]
  hours_per_day: number
  is_default: boolean
  country: string | null
  exception_count: number
}
export type CalendarDay = { day: string; working: boolean; hours: number | null; note: string | null }
export type CalendarDetail = Calendar & { year: number; exceptions: CalendarDay[] }
export type LeaveKind = 'annual' | 'sick' | 'training' | 'other'
export const LEAVE_KIND_LABELS: Record<LeaveKind, string> = { annual: t('Yıllık izin'), sick: t('Hastalık'), training: t('Eğitim'), other: t('Diğer') }
export type Leave = { id: string; resource_id: string; resource: string; start_date: string; end_date: string; hours: number | null; kind: LeaveKind; note: string | null }

// Team calendar (ADR 0051). project_key '' = a project the caller cannot see.
export type TeamBar = { project_key: string; from: string; to: string; hours: number | null; items?: { key: string; title: string; hours: number | null }[] }
export type TeamAbsence = { kind: 'off' | 'holiday' | 'leave' | 'trip'; from: string; to: string; note: string; leave_kind: LeaveKind | null; hours: number | null; planned: boolean }
export type TeamRow = { resource_id: string; name: string; role_name: string | null; department: string | null; generic: boolean; me: boolean; bars: TeamBar[]; absences: TeamAbsence[]; busy_days: number; free_days: number; leave_days: number }
export type TeamCalendar = { from: string; to: string; scope: 'all' | 'team' | 'own'; projects: { key: string; name: string; slot: number }[]; rows: TeamRow[] }

// Capacity and resource load heatmap (FR-701, FR-702).
export type CapacityWeek = { capacity_hours: number; leave_hours: number; load_hours: number; load_pct: number | null }
export type CapacityRow = {
  resource_id: string
  name: string
  role_name: string | null
  department: string | null
  generic: boolean
  daily_capacity_hours: number
  weeks: CapacityWeek[]
  capacity_hours: number
  load_hours: number
  load_pct: number | null
  overloaded_weeks: number
  unscheduled_hours: number
  projects: { project_key: string; project_name: string; hours: number[]; total: number }[]
}
export type CapacityReport = { from: string; to: string; weeks: string[]; rows: CapacityRow[] }

// Project dashboard (FR-801).
export type DashboardItem = { key: string; title: string; type: ItemType; status: string; done: boolean; finish_date: string | null; deadline: string | null; due: string | null; days_late: number; at_risk: boolean; assignee: string | null }
export type ProjectDashboard = {
  today: string
  currency: string
  project: Project & { health: 'green' | 'amber' | 'red' | null }
  progress: { items: number; todo: number; in_progress: number; done: number; done_pct: number | null; estimate_hours: number; done_estimate_hours: number; done_hours_pct: number | null; logged_hours: number; approved_hours: number; remaining_hours: number; story_points: number; done_points: number }
  milestones: DashboardItem[]
  late: DashboardItem[]
  late_count: number
  at_risk_count: number
  due_soon: DashboardItem[]
  budget: { budget: number; planned_cost: number; actual_cost: number; remaining: number; actual_pct: number | null; planned_pct: number | null; level: string } | null
  sprint: { id: string; name: string; start_date: string; end_date: string; committed_points: number; done_points: number; scope_points: number; days_left: number } | null
}

// Effort report (FR-804).
export type EffortDim = 'person' | 'project' | 'item' | 'activity' | 'week' | 'month'
export type EffortReport = {
  from: string
  to: string
  by: EffortDim[]
  status: string
  scope: 'all' | 'managed' | 'own'
  rows: { keys: string[]; labels: string[]; hours: number; billable_hours: number; approved_hours: number; entries: number }[]
  hours: number
  billable_hours: number
  approved_hours: number
}

// Notifications (FR-901..FR-903).
export type NotificationKind = 'mention' | 'assigned' | 'comment' | 'status' | 'time_submitted' | 'time_approved' | 'time_rejected' | 'deadline_soon' | 'milestone_soon' | 'budget_threshold' | 'help_raised' | 'help_taken' | 'help_resolved' | 'help_comment' | 'trip_proposed' | 'trip_accepted' | 'trip_declined' | 'trip_activated' | 'trip_cancelled' | 'budget_requested' | 'budget_approved' | 'budget_rejected' | 'billing_due'
export type AppNotification = {
  id: string
  kind: NotificationKind
  title: string
  body: string | null
  params: Record<string, unknown> | null
  project_key: string | null
  work_item_key: string | null
  actor_id: string | null
  actor: string | null
  created_at: string
  read_at: string | null
}
export type NotificationPage = { items: AppNotification[]; unread: number }
export type NotificationPref = { kind: NotificationKind; in_app: boolean; email: boolean }
export type Watchers = { watching: boolean; items: { user_id: string; display_name: string }[] }

export const NOTIFICATION_LABEL: Record<NotificationKind, string> = {
  mention: t('Sizden bahsedildi'),
  assigned: t('Size atandı'),
  comment: t('Yeni yorum'),
  status: t('Durum değişti'),
  time_submitted: t('Onayınızı bekleyen zaman'),
  time_approved: t('Zaman girişi onaylandı'),
  time_rejected: t('Zaman girişi reddedildi'),
  deadline_soon: t('Son tarih yaklaşıyor'),
  milestone_soon: t('Kilometre taşı yaklaşıyor'),
  budget_threshold: t('Bütçe eşiği aşıldı'),
  help_raised: t('Yardım istendi'),
  help_taken: t('Yardım talebiniz üstlenildi'),
  help_resolved: t('Yardım talebi çözüldü'),
  help_comment: t('Yardım talebine yorum'),
  trip_proposed: t('Seyahat planı yanıtınızı bekliyor'),
  trip_accepted: t('Seyahat kabul edildi'),
  trip_declined: t('Seyahat reddedildi'),
  trip_activated: t('Seyahatiniz aktifleşti'),
  trip_cancelled: t('Seyahatiniz iptal edildi'),
  budget_requested: t('Onayınızı bekleyen bütçe değişikliği'),
  budget_approved: t('Bütçe değişikliği onaylandı'),
  budget_rejected: t('Bütçe değişikliği reddedildi'),
  billing_due: t('Onayınızı bekleyen hakediş'),
}

// API tokens and service accounts (FR-1002).
export type ApiToken = {
  id: string
  name: string
  scope: 'read' | 'write'
  prefix: string
  user_id: string
  user: string
  user_kind: 'human' | 'service'
  created_at: string
  expires_at: string
  last_used_at: string | null
  revoked_at: string | null
}

// Project status report (FR-802, ADR 0038).
export type ProjectStatusRow = {
  project: Project & { health: 'green' | 'amber' | 'red' | null }
  currency: string
  progress: ProjectDashboard['progress']
  late_count: number
  at_risk_count: number
  budget: (NonNullable<ProjectDashboard['budget']> & { level: string }) | null
  next_milestone: DashboardItem | null
  open_help_requests: number
}
export type ProjectStatusReport = { today: string; projects: ProjectStatusRow[]; truncated: boolean }

// Raise your hand (ADR 0039).
export type HelpUrgency = 'normal' | 'high' | 'blocker'
export type HelpRequest = {
  id: string
  project_key: string
  project_name: string
  work_item_id: string
  work_item_key: string
  work_item_title: string
  requested_by: string
  requester: string
  message: string
  urgency: HelpUrgency
  status: 'open' | 'in_progress' | 'resolved' | 'cancelled'
  helper_id: string | null
  helper: string | null
  taken_at: string | null
  closed_by: string | null
  closed_at: string | null
  resolution: string | null
  created_at: string
  comments: number
  mine: boolean
  can_take: boolean
  can_close: boolean
}

// Comments on help requests (ADR 0049).
export type HelpComment = { id: string; help_request_id: string; work_item_id: string; author_id: string; author: string; body: string; mentions: string[]; created_at: string; edited_at: string | null }

// Percent complete over time (ADR 0041).
export type ProgressHistory = { project_key: string; weighting: 'hours' | 'count'; leaves: number; points: { date: string; percent: number; done: number }[] }

// Progress billing / hakediş (ADR 0045).
export type Contract = { contract_value: number; currency: string; man_days: number | null; target_day_rate: number | null; other_costs: number; hours_per_day: number; start_date: string | null; end_date: string | null; note: string | null; planned_labor: number | null; planned_cost: number | null; planned_margin: number | null; planned_margin_pct: number | null }
export type BillingFigures = { cutoff: string; billed: number; billed_pct: number; complete_pct: number | null; earned: number | null; over_billed: number | null; planned_man_days: number | null; actual_man_days: number; pending_man_days: number; labor_cost: number; other_cost: number; cost: number; planned_cost: number | null; cost_variance: number | null; avg_day_rate: number | null; margin: number; forecast_cost: number | null; forecast_margin: number | null; warnings: string[] }
export type BillingKind = 'advance' | 'progress' | 'final'
export type Billing = { id: string; seq: number; name: string; kind: BillingKind; percent: number; amount: number; due_date: string; milestone_id: string | null; milestone: string | null; note: string | null; status: 'planned' | 'approved'; approved_at: string | null; approved_by: string | null; figures: BillingFigures | null }
export type CostCategory = 'license' | 'hardware' | 'travel' | 'subcontract' | 'other'
export type CostEntry = { id: string; date: string; category: CostCategory; description: string; amount: number; currency: string; created_by: string | null; created_at: string; locked: boolean }
export type ProjectBilling = { project_key: string; contract: Contract | null; billings: Billing[]; today: BillingFigures | null; billed_until: string | null; percent_sum: number; costs: CostEntry[]; can_manage: boolean; can_approve: boolean }

// Business trips and the travel budget (ADR 0052).
export type TravelKind = 'ticket' | 'accommodation' | 'per_diem' | 'vehicle' | 'visa' | 'other'
export type TravelFigures = { kind: TravelKind | ''; budget: number; actual: number; reserved: number; queued: number; remaining: number; level: BudgetLevel }
export type TravelDays = { budget: number | null; used: number; reserved: number; queued: number; remaining: number | null }
export type TravelSummary = { currency: string; as_of: string; kinds: TravelFigures[]; total: TravelFigures; days: TravelDays; missing_fx: string[] }
export type TripStatus = 'draft' | 'pending' | 'accepted' | 'active' | 'done' | 'cancelled'
export type TripCost = { kind: TravelKind; quantity: number; unit_amount: number; currency: string; from_table: boolean }
export type PerDiemRate = { country: string; amount: number; currency: string; updated_by: string | null; updated_at: string }
export type TripTraveller = {
  id: string
  resource_id: string
  user_id: string | null
  name: string
  start_date: string
  end_date: string
  days: number
  status: TripStatus
  decline_reason: string | null
  responded_at: string | null
  activated_at: string | null
  costs: TripCost[]
  expenses: { id: string; date: string; kind: TravelKind; description: string; amount: number; currency: string; locked: boolean }[]
  estimate: number
  actual: number
  conflicts: { kind: 'leave' | 'trip'; start_date: string; end_date: string }[]
  over_budget: TravelKind[]
  visa_required: boolean
  documents?: TripDocuments
}
export type Trip = {
  id: string
  project_key: string
  project_name: string
  currency: string
  work_item_id: string | null
  work_item_key: string | null
  work_item_title: string | null
  purpose: string
  city: string
  country: string
  note: string | null
  created_by: string | null
  travellers: TripTraveller[]
}
export type ProjectTravel = TravelSummary & { project_key: string; trips: Trip[] }
export type TravelReport = {
  as_of: string
  currency: string
  projects: (TravelSummary & { project_key: string; project_name: string; reporting: TravelFigures | null })[]
  kinds: TravelFigures[]
  total: TravelFigures
  days: TravelDays
  trips: { project_key: string; name: string; purpose: string; city: string; country: string; start_date: string; end_date: string; days: number; status: TripStatus; estimate: number; actual: number; currency: string }[]
  missing_fx: string[]
  truncated: boolean
}

// Travel documents (ADR 0053): personal data of the user. A manager gets the
// status only, the traveller also the checks behind it.
export type TripDocuments = { status: 'not_needed' | 'ok' | 'expiring' | 'missing'; checks?: { kind: 'passport' | 'visa' | 'licence'; status: 'ok' | 'expiring' | 'missing' }[] }
export type TravelDocument = {
  kind: 'passport' | 'visa' | 'residence' | 'licence'
  area: string
  valid_from: string | null
  valid_until: string | null
  visa_type: string | null
  entries: 'single' | 'multiple' | null
  classes: string[]
  international: boolean
}
export type TravelDocuments = { citizenships: string[]; documents: TravelDocument[] }
