package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/auth"
	"github.com/krmylmz/hybrid-pm/internal/mail"
	"github.com/krmylmz/hybrid-pm/internal/perm"
	"github.com/krmylmz/hybrid-pm/internal/project"
	"github.com/krmylmz/hybrid-pm/internal/ratelimit"
)

// SessionCookie holds the opaque session token. HttpOnly, SameSite=Lax.
const SessionCookie = "hpm_session"

const principalKey ctxKey = 100

// PrincipalFrom returns the authenticated caller set by the auth middleware.
func PrincipalFrom(ctx context.Context) (auth.Principal, bool) {
	p, ok := ctx.Value(principalKey).(auth.Principal)
	return p, ok
}

func actor(r *http.Request) project.Actor {
	p, _ := PrincipalFrom(r.Context())
	return project.Actor{TenantID: p.TenantID, UserID: p.UserID, Role: p.Role, Perms: p.Perms}
}

type api struct {
	log           *slog.Logger
	auth          *auth.Service
	projects      *project.Service
	secureCookies bool
	allowSignup   bool

	// clientIPHeader names the trusted proxy header with the caller's IP; "" = TCP peer.
	clientIPHeader string
	loginIP        *ratelimit.Limiter // failed sign-ins per client IP
	loginAccount   *ratelimit.Limiter // sign-in attempts per organization + e-mail
	signupIP       *ratelimit.Limiter // sign-up attempts per client IP
	resetIP        *ratelimit.Limiter // password reset requests per client IP
	resetAccount   *ratelimit.Limiter // password reset requests per organization + e-mail
	tokenIP        *ratelimit.Limiter // failed reset/invite token uses per client IP

	mail      mail.Sender
	publicURL string // base URL for links in e-mails
}

// RateLimits bounds attempts on the unauthenticated auth endpoints (FR-101).
// Counters are in memory, per server instance (see internal/ratelimit).
type RateLimits struct {
	// LoginFailuresPerIP: failed sign-ins from one IP (or IPv6 /64) per LoginWindow.
	// Successful sign-ins do not count, so a whole office behind one NAT
	// address can still sign in in the morning.
	LoginFailuresPerIP int
	// LoginFailuresPerAccount: failed sign-ins for one organization + e-mail
	// per LoginWindow, from any IP. A successful sign-in clears it.
	LoginFailuresPerAccount int
	LoginWindow             time.Duration
	// SignupsPerIP: sign-up attempts from one IP per SignupWindow.
	SignupsPerIP int
	SignupWindow time.Duration
	// Password reset e-mails per client IP and per organization + e-mail
	// per ResetWindow (all requests count, sent or not).
	ResetRequestsPerIP      int
	ResetRequestsPerAccount int
	ResetWindow             time.Duration
	// TokenFailuresPerIP: invalid reset/invite links per IP per LoginWindow.
	TokenFailuresPerIP int
}

// DefaultRateLimits are the production limits.
var DefaultRateLimits = RateLimits{
	LoginFailuresPerIP:      50,
	LoginFailuresPerAccount: 10,
	LoginWindow:             15 * time.Minute,
	SignupsPerIP:            10,
	SignupWindow:            time.Hour,
	ResetRequestsPerIP:      10,
	ResetRequestsPerAccount: 3,
	ResetWindow:             time.Hour,
	TokenFailuresPerIP:      20,
}

func (a *api) setLimits(l RateLimits) {
	a.loginIP = ratelimit.New(l.LoginFailuresPerIP, l.LoginWindow)
	a.loginAccount = ratelimit.New(l.LoginFailuresPerAccount, l.LoginWindow)
	a.signupIP = ratelimit.New(l.SignupsPerIP, l.SignupWindow)
	a.resetIP = ratelimit.New(l.ResetRequestsPerIP, l.ResetWindow)
	a.resetAccount = ratelimit.New(l.ResetRequestsPerAccount, l.ResetWindow)
	a.tokenIP = ratelimit.New(l.TokenFailuresPerIP, l.LoginWindow)
}

func accountKey(tenant, email string) string {
	return strings.ToLower(strings.TrimSpace(tenant)) + "\x00" + strings.ToLower(strings.TrimSpace(email))
}

// tooManyAttempts answers 429 with Retry-After in whole seconds.
func tooManyAttempts(w http.ResponseWriter, retry time.Duration) {
	secs := int((retry + time.Second - 1) / time.Second)
	w.Header().Set("Retry-After", strconv.Itoa(max(secs, 1)))
	writeError(w, http.StatusTooManyRequests, "too_many_attempts", "too many attempts, try again later")
}

