// Package msproject reads and writes Microsoft Project XML (MSPDI, the
// "XML format" of Save As in MS Project) for FR-1004. It is pure: no I/O,
// no database. Tasks, outline, dates, durations, milestones, constraints,
// deadlines, work, % complete, notes, predecessor links, work resources
// (name, e-mail, group, standard rate, max units) and their assignments are
// read (ADR 0031, ADR 0037).
package msproject

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/krmylmz/hybrid-pm/internal/importlog"
)

// Namespace of MSPDI documents.
const Namespace = "http://schemas.microsoft.com/project"

// HoursPerDay converts MS Project durations (stored in hours) to working
// days. MS Project's default is 8; the file's own value wins when present.
const HoursPerDay = 8.0

// Task is one task in tool-neutral form.
type Task struct {
	UID             int
	Name            string
	OutlineLevel    int // 1 = top level
	Summary         bool
	Milestone       bool
	Start           string // YYYY-MM-DD, "" = unknown
	Finish          string
	DurationDays    int
	WorkHours       float64 // 0 = none
	PercentComplete int
	Deadline        string
	ConstraintType  string // asap, alap, must_start_on, must_finish_on, start/finish_no_earlier/later_than
	ConstraintDate  string
	Notes           string
	Links           []Link // predecessors of this task
}

// Link is a predecessor link: Pred is the predecessor's UID.
type Link struct {
	Pred    int
	Type    string // FS, SS, FF, SF
	LagDays int
}

// Resource is a work resource (a person or a role). Material and cost
// resources are left out with a note.
type Resource struct {
	UID          int
	Name         string
	Email        string
	Group        string
	StandardRate float64 // per hour, in the file's currency; 0 = none
	MaxUnits     float64 // 1 = full time
}

// Assignment puts a resource on a task.
type Assignment struct {
	TaskUID, ResourceUID int
	WorkHours            float64 // planned work; 0 = not given
	Units                float64
}

// File is a parsed document.
type File struct {
	Name        string
	Start       string
	Currency    string // CurrencyCode, "" if absent
	HoursPerDay float64
	Tasks       []Task
	Resources   []Resource
	Assignments []Assignment
	Notes       []importlog.Note
}

type xmlProject struct {
	XMLName       xml.Name  `xml:"Project"`
	Name          string    `xml:"Name"`
	Title         string    `xml:"Title"`
	StartDate     string    `xml:"StartDate"`
	MinutesPerDay int       `xml:"MinutesPerDay"`
	CurrencyCode  string    `xml:"CurrencyCode"`
	Tasks         []xmlTask `xml:"Tasks>Task"`
	Resources     []struct {
		UID          int      `xml:"UID"`
		Name         string   `xml:"Name"`
		Type         *int     `xml:"Type"` // 0 material, 1 work (default), 2 cost
		IsNull       int      `xml:"IsNull"`
		EmailAddress string   `xml:"EmailAddress"`
		Group        string   `xml:"Group"`
		StandardRate float64  `xml:"StandardRate"`
		MaxUnits     *float64 `xml:"MaxUnits"`
	} `xml:"Resources>Resource"`
	Assignments []struct {
		TaskUID     int      `xml:"TaskUID"`
		ResourceUID int      `xml:"ResourceUID"`
		Work        string   `xml:"Work"`
		Units       *float64 `xml:"Units"`
	} `xml:"Assignments>Assignment"`
}

type xmlTask struct {
	UID             int       `xml:"UID"`
	ID              int       `xml:"ID"`
	Name            string    `xml:"Name"`
	OutlineLevel    int       `xml:"OutlineLevel"`
	Summary         int       `xml:"Summary"`
	Milestone       int       `xml:"Milestone"`
	Start           string    `xml:"Start"`
	Finish          string    `xml:"Finish"`
	Duration        string    `xml:"Duration"`
	Work            string    `xml:"Work"`
	PercentComplete int       `xml:"PercentComplete"`
	Deadline        string    `xml:"Deadline"`
	ConstraintType  *int      `xml:"ConstraintType"`
	ConstraintDate  string    `xml:"ConstraintDate"`
	Notes           string    `xml:"Notes"`
	IsNull          int       `xml:"IsNull"`
	Links           []xmlLink `xml:"PredecessorLink"`
}

