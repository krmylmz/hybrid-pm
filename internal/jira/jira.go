// Package jira reads Jira's CSV issue export (FR-1005, ADR 0032). It is pure:
// no I/O beyond the bytes it is given. Mapping to work items happens in the
// project package.
package jira

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/krmylmz/hybrid-pm/internal/importlog"
)

// MaxIssues bounds one import.
const MaxIssues = 5000

// Issue is one row of the export, with the columns the importer uses.
type Issue struct {
	Row         int    // 1-based data row, for messages
	ID          string // "Issue id"
	Key         string // "Issue key"
	Summary     string
	Type        string // "Issue Type" as written
	Status      string
	StatusCat   string // "Status Category", if exported
	Priority    string
	Description string
	Parent      string // "Parent id" / "Parent" (issue id or key)
	EpicLink    string // "Custom field (Epic Link)" (issue key)
	Assignee    string // display name, or e-mail in some exports
	DueDate     string // YYYY-MM-DD, "" if none or unreadable
	StoryPoints *float64
	Estimate    *float64 // hours, from "Original Estimate" (seconds)
	Remaining   *float64 // hours, from "Remaining Estimate" (seconds)
	Sprint      string   // the last "Sprint" value: the sprint the issue is (or ended) in
	Blocks      []string // keys this issue blocks ("Outward issue link (Blocks)")
	BlockedBy   []string // keys that block this issue ("Inward issue link (Blocks)")
}

// File is a parsed export.
type File struct {
	Issues  []Issue
	Ignored []string // header names that were not used
	Notes   []importlog.Note
}

// Parse reads a Jira CSV export. Jira repeats some headers (Sprint, Labels,
// Watchers, issue links); repeated values are joined. A UTF-8 BOM is skipped.
func Parse(data []byte) (*File, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	header, err := r.Read()
	if err != nil {
		return nil, errors.New("not a CSV file with a header row") //servertext
	}
	cols := map[string][]int{}
	for i, h := range header {
		n := norm(h)
		cols[n] = append(cols[n], i)
	}
	if cols["summary"] == nil || cols["issue key"] == nil && cols["issue id"] == nil {
		return nil, errors.New(`not a Jira export: "Summary" and "Issue key" columns are required`) //servertext
	}
	f := &File{}
	used := map[string]bool{}
	pick := func(names ...string) func([]string) []string {
		var idx []int
		for _, n := range names {
			if cols[n] != nil {
				idx = append(idx, cols[n]...)
				used[n] = true
			}
		}
		return func(rec []string) []string {
			var out []string
			for _, i := range idx {
				if i < len(rec) {
					if v := strings.TrimSpace(rec[i]); v != "" {
						out = append(out, v)
					}
				}
			}
			return out
		}
	}
	first := func(names ...string) func([]string) string {
		p := pick(names...)
		return func(rec []string) string {
			if v := p(rec); len(v) > 0 {
				return v[0]
			}
			return ""
		}
	}
	var (
		id, key, summary = first("issue id"), first("issue key"), first("summary")
		typ, status      = first("issue type"), first("status")
		statusCat        = first("status category")
		priority         = first("priority")
		description      = first("description")
		parent           = first("parent id", "parent")
		epic             = first("custom field (epic link)", "epic link")
		assignee         = first("assignee")
		due              = first("due date", "due")
		points           = first("custom field (story points)", "custom field (story point estimate)", "story points", "story point estimate")
		estimate         = first("original estimate")
		remaining        = first("remaining estimate")
		sprints          = pick("sprint")
		blocks           = pick("outward issue link (blocks)")
		blockedBy        = pick("inward issue link (blocks)")
	)
	row := 0
	for {
		rec, err := r.Read()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				return nil, fmt.Errorf("CSV line %d: %v", pe.Line, pe.Err) //servertext
			}
			return nil, err
		}
		row++
		if allEmpty(rec) {
			continue
		}
		if len(f.Issues) == MaxIssues {
			return nil, fmt.Errorf("more than %d issues; split the export", MaxIssues) //servertext
		}
		is := Issue{Row: row, ID: id(rec), Key: key(rec), Summary: summary(rec), Type: typ(rec), Status: status(rec),
			StatusCat: statusCat(rec), Priority: priority(rec), Description: description(rec), Parent: parent(rec),
			EpicLink: epic(rec), Assignee: assignee(rec), Blocks: blocks(rec), BlockedBy: blockedBy(rec)}
		if sp := sprints(rec); len(sp) > 0 {
			is.Sprint = sp[len(sp)-1]
		}
		name := is.Key
		if name == "" {
			name = fmt.Sprintf("row %d", row)
		}
		if v := due(rec); v != "" {
			if d, ok := ParseDate(v); ok {
				is.DueDate = d
			} else {
				f.Notes = append(f.Notes, importlog.Warn("due_date_invalid", name, "due date {value} not understood; left empty", "value", v))
			}
		}
		if v := points(rec); v != "" {
			if n, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", "."), 64); err == nil && n >= 0 {
				is.StoryPoints = &n
			} else {
				f.Notes = append(f.Notes, importlog.Warn("points_invalid", name, "story points {value} not a number; left empty", "value", v))
			}
		}
		for _, c := range []struct {
			v   string
			dst **float64
		}{{estimate(rec), &is.Estimate}, {remaining(rec), &is.Remaining}} {
			if c.v == "" {
				continue
			}
			if n, err := strconv.ParseFloat(c.v, 64); err == nil && n >= 0 {
				h := float64(int64(n/36+0.5)) / 100 // seconds -> hours, 2 decimals
				*c.dst = &h
			} else {
				f.Notes = append(f.Notes, importlog.Warn("estimate_invalid", name, "estimate {value} is not in seconds; left empty", "value", c.v))
			}
		}
		f.Issues = append(f.Issues, is)
	}
	for _, h := range header {
		if n := norm(h); n != "" && !used[n] {
			used[n] = true
			f.Ignored = append(f.Ignored, strings.TrimSpace(h))
		}
	}
	return f, nil
}

// dateLayouts are the formats Jira uses for dates in CSV exports, which
// follow the site's date settings; the time part is dropped.
var dateLayouts = []string{
	"2006-01-02", "2006-01-02 15:04", "2006-01-02 15:04:05", "2006-01-02T15:04:05Z07:00",
	"02/Jan/06 3:04 PM", "02/Jan/06", "2/Jan/06 3:04 PM", "2/Jan/06",
	"02/Jan/2006 3:04 PM", "02/Jan/2006", "02/01/2006", "02.01.2006", "1/2/2006",
}

// ParseDate reads a Jira date and returns it as YYYY-MM-DD.
func ParseDate(s string) (string, bool) {
	s = strings.TrimSpace(s)
	for _, l := range dateLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
}

func norm(h string) string {
	return strings.ToLower(strings.Join(strings.Fields(h), " "))
}

func allEmpty(rec []string) bool {
	for _, v := range rec {
		if strings.TrimFunc(v, unicode.IsSpace) != "" {
			return false
		}
	}
	return true
}