// routes registers the tenant-scoped API. Every route except sign-up and
// sign-in runs behind authenticate, which resolves the session to a tenant;
// handlers then use only that tenant (ADR 0002).
func (a *api) routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/auth/signup", a.signup)
	mux.HandleFunc("POST /api/v1/auth/login", a.login)
	mux.Handle("POST /api/v1/auth/logout", a.authenticate(http.HandlerFunc(a.logout)))
	mux.Handle("GET /api/v1/auth/me", a.authenticate(http.HandlerFunc(a.me)))
	mux.Handle("PATCH /api/v1/auth/me", a.authenticate(http.HandlerFunc(a.updateMe)))
	mux.HandleFunc("POST /api/v1/auth/password-reset", a.requestPasswordReset)
	mux.HandleFunc("POST /api/v1/auth/password-reset/confirm", a.confirmPasswordReset)
	// Any role may change its own password, so no authorize here.
	mux.Handle("POST /api/v1/auth/password", a.authenticate(http.HandlerFunc(a.changePassword)))
	mux.HandleFunc("POST /api/v1/auth/invite/inspect", a.inspectInvite)
	mux.HandleFunc("POST /api/v1/auth/invite/accept", a.acceptInvite)

	h := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, a.authenticate(a.authorize(fn))) }
	// self: the caller's own settings, which read-only roles may change too.
	self := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, a.authenticate(fn)) }
	// API tokens and service accounts (FR-1002): managed from a session.
	self("GET /api/v1/api-tokens", a.listTokens)
	self("POST /api/v1/api-tokens", a.createToken)
	self("DELETE /api/v1/api-tokens/{id}", a.revokeToken)
	h("POST /api/v1/service-accounts", a.createServiceAccount)
	// Notifications (FR-901..FR-903): the caller's own center, channels and watching.
	self("GET /api/v1/notifications", a.listNotifications)
	self("POST /api/v1/notifications/read", a.readNotifications)
	self("GET /api/v1/notification-prefs", a.notificationPrefs)
	self("PUT /api/v1/notification-prefs", a.setNotificationPrefs)
	self("GET /api/v1/work-items/{ref}/watchers", a.listWatchers)
	self("PUT /api/v1/work-items/{ref}/watch", a.setWatching(true))
	self("DELETE /api/v1/work-items/{ref}/watch", a.setWatching(false))
	// User administration (FR-105). Listing is open to members (assignee
	// pickers need it); changes are admin-only, checked in auth.Service.
	h("GET /api/v1/users", a.listUsers)
	h("POST /api/v1/users", a.inviteUser)
	h("PATCH /api/v1/users/{id}", a.updateUser)
	h("POST /api/v1/users/{id}/resend-invite", a.resendInvite)
	h("POST /api/v1/users/{id}/password", a.setUserPassword)
	h("GET /api/v1/permissions", a.permissionCatalog)
	h("GET /api/v1/roles", a.listRoles)
	h("POST /api/v1/roles", a.createRole)
	h("PATCH /api/v1/roles/{key}", a.updateRole)
	h("DELETE /api/v1/roles/{key}", a.deleteRole)
	h("GET /api/v1/projects/{key}/blocks", a.listProjectBlocks)
	h("PUT /api/v1/projects/{key}/blocks/{user_id}", a.blockProjectUser)
	h("DELETE /api/v1/projects/{key}/blocks/{user_id}", a.unblockProjectUser)
	h("GET /api/v1/projects", a.listProjects)
	h("POST /api/v1/projects", a.createProject)
	h("GET /api/v1/projects/{key}", a.getProject)
	h("PATCH /api/v1/projects/{key}", a.updateProject)
	h("POST /api/v1/projects/{key}/archive", a.archiveProject(true))
	h("POST /api/v1/projects/{key}/restore", a.archiveProject(false))
	// Project-level roles (FR-106); changes need the project's manager role.
	h("GET /api/v1/projects/{key}/members", a.listMembers)
	h("PUT /api/v1/projects/{key}/members/{user_id}", a.setMember)
	h("DELETE /api/v1/projects/{key}/members/{user_id}", a.removeMember)
	h("GET /api/v1/projects/{key}/work-items", a.listWorkItems)
	h("POST /api/v1/projects/{key}/work-items", a.createWorkItem)
	h("GET /api/v1/work-items/{ref}", a.getWorkItem)
	h("PATCH /api/v1/work-items/{ref}", a.updateWorkItem)
	h("DELETE /api/v1/work-items/{ref}", a.deleteWorkItem)
	h("GET /api/v1/projects/{key}/dependencies", a.listDependencies)
	h("POST /api/v1/projects/{key}/dependencies", a.createDependency)
	h("PATCH /api/v1/dependencies/{id}", a.updateDependency)
	h("DELETE /api/v1/dependencies/{id}", a.deleteDependency)
	// Baselines (FR-405): taking, renaming and deleting need the manager role.
	h("GET /api/v1/projects/{key}/baselines", a.listBaselines)
	h("POST /api/v1/projects/{key}/baselines", a.createBaseline)
	h("PATCH /api/v1/baselines/{id}", a.updateBaseline)
	h("DELETE /api/v1/baselines/{id}", a.deleteBaseline)
	h("GET /api/v1/baselines/{id}/compare", a.compareBaseline)
	// Resources and rate cards (FR-601): listing resources is open to
	// members; changes and rates are for admin and pmo.
	h("GET /api/v1/resources", a.listResources)
	h("POST /api/v1/resources", a.createResource)
	h("PATCH /api/v1/resources/{id}", a.updateResource)
	h("GET /api/v1/rate-cards", a.listRateCards)
	h("POST /api/v1/rate-cards", a.createRateCard)
	h("DELETE /api/v1/rate-cards/{id}", a.deleteRateCard)
	// Manual exchange rates (FR-606): everyone reads, admin and pmo write.
	h("GET /api/v1/fx-rates", a.listFXRates)
	h("PUT /api/v1/fx-rates", a.setFXRate)
	h("DELETE /api/v1/fx-rates/{base}/{quote}/{date}", a.deleteFXRate)
	h("GET /api/v1/per-diem-rates", a.listPerDiemRates)
	h("PUT /api/v1/per-diem-rates/{country}", a.setPerDiemRate)
	h("DELETE /api/v1/per-diem-rates/{country}", a.deletePerDiemRate)
	// Assignments and planned cost (FR-603).
	h("GET /api/v1/work-items/{ref}/assignments", a.listAssignments)
	h("PUT /api/v1/work-items/{ref}/assignments/{resource_id}", a.setAssignment)
	h("DELETE /api/v1/work-items/{ref}/assignments/{resource_id}", a.removeAssignment)
	h("GET /api/v1/projects/{key}/costs", need(perm.TabCosts, a.projectCosts))
	// Budget and budget vs planned vs actual (FR-602, FR-604): project
	// members read; the project's managers edit lines and thresholds.
	h("GET /api/v1/projects/{key}/budget", need(perm.TabBudget, a.projectBudget))
	h("PATCH /api/v1/projects/{key}/budget", a.setBudgetSettings)
	h("POST /api/v1/projects/{key}/budget-lines", a.createBudgetLine)
	h("PATCH /api/v1/budget-lines/{id}", a.updateBudgetLine)
	h("DELETE /api/v1/budget-lines/{id}", a.deleteBudgetLine)
	// Budget changes waiting for approval (ADR 0055).
	h("GET /api/v1/projects/{key}/budget-changes", need(perm.TabBudget, a.projectBudgetChanges))
	h("GET /api/v1/budget-changes", a.pendingBudgetChanges)
	h("POST /api/v1/budget-changes/{id}/decide", a.decideBudgetChange)
	h("POST /api/v1/budget-changes/{id}/withdraw", a.withdrawBudgetChange)
	// Approval rules: who decides which step, organization default and per project.
	h("GET /api/v1/approval-rules", a.approvalDefaults)
	h("PUT /api/v1/approval-rules", a.setApprovalDefaults)
	h("GET /api/v1/projects/{key}/approval-rules", a.projectApprovalRules)
	h("PUT /api/v1/projects/{key}/approval-rules", a.setProjectApprovalRules)
	h("GET /api/v1/billing-approvals", a.pendingBillings)
	// Month close of one project (ADR 0055).
	h("GET /api/v1/projects/{key}/time-periods", a.listProjectPeriods)
	h("POST /api/v1/projects/{key}/time-periods/{month}/close", a.closeProjectPeriod)
	h("POST /api/v1/projects/{key}/time-periods/{month}/reopen", a.reopenProjectPeriod)
	// Backlog and sprints (FR-407, FR-408): managers run sprints; members
	// with write access plan and order items.
	h("GET /api/v1/projects/{key}/sprints", a.listSprints)
	h("POST /api/v1/projects/{key}/sprints", a.createSprint)
	h("PATCH /api/v1/sprints/{id}", a.updateSprint)
	h("DELETE /api/v1/sprints/{id}", a.deleteSprint)
	h("POST /api/v1/sprints/{id}/start", a.startSprint)
	h("POST /api/v1/sprints/{id}/close", a.closeSprint)
	h("GET /api/v1/projects/{key}/backlog", a.backlog)
	h("POST /api/v1/projects/{key}/backlog/move", a.moveBacklog)
	// Work item collaboration (FR-309, FR-311).
	h("GET /api/v1/work-items/{ref}/comments", a.listComments)
	h("POST /api/v1/work-items/{ref}/comments", a.addComment)
	h("PATCH /api/v1/comments/{id}", a.updateComment)
	h("DELETE /api/v1/comments/{id}", a.deleteComment)
	h("GET /api/v1/work-items/{ref}/attachments", a.listAttachments)
	h("POST /api/v1/work-items/{ref}/attachments", a.addAttachment)
	h("GET /api/v1/attachments/{id}", a.getAttachment)
	h("DELETE /api/v1/attachments/{id}", a.deleteAttachment)
	h("GET /api/v1/work-items/{ref}/checklist", a.listChecklist)
	h("POST /api/v1/work-items/{ref}/checklist", a.addChecklistItem)
	h("PATCH /api/v1/checklist/{id}", a.updateChecklistItem)
	h("DELETE /api/v1/checklist/{id}", a.deleteChecklistItem)
	h("GET /api/v1/work-items/{ref}/activity", a.workItemActivity)
	// Sprint reports (FR-803): burn-down / burn-up and velocity.
	h("GET /api/v1/sprints/{id}/report", a.sprintReport)
	h("GET /api/v1/projects/{key}/velocity", a.velocity)
	// Board (FR-409): everyone in the project reads; managers set columns.
	h("GET /api/v1/projects/{key}/board", a.board)
	h("PUT /api/v1/projects/{key}/board/columns", a.setBoardColumns)
	// Earned value against a costed baseline (FR-607, FR-805).
	h("GET /api/v1/projects/{key}/earned-value", need(perm.TabCosts, a.earnedValue))
	// Portfolios and programs (FR-201): everyone reads, admin and pmo define.
	h("GET /api/v1/portfolios", a.listPortfolios)
	h("POST /api/v1/portfolios", a.createPortfolio)
	h("PATCH /api/v1/portfolios/{id}", a.updatePortfolio)
	h("DELETE /api/v1/portfolios/{id}", a.deletePortfolio)
	// Timesheet (FR-503, FR-505..507): own time per day, weekly submit,
	// approval by the project manager (admin / pmo for every project).
	h("GET /api/v1/timesheet", a.myTimesheet)
	h("GET /api/v1/timesheet/items", a.loggableItems)
	// Working calendars (FR-404): everyone reads, admin and pmo define.
	h("GET /api/v1/calendars", a.listCalendars)
	h("POST /api/v1/calendars", a.createCalendar)
	h("GET /api/v1/calendars/{id}", a.getCalendar)
	h("PATCH /api/v1/calendars/{id}", a.updateCalendar)
	h("DELETE /api/v1/calendars/{id}", a.deleteCalendar)
	h("PUT /api/v1/calendars/{id}/days/{day}", a.setCalendarDay)
	h("DELETE /api/v1/calendars/{id}/days/{day}", a.deleteCalendarDay)
	h("POST /api/v1/calendars/{id}/holidays", a.addHolidays)
	// Leave (FR-701): own leave, or anyone's for admin and pmo.
	h("GET /api/v1/leaves", a.listLeaves)
	h("POST /api/v1/leaves", a.createLeave)
	h("DELETE /api/v1/leaves/{id}", a.deleteLeave)
	// Project dashboard (FR-801).
	h("GET /api/v1/projects/{key}/dashboard", a.projectDashboard)
	h("GET /api/v1/projects/{key}/progress-history", a.progressHistory)
	// Effort report (FR-804) and downloads (FR-807): ?format=csv|xlsx.
	h("GET /api/v1/reports/effort", need(perm.ScreenReports, a.effortReport))
	h("GET /api/v1/reports/projects", need(perm.ScreenReports, a.projectStatusReport))
	// Raise your hand (ADR 0039): the help pool everyone in a project sees.
	h("GET /api/v1/help-requests", need(perm.ScreenHelp, a.listHelpRequests))
	h("GET /api/v1/help-requests/count", a.helpRequestCount)
	h("POST /api/v1/work-items/{ref}/help-requests", a.raiseHand)
	h("POST /api/v1/help-requests/{id}/take", a.takeHelpRequest)
	h("POST /api/v1/help-requests/{id}/resolve", a.closeHelpRequest(true))
	h("POST /api/v1/help-requests/{id}/cancel", a.closeHelpRequest(false))
	h("GET /api/v1/help-requests/{id}/comments", a.listHelpComments)
	h("POST /api/v1/help-requests/{id}/comments", a.addHelpComment)
	h("PATCH /api/v1/help-comments/{id}", a.updateHelpComment)
	h("DELETE /api/v1/help-comments/{id}", a.deleteHelpComment)
	// Month-end close of time entry and time rules (FR-506, ADR 0043).
	h("GET /api/v1/time-periods", a.listTimePeriods)
	h("POST /api/v1/time-periods/{month}/close", a.closeTimePeriod)
	h("POST /api/v1/time-periods/{month}/reopen", a.reopenTimePeriod)
	h("GET /api/v1/time-policy", a.getTimePolicy)
	h("PUT /api/v1/time-policy", a.updateTimePolicy)
	// Progress billing / hakediş (ADR 0045).
	h("GET /api/v1/projects/{key}/billing", need(perm.TabBilling, a.projectBilling))
	h("PUT /api/v1/projects/{key}/contract", a.setContract)
	h("POST /api/v1/projects/{key}/billings", a.createBilling)
	h("PATCH /api/v1/billings/{id}", a.updateBilling)
	h("DELETE /api/v1/billings/{id}", a.deleteBilling)
	h("GET /api/v1/billing-templates", a.listBillingTemplates)
	h("POST /api/v1/billing-templates", a.createBillingTemplate)
	h("PUT /api/v1/billing-templates/{id}", a.updateBillingTemplate)
	h("DELETE /api/v1/billing-templates/{id}", a.deleteBillingTemplate)
	h("POST /api/v1/projects/{key}/billing-templates/{id}/apply", need(perm.TabBilling, a.applyBillingTemplate))
	h("POST /api/v1/billings/{id}/approve", a.approveBilling)
	h("POST /api/v1/projects/{key}/cost-entries", a.createCostEntry)
	h("DELETE /api/v1/cost-entries/{id}", a.deleteCostEntry)
	// Business trips and the travel budget (ADR 0052): managers plan and
	// activate; the traveller answers, whatever their role (self).
	h("GET /api/v1/projects/{key}/travel", need(perm.TabTravel, a.projectTravel))
	h("PUT /api/v1/projects/{key}/travel/settings", a.setTravelSettings)
	h("POST /api/v1/projects/{key}/trips", a.createTrip)
	h("PATCH /api/v1/trips/{id}", a.updateTrip)
	h("DELETE /api/v1/trips/{id}", a.deleteTrip)
	h("POST /api/v1/trips/{id}/travellers", a.addTraveller)
	h("PATCH /api/v1/trip-travellers/{id}", a.updateTraveller)
	h("DELETE /api/v1/trip-travellers/{id}", a.removeTraveller)
	h("POST /api/v1/trip-travellers/{id}/send", a.moveTraveller("send"))
	h("POST /api/v1/trip-travellers/{id}/activate", a.moveTraveller("activate"))
	h("POST /api/v1/trip-travellers/{id}/complete", a.moveTraveller("complete"))
	h("POST /api/v1/trip-travellers/{id}/cancel", a.moveTraveller("cancel"))
	h("POST /api/v1/trip-travellers/{id}/expenses", a.addTripExpense)
	self("GET /api/v1/my-trips", a.myTrips)
	self("POST /api/v1/trip-travellers/{id}/accept", a.answerTrip(true))
	self("POST /api/v1/trip-travellers/{id}/decline", a.answerTrip(false))
	// Travel documents (ADR 0053): the person's own, and read-only for roles
	// with travel.documents. Never through an API token.
	self("GET /api/v1/my-travel-documents", a.myTravelDocuments)
	self("PUT /api/v1/my-travel-documents", a.setMyTravelDocuments)
	h("GET /api/v1/users/{id}/travel-documents", need(perm.TravelDocuments, a.userTravelDocuments))
	h("GET /api/v1/reports/travel", need(perm.ScreenReports, need(perm.TabTravel, a.travelReport)))
	h("GET /api/v1/projects/{key}/work-items/export", a.exportWorkItems)
	// MS Project XML (FR-1004): import {xml, dry_run} (managers), export as a file.
	h("POST /api/v1/projects/{key}/import/msproject", a.importMSProject)
	h("GET /api/v1/projects/{key}/export/msproject", a.exportMSProject)
	h("POST /api/v1/projects/{key}/import/jira", a.importJira)
	// Bulk edit (FR-310): {ids, patch} or {ids, delete: true}, all or nothing.
	h("POST /api/v1/projects/{key}/work-items/bulk", a.bulkEditWorkItems)
	// Capacity and resource load (FR-701, FR-702): ?from=&weeks= (<= 26).
	h("GET /api/v1/capacity", need(perm.ScreenResources, a.capacity))
	// Team calendar (ADR 0051): person x day, ?from=&to= (<= 371 days).
	h("GET /api/v1/team-calendar", need(perm.ScreenCalendar, a.teamCalendar))
	// My work (FR-502): the caller's items across projects, ?today=&done=true.
	h("GET /api/v1/my-work", need(perm.ScreenMyWork, a.myWork))
	h("POST /api/v1/timesheet/submit", need(perm.TimeLog, a.submitTimesheet))
	h("POST /api/v1/time-entries", need(perm.TimeLog, a.createTimeEntry))
	h("PATCH /api/v1/time-entries/{id}", need(perm.TimeLog, a.updateTimeEntry))
	h("DELETE /api/v1/time-entries/{id}", need(perm.TimeLog, a.deleteTimeEntry))
	h("GET /api/v1/time-approvals", a.pendingApprovals)
	h("POST /api/v1/time-approvals", a.decideTimeEntries)
	// Multi-project Gantt (FR-410): ?projects=A,B or ?portfolio=<id>.
	h("GET /api/v1/gantt", need(perm.ScreenPortfolio, a.multiGantt))
	h("GET /api/v1/projects/{key}/schedule", a.schedule(false))
	h("POST /api/v1/projects/{key}/schedule", a.schedule(true))
}