type xmlLink struct {
	PredecessorUID int `xml:"PredecessorUID"`
	Type           int `xml:"Type"`      // 0 FF, 1 FS, 2 SF, 3 SS
	LinkLag        int `xml:"LinkLag"`   // tenths of a minute
	LagFormat      int `xml:"LagFormat"` // 7 = days (informational)
}

var linkTypes = map[int]string{0: "FF", 1: "FS", 2: "SF", 3: "SS"}
var linkCodes = map[string]int{"FF": 0, "FS": 1, "SF": 2, "SS": 3}

// MS Project constraint codes (ConstraintType).
var constraintNames = map[int]string{0: "asap", 1: "alap", 2: "must_start_on", 3: "must_finish_on",
	4: "start_no_earlier_than", 5: "start_no_later_than", 6: "finish_no_earlier_than", 7: "finish_no_later_than"}
var constraintCodes = map[string]int{"asap": 0, "alap": 1, "must_start_on": 2, "must_finish_on": 3,
	"start_no_earlier_than": 4, "start_no_later_than": 5, "finish_no_earlier_than": 6, "finish_no_later_than": 7}

var durRe = regexp.MustCompile(`^-?PT(?:(\d+(?:\.\d+)?)H)?(?:(\d+(?:\.\d+)?)M)?(?:(\d+(?:\.\d+)?)S)?$`)

// hours parses an MSPDI duration such as PT40H0M0S.
func hours(d string) (float64, bool) {
	m := durRe.FindStringSubmatch(strings.TrimSpace(d))
	if m == nil {
		return 0, false
	}
	var h float64
	for i, unit := range []float64{1, 1.0 / 60, 1.0 / 3600} {
		if m[i+1] != "" {
			v, _ := strconv.ParseFloat(m[i+1], 64)
			h += v * unit
		}
	}
	return h, true
}

func day(ts string) string {
	ts = strings.TrimSpace(ts)
	if len(ts) < 10 {
		return ""
	}
	if _, err := time.Parse(time.DateOnly, ts[:10]); err != nil {
		return ""
	}
	return ts[:10]
}

// MaxTasks bounds one import.
const MaxTasks = 5000

