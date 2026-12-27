// Package perm is the catalogue of permissions a role can grant (FR-106,
// FR-107, ADR 0046). Roles themselves are tenant data (app_role): an
// organization adds, renames and deletes them and ticks which screens and
// functions each may use. Code checks permissions, never role names.
package perm

import (
	"slices"
	"sort"
)

// Key names one permission. Keys are stored in app_role.permissions, so
// never rename one: add a new key and migrate the roles instead.
type Key = string

// Screens: the main navigation entries (and the API that only they use).
const (
	ScreenMyWork    Key = "screen.my_work"   // İşlerim (my work, timesheet, leave)
	ScreenPortfolio Key = "screen.portfolio" // Portföy (multi-project Gantt)
	ScreenHelp      Key = "screen.help"      // Yardım havuzu
	ScreenCalendar  Key = "screen.calendar"  // Takvim (team calendar)
	ScreenResources Key = "screen.resources" // Kaynaklar (resources, capacity, calendars)
	ScreenReports   Key = "screen.reports"   // Raporlar
)

// Project tabs that show money.
const (
	TabBudget  Key = "tab.budget"  // Bütçe
	TabCosts   Key = "tab.costs"   // Maliyet + Kazanılmış değer
	TabBilling Key = "tab.billing" // Hakediş
	TabTravel  Key = "tab.travel"  // Seyahat
)

// Functions.
const (
	DataWrite     Key = "data.write"     // change data at all (else read-only everywhere)
	ProjectCreate Key = "project.create" // create projects
	ProjectAll    Key = "project.all"    // see and manage every project without membership

	UsersView   Key = "users.view"   // see the user list (pickers, team)
	UsersManage Key = "users.manage" // invite, edit, block users, set passwords
	RolesManage Key = "roles.manage" // define roles and their permissions
	TokensAll   Key = "tokens.all"   // everyone's API tokens, service accounts

	ResourcesManage  Key = "resources.manage"  // resources and rate cards
	TravelDocuments  Key = "travel.documents"  // everyone's citizenship, passport, visas, licence (read)
	CalendarsManage  Key = "calendars.manage"  // working calendars, everyone's leave
	PortfoliosManage Key = "portfolios.manage" // define portfolios, programs and their managers
	ApprovalsManage  Key = "approvals.manage"  // who approves what, per organization and project
	FXManage         Key = "fx.manage"         // exchange rates

	TimeLog         Key = "time.log"         // enter own time
	TimeApproveAll  Key = "time.approve_all" // approve time in every project
	TimeSelfApprove Key = "time.self_approve"
	OvertimeApprove Key = "overtime.approve" // approve overtime in every project
	PeriodClose     Key = "period.close"     // month-end close of the organization and every project, time policy
	PeriodReopen    Key = "period.reopen"    // reopen a closed month

	BudgetApprove    Key = "budget.approve"    // approve budget changes in every project
	BillingApprove   Key = "billing.approve"   // approve hakediş in every project
	BillingTemplates Key = "billing.templates" // manage hakediş templates

	ReportsAll Key = "reports.all" // everyone's effort and capacity
)

// Def describes one permission for the role editor.
type Def struct {
	Key   Key    `json:"key"`
	Group string `json:"group"` // screens, projects, people, time, finance
}

// Catalog lists every permission in display order.
var Catalog = []Def{
	{ScreenMyWork, "screens"}, {ScreenPortfolio, "screens"}, {ScreenHelp, "screens"},
	{ScreenCalendar, "screens"}, {ScreenResources, "screens"}, {ScreenReports, "screens"},
	{DataWrite, "projects"}, {ProjectCreate, "projects"}, {ProjectAll, "projects"},
	{TabBudget, "projects"}, {TabCosts, "projects"}, {TabBilling, "projects"}, {TabTravel, "projects"},
	{UsersView, "people"}, {UsersManage, "people"}, {RolesManage, "people"}, {TokensAll, "people"},
	{ResourcesManage, "people"}, {TravelDocuments, "people"}, {CalendarsManage, "people"}, {PortfoliosManage, "people"}, {ApprovalsManage, "people"}, {FXManage, "people"},
	{TimeLog, "time"}, {TimeApproveAll, "time"}, {TimeSelfApprove, "time"}, {OvertimeApprove, "time"},
	{PeriodClose, "time"}, {PeriodReopen, "time"},
	{BudgetApprove, "finance"}, {BillingApprove, "finance"}, {BillingTemplates, "finance"}, {ReportsAll, "finance"},
}

// Known reports whether k is in the catalogue.
func Known(k Key) bool {
	return slices.ContainsFunc(Catalog, func(d Def) bool { return d.Key == k })
}

// All returns every key (the founder's role in a new organization).
func All() []Key {
	out := make([]Key, len(Catalog))
	for i, d := range Catalog {
		out[i] = d.Key
	}
	return out
}

// Preset is a starting role of a new organization (editable and deletable
// like any other; the same six as migration 0026 gave existing ones).
type Preset struct {
	Key, Name   string
	Permissions []Key
}

var screens = []Key{ScreenMyWork, ScreenPortfolio, ScreenHelp, ScreenCalendar, ScreenResources, ScreenReports}
var tabs = []Key{TabBudget, TabCosts, TabBilling, TabTravel}

func join(parts ...[]Key) []Key { return slices.Concat(parts...) }

// Presets are the six roles a new organization starts with (RAYS 2026-12-20).
var Presets = []Preset{
	{"admin", "Yönetici", All()},
	{"pmo", "PMO", join(screens, tabs, []Key{DataWrite, ProjectCreate, ProjectAll, UsersView,
		ResourcesManage, CalendarsManage, PortfoliosManage, ApprovalsManage, FXManage, TimeLog, TimeApproveAll, OvertimeApprove,
		PeriodClose, BudgetApprove, BillingApprove, BillingTemplates, ReportsAll})},
	{"pm", "Proje yöneticisi", join(screens, tabs, []Key{DataWrite, ProjectCreate, UsersView, TimeLog})},
	{"member", "Üye", join(screens, tabs, []Key{DataWrite, UsersView, TimeLog})},
	{"viewer", "İzleyici", join(screens, tabs, []Key{UsersView})},
	// Guests (often customers) do not see the team's calendar.
	{"guest", "Misafir", join([]Key{ScreenMyWork, ScreenPortfolio, ScreenHelp, ScreenResources, ScreenReports}, tabs)},
}

// Keeper is what the organization must never lose: at least one active
// person whose role holds all of these, or nobody can fix roles again.
var Keeper = []Key{UsersManage, RolesManage}

// Set is the permissions of one caller.
type Set map[Key]bool

// Of builds a set from stored keys (unknown keys are kept: harmless).
func Of(keys []string) Set {
	s := make(Set, len(keys))
	for _, k := range keys {
		s[k] = true
	}
	return s
}

// Has reports whether the set grants k.
func (s Set) Has(k Key) bool { return s[k] }

// List returns the keys, sorted.
func (s Set) List() []Key {
	out := make([]Key, 0, len(s))
	for k, ok := range s {
		if ok {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// Normalize drops duplicates and checks every key; it returns the first unknown one.
func Normalize(keys []string) ([]Key, string) {
	out := []Key{}
	for _, k := range keys {
		if !Known(k) {
			return nil, k
		}
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out, ""
}