// authenticate resolves the session cookie (browser) or bearer token (API
// clients) to a principal, or answers 401.
func (a *api) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := ""
		if c, err := r.Cookie(SessionCookie); err == nil {
			token = c.Value
		}
		if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
			token = strings.TrimPrefix(h, "Bearer ")
		}
		if token == "" {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "sign in required")
			return
		}
		p, err := a.auth.Authenticate(r.Context(), token)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		// A read-scoped API token never writes, not even personal settings.
		if p.Scope == "read" && r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeError(w, http.StatusForbidden, "token_read_only", "this API token is read-only")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
	})
}

// authorize applies the system role rule (FR-106): viewer and guest may
// read but not change anything. Project-level roles are checked in
// project.Service, which knows the project.
func (a *api) authorize(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, _ := PrincipalFrom(r.Context())
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !p.CanWrite() {
			writeError(w, http.StatusForbidden, "forbidden", "your role is read-only")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requireJSON rejects API writes whose body is not JSON. HTML forms cannot
// send application/json cross-site, so together with SameSite=Lax cookies
// this blocks CSRF without a token.
func requireJSON(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch:
			if strings.HasPrefix(r.URL.Path, "/api/") {
				mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
				if mt == "application/octet-stream" && r.Method == http.MethodPost && uploadPath.MatchString(r.URL.Path) {
					break
				}
				if mt != "application/json" {
					writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// decode reads a JSON body (max 1 MiB) and rejects unknown fields.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeMax(w, r, v, 1<<20)
}

// decodeMax is decode with another body limit (imports carry whole files).
func decodeMax(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		msg := "invalid JSON body" //servertext
		if !errors.Is(err, io.EOF) {
			msg = "invalid JSON body: " + err.Error() //servertext
		}
		writeError(w, http.StatusBadRequest, "bad_request", msg)
		return false
	}
	return true
}

// fail maps domain errors to HTTP responses; anything unknown is a logged 500.
func (a *api) fail(w http.ResponseWriter, r *http.Request, err error) {
	if e, ok := apperr.As(err); ok {
		status := map[apperr.Kind]int{
			apperr.KindValidation: http.StatusUnprocessableEntity,
			apperr.KindNotFound:   http.StatusNotFound,
			apperr.KindConflict:   http.StatusConflict,
			apperr.KindForbidden:  http.StatusForbidden,
		}[e.Kind]
		if status == 0 {
			status = http.StatusBadRequest
		}
		writeJSON(w, status, errorBody{Error: errorDetail{Code: e.Code, Message: e.Msg, Field: e.Field}})
		return
	}
	switch {
	case errors.Is(err, auth.ErrBadCredentials):
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "organization, e-mail or password is wrong")
	case errors.Is(err, auth.ErrUnauthenticated):
		writeError(w, http.StatusUnauthorized, "unauthenticated", "sign in required")
	case errors.Is(err, context.Canceled):
		// client went away; nothing useful to send
	default:
		a.log.Error("request failed", "err", err, "path", r.URL.Path, "req_id", RequestID(r.Context()))
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

// ---- auth ----

func (a *api) setSession(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: SessionCookie, Value: token, Path: "/",
		MaxAge:   int(a.auth.SessionTTL.Seconds()),
		HttpOnly: true, Secure: a.secureCookies, SameSite: http.SameSiteLaxMode,
	})
}

func (a *api) clearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: SessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: a.secureCookies, SameSite: http.SameSiteLaxMode,
	})
}