// Parse reads an MSPDI document. The project summary task (UID 0) and
// null tasks are skipped.
func Parse(data []byte) (File, error) {
	var p xmlProject
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = true
	if err := dec.Decode(&p); err != nil {
		return File{}, fmt.Errorf("not an MS Project XML file: %w", err) //servertext
	}
	if p.XMLName.Space != Namespace {
		return File{}, fmt.Errorf("not an MS Project XML file: root element must be Project in %s", Namespace) //servertext
	}
	hpd := HoursPerDay
	if p.MinutesPerDay > 0 {
		hpd = float64(p.MinutesPerDay) / 60
	}
	f := File{Name: strings.TrimSpace(p.Title), Start: day(p.StartDate), Currency: strings.ToUpper(strings.TrimSpace(p.CurrencyCode)), HoursPerDay: hpd}
	if f.Name == "" {
		f.Name = strings.TrimSuffix(strings.TrimSpace(p.Name), ".xml")
	}
	for _, x := range p.Tasks {
		if x.UID == 0 || x.IsNull == 1 {
			continue
		}
		if len(f.Tasks) == MaxTasks {
			return File{}, fmt.Errorf("more than %d tasks", MaxTasks) //servertext
		}
		t := Task{UID: x.UID, Name: strings.TrimSpace(x.Name), OutlineLevel: x.OutlineLevel, Summary: x.Summary == 1,
			Milestone: x.Milestone == 1, Start: day(x.Start), Finish: day(x.Finish), PercentComplete: x.PercentComplete,
			Deadline: day(x.Deadline), Notes: strings.TrimSpace(x.Notes), ConstraintType: "asap"}
		if t.Name == "" {
			t.Name = fmt.Sprintf("Task %d", x.ID)
			f.Notes = append(f.Notes, importlog.Warn("task_unnamed", t.Name, "task has no name; named after its ID"))
		}
		if t.OutlineLevel < 1 {
			t.OutlineLevel = 1
		}
		if t.PercentComplete < 0 || t.PercentComplete > 100 {
			f.Notes = append(f.Notes, importlog.Warn("percent_invalid", t.Name, "% complete {value} is out of range; left empty", "value", t.PercentComplete))
			t.PercentComplete = 0
		}
		if h, ok := hours(x.Duration); ok && !t.Milestone && hpd > 0 {
			t.DurationDays = int(math.Ceil(h/hpd - 1e-9))
		}
		if h, ok := hours(x.Work); ok && h > 0 {
			t.WorkHours = math.Round(h*100) / 100
		}
		if x.ConstraintType != nil {
			if name, ok := constraintNames[*x.ConstraintType]; ok {
				t.ConstraintType = name
				if name != "asap" && name != "alap" {
					t.ConstraintDate = day(x.ConstraintDate)
					if t.ConstraintDate == "" {
						f.Notes = append(f.Notes, importlog.Warn("constraint_no_date", t.Name, "constraint {constraint} has no date; imported as ASAP", "constraint", name))
						t.ConstraintType = "asap"
					}
				}
			} else {
				f.Notes = append(f.Notes, importlog.Warn("constraint_unknown", t.Name, "unknown constraint code {code}; imported as ASAP", "code", *x.ConstraintType))
			}
		}
		for _, l := range x.Links {
			typ, ok := linkTypes[l.Type]
			if !ok {
				typ = "FS"
			}
			// LinkLag is in tenths of a minute of working time.
			lag := float64(l.LinkLag) / 10 / 60 / hpd
			t.Links = append(t.Links, Link{Pred: l.PredecessorUID, Type: typ, LagDays: int(math.Round(lag))})
		}
		f.Tasks = append(f.Tasks, t)
	}
	work := map[int]bool{}
	for _, x := range p.Resources {
		name := strings.TrimSpace(x.Name)
		if x.UID == 0 || x.IsNull == 1 || name == "" {
			continue // UID 0 is MS Project's "unassigned" placeholder
		}
		if x.Type != nil && *x.Type != 1 {
			kind := "material"
			if *x.Type == 2 {
				kind = "cost"
			}
			f.Notes = append(f.Notes, importlog.Warn("resource_not_work", name, "{kind} resource not imported (only work resources are)", "kind", kind))
			continue
		}
		r := Resource{UID: x.UID, Name: name, Email: strings.TrimSpace(x.EmailAddress), Group: strings.TrimSpace(x.Group), StandardRate: max(0, x.StandardRate), MaxUnits: 1}
		if x.MaxUnits != nil && *x.MaxUnits >= 0 {
			r.MaxUnits = *x.MaxUnits
		}
		work[r.UID] = true
		f.Resources = append(f.Resources, r)
	}
	tasks := map[int]bool{}
	for _, t := range f.Tasks {
		tasks[t.UID] = true
	}
	for _, x := range p.Assignments {
		if !work[x.ResourceUID] || !tasks[x.TaskUID] {
			continue // unassigned placeholder, material/cost resource or null task
		}
		as := Assignment{TaskUID: x.TaskUID, ResourceUID: x.ResourceUID, Units: 1}
		if x.Units != nil {
			as.Units = *x.Units
		}
		if h, ok := hours(x.Work); ok && h > 0 {
			as.WorkHours = math.Round(h*100) / 100
		}
		f.Assignments = append(f.Assignments, as)
	}
	return f, nil
}