func (a *api) signup(w http.ResponseWriter, r *http.Request) {
	if !a.allowSignup {
		writeError(w, http.StatusForbidden, "signup_disabled", "sign-up is disabled on this server")
		return
	}
	if ok, retry := a.signupIP.Allow(clientIP(r, a.clientIPHeader)); !ok {
		tooManyAttempts(w, retry)
		return
	}
	var in auth.SignupInput
	if !decode(w, r, &in) {
		return
	}
	token, p, err := a.auth.Signup(r.Context(), in, r.UserAgent())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.setSession(w, token)
	a.writeMe(w, r, http.StatusCreated, p)
}

func (a *api) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Tenant   string `json:"tenant"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	// Reserve an attempt on both counters before the (slow, CPU-bound)
	// password check, so parallel requests cannot slip past the limit; give
	// it back below when the attempt turns out not to be a failure.
	ip := clientIP(r, a.clientIPHeader)
	account := accountKey(in.Tenant, in.Email)
	if ok, retry := a.loginIP.Allow(ip); !ok {
		a.log.Warn("sign-in rate limited", "scope", "ip", "ip", ip, "req_id", RequestID(r.Context()))
		tooManyAttempts(w, retry)
		return
	}
	if ok, retry := a.loginAccount.Allow(account); !ok {
		a.loginIP.Undo(ip)
		a.log.Warn("sign-in rate limited", "scope", "account", "ip", ip, "req_id", RequestID(r.Context()))
		tooManyAttempts(w, retry)
		return
	}
	token, p, err := a.auth.Login(r.Context(), in.Tenant, in.Email, in.Password, r.UserAgent())
	if err != nil {
		if errors.Is(err, auth.ErrBadCredentials) {
			a.log.Info("sign-in failed", "ip", ip, "req_id", RequestID(r.Context()))
		} else {
			a.loginIP.Undo(ip)
			a.loginAccount.Undo(account)
		}
		a.fail(w, r, err)
		return
	}
	a.loginIP.Undo(ip)
	a.loginAccount.Reset(account)
	a.setSession(w, token)
	a.writeMe(w, r, http.StatusOK, p)
}

func (a *api) logout(w http.ResponseWriter, r *http.Request) {
	p, _ := PrincipalFrom(r.Context())
	if err := a.auth.Logout(r.Context(), p); err != nil {
		a.fail(w, r, err)
		return
	}
	a.clearSession(w)
	w.WriteHeader(http.StatusNoContent)
}

// requestPasswordReset e-mails a reset link (FR-101). It answers 202 whether
// or not the account exists, so it cannot be used to discover accounts.
func (a *api) requestPasswordReset(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Tenant string `json:"tenant"`
		Email  string `json:"email"`
	}
	if !decode(w, r, &in) {
		return
	}
	if ok, retry := a.resetIP.Allow(clientIP(r, a.clientIPHeader)); !ok {
		tooManyAttempts(w, retry)
		return
	}
	if ok, retry := a.resetAccount.Allow(accountKey(in.Tenant, in.Email)); !ok {
		tooManyAttempts(w, retry)
		return
	}
	token, to, ok, err := a.auth.RequestPasswordReset(r.Context(), in.Tenant, in.Email)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if ok {
		a.sendMail(a.passwordResetMail(to, token))
	}
	writeJSON(w, http.StatusAccepted, map[string]any{})
}

func (a *api) confirmPasswordReset(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	if a.tokenGuard(w, r, func() error { return a.auth.ResetPassword(r.Context(), in.Token, in.Password) }) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *api) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !decode(w, r, &in) {
		return
	}
	p, _ := PrincipalFrom(r.Context())
	key := "user\x00" + p.UserID
	if ok, retry := a.loginAccount.Allow(key); !ok {
		tooManyAttempts(w, retry)
		return
	}
	err := a.auth.ChangePassword(r.Context(), p, in.CurrentPassword, in.NewPassword)
	if errors.Is(err, auth.ErrBadCredentials) {
		writeError(w, http.StatusUnprocessableEntity, "invalid_current_password", "current password is wrong")
		return
	}
	a.loginAccount.Undo(key)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) me(w http.ResponseWriter, r *http.Request) {
	p, _ := PrincipalFrom(r.Context())
	a.writeMe(w, r, http.StatusOK, p)
}

// updateMe changes the caller's own settings; for now the language.
func (a *api) updateMe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Locale      *string `json:"locale"`
		DisplayName *string `json:"display_name"`
		Theme       *string `json:"theme"`
	}
	if !decode(w, r, &in) {
		return
	}
	p, _ := PrincipalFrom(r.Context())
	if in.Locale != nil {
		if err := a.auth.SetLocale(r.Context(), p, *in.Locale); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if in.DisplayName != nil {
		if err := a.auth.SetDisplayName(r.Context(), p, *in.DisplayName); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if in.Theme != nil {
		if err := a.auth.SetTheme(r.Context(), p, *in.Theme); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	a.writeMe(w, r, http.StatusOK, p)
}

func (a *api) writeMe(w http.ResponseWriter, r *http.Request, status int, p auth.Principal) {
	u, t, err := a.auth.Me(r.Context(), p)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, status, map[string]any{"user": u, "tenant": t})
}

// ---- users and invitations (FR-105) ----

func (a *api) listUsers(w http.ResponseWriter, r *http.Request) {
	p, _ := PrincipalFrom(r.Context())
	if !p.Can(perm.UsersView) && !p.Can(perm.UsersManage) {
		writeError(w, http.StatusForbidden, "forbidden", "your role cannot see the user list")
		return
	}
	users, err := a.auth.ListUsers(r.Context(), p)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": users})
}

func (a *api) inviteUser(w http.ResponseWriter, r *http.Request) {
	var in auth.InviteInput
	if !decode(w, r, &in) {
		return
	}
	p, _ := PrincipalFrom(r.Context())
	u, token, err := a.auth.Invite(r.Context(), p, in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.sendInvite(r, p, u, token)
	w.Header().Set("Location", "/api/v1/users/"+u.ID)
	writeJSON(w, http.StatusCreated, u)
}

func (a *api) resendInvite(w http.ResponseWriter, r *http.Request) {
	p, _ := PrincipalFrom(r.Context())
	u, token, err := a.auth.ResendInvite(r.Context(), p, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.sendInvite(r, p, u, token)
	writeJSON(w, http.StatusOK, u)
}

func (a *api) sendInvite(r *http.Request, p auth.Principal, u auth.UserAdmin, token string) {
	inviter, tenant, err := a.auth.Me(r.Context(), p)
	if err != nil {
		a.log.Error("invite mail: load inviter", "err", err)
		return
	}
	a.sendMail(a.inviteMail(u, inviter.DisplayName, tenant.Name, token))
}

func (a *api) updateUser(w http.ResponseWriter, r *http.Request) {
	var in auth.UserPatch
	if !decode(w, r, &in) {
		return
	}
	p, _ := PrincipalFrom(r.Context())
	u, err := a.auth.UpdateUser(r.Context(), p, r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

// tokenGuard applies the bad-token limit around fn (reset and invite links).
func (a *api) tokenGuard(w http.ResponseWriter, r *http.Request, fn func() error) bool {
	ip := clientIP(r, a.clientIPHeader)
	if ok, retry := a.tokenIP.Check(ip); !ok {
		tooManyAttempts(w, retry)
		return false
	}
	if err := fn(); err != nil {
		if errors.Is(err, auth.ErrInvalidToken) {
			a.tokenIP.Add(ip)
		}
		a.fail(w, r, err)
		return false
	}
	return true
}

func (a *api) inspectInvite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &in) {
		return
	}
	var info auth.InviteInfo
	if a.tokenGuard(w, r, func() (err error) {
		info, err = a.auth.InspectInvite(r.Context(), in.Token)
		return err
	}) {
		writeJSON(w, http.StatusOK, info)
	}
}

func (a *api) acceptInvite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token       string `json:"token"`
		Password    string `json:"password"`
		DisplayName string `json:"display_name"`
	}
	if !decode(w, r, &in) {
		return
	}
	var token string
	var p auth.Principal
	if a.tokenGuard(w, r, func() (err error) {
		token, p, err = a.auth.AcceptInvite(r.Context(), in.Token, in.Password, in.DisplayName, r.UserAgent())
		return err
	}) {
		a.setSession(w, token)
		a.writeMe(w, r, http.StatusOK, p)
	}
}

// ---- projects ----

func (a *api) listProjects(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.ListProjects(r.Context(), actor(r), r.URL.Query().Get("archived") == "true")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *api) createProject(w http.ResponseWriter, r *http.Request) {
	var in project.ProjectCreate
	if !decode(w, r, &in) {
		return
	}
	p, err := a.projects.CreateProject(r.Context(), actor(r), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/projects/"+p.Key)
	writeJSON(w, http.StatusCreated, p)
}

func (a *api) getProject(w http.ResponseWriter, r *http.Request) {
	p, err := a.projects.GetProject(r.Context(), actor(r), r.PathValue("key"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (a *api) updateProject(w http.ResponseWriter, r *http.Request) {
	var in project.ProjectPatch
	if !decode(w, r, &in) {
		return
	}
	p, err := a.projects.UpdateProject(r.Context(), actor(r), r.PathValue("key"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (a *api) archiveProject(archived bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := a.projects.SetArchived(r.Context(), actor(r), r.PathValue("key"), archived)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, p)
	}
}

// ---- project members (FR-106) ----

func (a *api) listMembers(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.ListMembers(r.Context(), actor(r), r.PathValue("key"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *api) setMember(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Role string `json:"role"`
	}
	if !decode(w, r, &in) {
		return
	}
	m, err := a.projects.SetMember(r.Context(), actor(r), r.PathValue("key"), r.PathValue("user_id"), in.Role)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (a *api) removeMember(w http.ResponseWriter, r *http.Request) {
	if err := a.projects.RemoveMember(r.Context(), actor(r), r.PathValue("key"), r.PathValue("user_id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- work items ----

func (a *api) listWorkItems(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.ListWorkItems(r.Context(), actor(r), r.PathValue("key"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *api) createWorkItem(w http.ResponseWriter, r *http.Request) {
	var in project.WorkItemCreate
	if !decode(w, r, &in) {
		return
	}
	item, err := a.projects.CreateWorkItem(r.Context(), actor(r), r.PathValue("key"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/work-items/"+item.Key)
	writeJSON(w, http.StatusCreated, item)
}

func (a *api) getWorkItem(w http.ResponseWriter, r *http.Request) {
	item, err := a.projects.GetWorkItem(r.Context(), actor(r), r.PathValue("ref"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (a *api) updateWorkItem(w http.ResponseWriter, r *http.Request) {
	var in project.WorkItemPatch
	if !decode(w, r, &in) {
		return
	}
	item, err := a.projects.UpdateWorkItem(r.Context(), actor(r), r.PathValue("ref"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (a *api) deleteWorkItem(w http.ResponseWriter, r *http.Request) {
	if err := a.projects.DeleteWorkItem(r.Context(), actor(r), r.PathValue("ref")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- dependencies and scheduling (FR-307, FR-401..404) ----

func (a *api) listDependencies(w http.ResponseWriter, r *http.Request) {
	deps, err := a.projects.ListDependencies(r.Context(), actor(r), r.PathValue("key"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": deps})
}

func (a *api) createDependency(w http.ResponseWriter, r *http.Request) {
	var in project.DependencyCreate
	if !decode(w, r, &in) {
		return
	}
	d, err := a.projects.CreateDependency(r.Context(), actor(r), r.PathValue("key"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/dependencies/"+d.ID)
	writeJSON(w, http.StatusCreated, d)
}

func (a *api) updateDependency(w http.ResponseWriter, r *http.Request) {
	var in project.DependencyPatch
	if !decode(w, r, &in) {
		return
	}
	d, err := a.projects.UpdateDependency(r.Context(), actor(r), r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (a *api) deleteDependency(w http.ResponseWriter, r *http.Request) {
	if err := a.projects.DeleteDependency(r.Context(), actor(r), r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// schedule computes the project schedule; save=true (POST) writes the
// dates to the work items, GET only previews.
func (a *api) schedule(save bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		res, err := a.projects.Schedule(r.Context(), actor(r), r.PathValue("key"), save)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	}
}

// ---- baselines (FR-405) ----

func (a *api) listBaselines(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.ListBaselines(r.Context(), actor(r), r.PathValue("key"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *api) createBaseline(w http.ResponseWriter, r *http.Request) {
	var in project.BaselineCreate
	if !decode(w, r, &in) {
		return
	}
	b, err := a.projects.CreateBaseline(r.Context(), actor(r), r.PathValue("key"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/baselines/"+b.ID)
	writeJSON(w, http.StatusCreated, b)
}

func (a *api) updateBaseline(w http.ResponseWriter, r *http.Request) {
	var in project.BaselinePatch
	if !decode(w, r, &in) {
		return
	}
	b, err := a.projects.UpdateBaseline(r.Context(), actor(r), r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (a *api) deleteBaseline(w http.ResponseWriter, r *http.Request) {
	if err := a.projects.DeleteBaseline(r.Context(), actor(r), r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) compareBaseline(w http.ResponseWriter, r *http.Request) {
	c, err := a.projects.CompareBaseline(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// ---- resources, rate cards, assignments and planned cost (FR-601, FR-603) ----

func (a *api) listResources(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.ListResources(r.Context(), actor(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *api) createResource(w http.ResponseWriter, r *http.Request) {
	var in project.ResourceCreate
	if !decode(w, r, &in) {
		return
	}
	res, err := a.projects.CreateResource(r.Context(), actor(r), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/resources/"+res.ID)
	writeJSON(w, http.StatusCreated, res)
}

func (a *api) updateResource(w http.ResponseWriter, r *http.Request) {
	var in project.ResourcePatch
	if !decode(w, r, &in) {
		return
	}
	res, err := a.projects.UpdateResource(r.Context(), actor(r), r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (a *api) listRateCards(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.ListRateCards(r.Context(), actor(r), r.URL.Query().Get("resource_id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *api) createRateCard(w http.ResponseWriter, r *http.Request) {
	var in project.RateCardCreate
	if !decode(w, r, &in) {
		return
	}
	rc, err := a.projects.CreateRateCard(r.Context(), actor(r), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, rc)
}

func (a *api) deleteRateCard(w http.ResponseWriter, r *http.Request) {
	if err := a.projects.DeleteRateCard(r.Context(), actor(r), r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) listAssignments(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.ListAssignments(r.Context(), actor(r), r.PathValue("ref"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *api) setAssignment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PlannedHours *float64 `json:"planned_hours"`
	}
	if !decode(w, r, &in) {
		return
	}
	as, err := a.projects.SetAssignment(r.Context(), actor(r), r.PathValue("ref"), r.PathValue("resource_id"), in.PlannedHours)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, as)
}

func (a *api) removeAssignment(w http.ResponseWriter, r *http.Request) {
	if err := a.projects.RemoveAssignment(r.Context(), actor(r), r.PathValue("ref"), r.PathValue("resource_id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) projectCosts(w http.ResponseWriter, r *http.Request) {
	c, err := a.projects.ProjectCosts(r.Context(), actor(r), r.PathValue("key"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (a *api) projectBudget(w http.ResponseWriter, r *http.Request) {
	b, err := a.projects.ProjectBudget(r.Context(), actor(r), r.PathValue("key"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (a *api) setBudgetSettings(w http.ResponseWriter, r *http.Request) {
	var in project.BudgetSettings
	if !decode(w, r, &in) {
		return
	}
	out, err := a.projects.SetBudgetSettings(r.Context(), actor(r), r.PathValue("key"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) createBudgetLine(w http.ResponseWriter, r *http.Request) {
	var in project.BudgetLineCreate
	if !decode(w, r, &in) {
		return
	}
	l, c, err := a.projects.CreateBudgetLine(r.Context(), actor(r), r.PathValue("key"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if c != nil { // waits for approval
		writeJSON(w, http.StatusAccepted, c)
		return
	}
	writeJSON(w, http.StatusCreated, l)
}

func (a *api) updateBudgetLine(w http.ResponseWriter, r *http.Request) {
	var in project.BudgetLinePatch
	if !decode(w, r, &in) {
		return
	}
	l, c, err := a.projects.UpdateBudgetLine(r.Context(), actor(r), r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if c != nil {
		writeJSON(w, http.StatusAccepted, c)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

func (a *api) deleteBudgetLine(w http.ResponseWriter, r *http.Request) {
	c, err := a.projects.DeleteBudgetLine(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if c != nil {
		writeJSON(w, http.StatusAccepted, c)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) listSprints(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.ListSprints(r.Context(), actor(r), r.PathValue("key"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *api) createSprint(w http.ResponseWriter, r *http.Request) {
	var in project.SprintCreate
	if !decode(w, r, &in) {
		return
	}
	sp, err := a.projects.CreateSprint(r.Context(), actor(r), r.PathValue("key"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, sp)
}

func (a *api) updateSprint(w http.ResponseWriter, r *http.Request) {
	var in project.SprintPatch
	if !decode(w, r, &in) {
		return
	}
	sp, err := a.projects.UpdateSprint(r.Context(), actor(r), r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sp)
}

func (a *api) deleteSprint(w http.ResponseWriter, r *http.Request) {
	if err := a.projects.DeleteSprint(r.Context(), actor(r), r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) startSprint(w http.ResponseWriter, r *http.Request) {
	sp, err := a.projects.StartSprint(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sp)
}

func (a *api) closeSprint(w http.ResponseWriter, r *http.Request) {
	var in project.SprintClose
	if !decode(w, r, &in) {
		return
	}
	res, err := a.projects.CloseSprint(r.Context(), actor(r), r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (a *api) backlog(w http.ResponseWriter, r *http.Request) {
	b, err := a.projects.ProjectBacklog(r.Context(), actor(r), r.PathValue("key"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (a *api) moveBacklog(w http.ResponseWriter, r *http.Request) {
	var in project.BacklogMove
	if !decode(w, r, &in) {
		return
	}
	b, err := a.projects.MoveBacklogItems(r.Context(), actor(r), r.PathValue("key"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (a *api) sprintReport(w http.ResponseWriter, r *http.Request) {
	rep, err := a.projects.SprintReport(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (a *api) velocity(w http.ResponseWriter, r *http.Request) {
	v, err := a.projects.ProjectVelocity(r.Context(), actor(r), r.PathValue("key"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *api) board(w http.ResponseWriter, r *http.Request) {
	b, err := a.projects.ProjectBoard(r.Context(), actor(r), r.PathValue("key"), r.URL.Query().Get("sprint"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (a *api) setBoardColumns(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Columns []project.BoardColumn `json:"columns"`
	}
	if !decode(w, r, &in) {
		return
	}
	cols, err := a.projects.SetBoardColumns(r.Context(), actor(r), r.PathValue("key"), in.Columns)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"columns": cols})
}

func (a *api) earnedValue(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ev, err := a.projects.EarnedValue(r.Context(), actor(r), r.PathValue("key"), q.Get("baseline"), q.Get("date"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

func (a *api) multiGantt(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var f project.MultiGanttFilter
	for _, k := range strings.Split(q.Get("projects"), ",") {
		if k = strings.ToUpper(strings.TrimSpace(k)); k != "" {
			f.Keys = append(f.Keys, k)
		}
	}
	f.PortfolioID = q.Get("portfolio")
	g, err := a.projects.MultiGantt(r.Context(), actor(r), f)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, g)
}

// ---- exchange rates (FR-606) ----

func (a *api) listFXRates(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, err := a.projects.ListFXRates(r.Context(), actor(r), project.FXFilter{
		Currency: strings.ToUpper(q.Get("currency")), From: q.Get("from"), To: q.Get("to")})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *api) setFXRate(w http.ResponseWriter, r *http.Request) {
	var in project.FXRateInput
	if !decode(w, r, &in) {
		return
	}
	in.Base, in.Quote = strings.ToUpper(strings.TrimSpace(in.Base)), strings.ToUpper(strings.TrimSpace(in.Quote))
	f, err := a.projects.SetFXRate(r.Context(), actor(r), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

func (a *api) deleteFXRate(w http.ResponseWriter, r *http.Request) {
	err := a.projects.DeleteFXRate(r.Context(), actor(r), strings.ToUpper(r.PathValue("base")), strings.ToUpper(r.PathValue("quote")), r.PathValue("date"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- portfolios and programs (FR-201) ----

func (a *api) listPortfolios(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.ListPortfolios(r.Context(), actor(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *api) createPortfolio(w http.ResponseWriter, r *http.Request) {
	var in project.PortfolioCreate
	if !decode(w, r, &in) {
		return
	}
	f, err := a.projects.CreatePortfolio(r.Context(), actor(r), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, f)
}

func (a *api) updatePortfolio(w http.ResponseWriter, r *http.Request) {
	var in project.PortfolioPatch
	if !decode(w, r, &in) {
		return
	}
	f, err := a.projects.UpdatePortfolio(r.Context(), actor(r), r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

func (a *api) deletePortfolio(w http.ResponseWriter, r *http.Request) {
	if err := a.projects.DeletePortfolio(r.Context(), actor(r), r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) myWork(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := a.projects.MyWorkList(r.Context(), actor(r), q.Get("today"), q.Get("done") == "true")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) myTimesheet(w http.ResponseWriter, r *http.Request) {
	t, err := a.projects.MyTimesheet(r.Context(), actor(r), r.URL.Query().Get("week"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// loggableItems is the timesheet's work item picker: ?q= matches key,
// title or project name; ?limit= 1-50 (default 20).
func (a *api) loggableItems(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := a.projects.SearchLoggableItems(r.Context(), actor(r), r.URL.Query().Get("q"), limit)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *api) submitTimesheet(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Week string `json:"week"`
	}
	if !decode(w, r, &in) {
		return
	}
	res, err := a.projects.SubmitWeek(r.Context(), actor(r), in.Week)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (a *api) createTimeEntry(w http.ResponseWriter, r *http.Request) {
	var in project.TimeEntryCreate
	if !decode(w, r, &in) {
		return
	}
	e, err := a.projects.CreateTimeEntry(r.Context(), actor(r), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, e)
}

func (a *api) updateTimeEntry(w http.ResponseWriter, r *http.Request) {
	var in project.TimeEntryPatch
	if !decode(w, r, &in) {
		return
	}
	e, err := a.projects.UpdateTimeEntry(r.Context(), actor(r), r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (a *api) deleteTimeEntry(w http.ResponseWriter, r *http.Request) {
	if err := a.projects.DeleteTimeEntry(r.Context(), actor(r), r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) pendingApprovals(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.PendingApprovals(r.Context(), actor(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *api) decideTimeEntries(w http.ResponseWriter, r *http.Request) {
	var in project.ApprovalAction
	if !decode(w, r, &in) {
		return
	}
	n, err := a.projects.DecideEntries(r.Context(), actor(r), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"decided": n})
}