// Write renders tasks as an MSPDI document MS Project can open. Tasks must
// be in outline order; UIDs are positive and unique.
func Write(name, start string, tasks []Task) ([]byte, error) {
	type xLink struct {
		PredecessorUID int `xml:"PredecessorUID"`
		Type           int `xml:"Type"`
		CrossProject   int `xml:"CrossProject"`
		LinkLag        int `xml:"LinkLag"`
		LagFormat      int `xml:"LagFormat"`
	}
	type xTask struct {
		UID             int     `xml:"UID"`
		ID              int     `xml:"ID"`
		Name            string  `xml:"Name"`
		Type            int     `xml:"Type"` // 1 = fixed duration
		IsNull          int     `xml:"IsNull"`
		OutlineNumber   string  `xml:"OutlineNumber,omitempty"`
		OutlineLevel    int     `xml:"OutlineLevel"`
		Start           string  `xml:"Start,omitempty"`
		Finish          string  `xml:"Finish,omitempty"`
		Duration        string  `xml:"Duration"`
		DurationFormat  int     `xml:"DurationFormat"` // 7 = days
		Work            string  `xml:"Work,omitempty"`
		Milestone       int     `xml:"Milestone"`
		Summary         int     `xml:"Summary"`
		PercentComplete int     `xml:"PercentComplete"`
		ConstraintType  int     `xml:"ConstraintType"`
		ConstraintDate  string  `xml:"ConstraintDate,omitempty"`
		Deadline        string  `xml:"Deadline,omitempty"`
		Notes           string  `xml:"Notes,omitempty"`
		Links           []xLink `xml:"PredecessorLink"`
	}
	type xProject struct {
		XMLName           xml.Name `xml:"Project"`
		Xmlns             string   `xml:"xmlns,attr"`
		SaveVersion       int      `xml:"SaveVersion"`
		Name              string   `xml:"Name"`
		Title             string   `xml:"Title"`
		ScheduleFromStart int      `xml:"ScheduleFromStart"`
		StartDate         string   `xml:"StartDate,omitempty"`
		MinutesPerDay     int      `xml:"MinutesPerDay"`
		MinutesPerWeek    int      `xml:"MinutesPerWeek"`
		DaysPerMonth      int      `xml:"DaysPerMonth"`
		DurationFormat    int      `xml:"DurationFormat"`
		Tasks             []xTask  `xml:"Tasks>Task"`
	}
	at := func(d string, end bool) string {
		if d == "" {
			return ""
		}
		if end {
			return d + "T17:00:00"
		}
		return d + "T08:00:00"
	}
	dur := func(h float64) string {
		return fmt.Sprintf("PT%dH%dM0S", int(h), int(math.Round((h-math.Floor(h))*60)))
	}
	p := xProject{Xmlns: Namespace, SaveVersion: 14, Name: name + ".xml", Title: name, ScheduleFromStart: 1,
		StartDate: at(start, false), MinutesPerDay: int(HoursPerDay * 60), MinutesPerWeek: int(HoursPerDay * 60 * 5),
		DaysPerMonth: 20, DurationFormat: 7}
	// UID 0 is the project summary task, as MS Project writes it.
	p.Tasks = append(p.Tasks, xTask{UID: 0, ID: 0, Name: name, Type: 1, OutlineLevel: 0, Summary: 1, Duration: "PT0H0M0S", DurationFormat: 7, Start: at(start, false)})
	counters := []int{}
	for i, t := range tasks {
		lvl := max(1, t.OutlineLevel)
		for len(counters) < lvl {
			counters = append(counters, 0)
		}
		counters = counters[:lvl]
		counters[lvl-1]++
		parts := make([]string, lvl)
		for k, c := range counters {
			parts[k] = strconv.Itoa(c)
		}
		x := xTask{UID: t.UID, ID: i + 1, Name: t.Name, Type: 1, OutlineNumber: strings.Join(parts, "."), OutlineLevel: lvl,
			Start: at(t.Start, false), Finish: at(t.Finish, true), Duration: dur(float64(t.DurationDays) * HoursPerDay),
			DurationFormat: 7, PercentComplete: t.PercentComplete, Deadline: at(t.Deadline, true), Notes: t.Notes}
		if t.WorkHours > 0 {
			x.Work = dur(t.WorkHours)
		}
		if t.Milestone {
			x.Milestone, x.Duration = 1, "PT0H0M0S"
		}
		if t.Summary {
			x.Summary = 1
		}
		x.ConstraintType = constraintCodes[t.ConstraintType]
		if t.ConstraintDate != "" {
			x.ConstraintDate = at(t.ConstraintDate, false)
		}
		for _, l := range t.Links {
			x.Links = append(x.Links, xLink{PredecessorUID: l.Pred, Type: linkCodes[l.Type], LinkLag: l.LagDays * int(HoursPerDay) * 60 * 10, LagFormat: 7})
		}
		p.Tasks = append(p.Tasks, x)
	}
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(p); err != nil {
		return nil, err
	}
	buf.WriteString("\n")
	return buf.Bytes(), nil
}
