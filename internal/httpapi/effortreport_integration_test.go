package httpapi

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
)

type effortResp struct {
	By    []string `json:"by"`
	Scope string   `json:"scope"`
	Hours float64  `json:"hours"`
	Rows  []struct {
		Labels   []string `json:"labels"`
		Hours    float64  `json:"hours"`
		Approved float64  `json:"approved_hours"`
		Entries  int      `json:"entries"`
	} `json:"rows"`
}

// Effort report (FR-804) scoping and grouping; CSV / Excel downloads (FR-807).
func TestEffortReportAndExport(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	for _, k := range []string{"AAA", "BBB"} {
		admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": k, "name": k + " proje", "start_date": "2027-01-04"}, nil)
	}
	var a, b item
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/AAA/work-items", map[string]any{"type": "task", "title": "=HYPERLINK(\"x\")"}, &a)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/BBB/work-items", map[string]any{"type": "task", "title": "B"}, &b)
	dev, devID := admin.invitee(box, "d@acme.test", "member")
	pm, pmID := admin.invitee(box, "p@acme.test", "member")
	for _, k := range []string{"AAA", "BBB"} {
		admin.must(http.StatusOK, "PUT", "/api/v1/projects/"+k+"/members/"+devID, map[string]any{"role": "member"}, nil)
	}
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/AAA/members/"+pmID, map[string]any{"role": "pm"}, nil)
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": a.Key, "date": "2027-01-04", "hours": 3}, nil)
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": a.Key, "date": "2027-01-12", "hours": 2, "activity_type": "test"}, nil)
	dev.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": b.Key, "date": "2027-01-05", "hours": 4}, nil)
	admin.must(http.StatusCreated, "POST", "/api/v1/time-entries", map[string]any{"work_item": b.Key, "date": "2027-01-05", "hours": 1}, nil)

	var r effortResp
	admin.must(http.StatusOK, "GET", "/api/v1/reports/effort?from=2027-01-01&to=2027-01-31&by=person,project", nil, &r)
	if r.Scope != "all" || r.Hours != 10 || len(r.Rows) != 3 {
		t.Fatalf("admin: %+v", r)
	}
	admin.must(http.StatusOK, "GET", "/api/v1/reports/effort?from=2027-01-01&to=2027-01-31&by=week,activity&project=aaa", nil, &r)
	if len(r.Rows) != 2 || r.Rows[0].Labels[0] != "2027-01-04" || r.Rows[1].Labels[1] != "test" || r.Hours != 5 {
		t.Fatalf("by week: %+v", r)
	}
	// The pm of AAA sees AAA's entries; the dev only their own.
	pm.must(http.StatusOK, "GET", "/api/v1/reports/effort?from=2027-01-01&to=2027-01-31&by=project", nil, &r)
	if r.Scope != "managed" || len(r.Rows) != 1 || r.Hours != 5 {
		t.Fatalf("pm: %+v", r)
	}
	dev.must(http.StatusOK, "GET", "/api/v1/reports/effort?from=2027-01-01&to=2027-01-31&by=month", nil, &r)
	if r.Scope != "own" || r.Hours != 9 || r.Rows[0].Labels[0] != "2027-01" {
		t.Fatalf("dev: %+v", r)
	}
	for _, q := range []string{"by=colour", "by=person,person", "from=2027-02-01&to=2027-01-01", "status=x", "by=person,project,item,month"} {
		admin.must(http.StatusUnprocessableEntity, "GET", "/api/v1/reports/effort?"+q, nil, nil)
	}

	// CSV: BOM, header, formula-looking text neutralised.
	res := admin.raw("GET", "/api/v1/reports/effort?from=2027-01-01&to=2027-01-31&by=item&format=csv")
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/csv") ||
		!strings.HasPrefix(string(body), "\uFEFFİş,Saat") || !strings.Contains(string(body), "AAA-1 · =HYPERLINK") {
		t.Fatalf("csv %d %s: %q", res.StatusCode, res.Header.Get("Content-Type"), body)
	}
	// Work item list as Excel: a zip with the sheet; the formula-looking title stays text.
	res = dev.raw("GET", "/api/v1/projects/AAA/work-items/export")
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Disposition"), "AAA-is-listesi.xlsx") {
		t.Fatalf("xlsx: %d %v", res.StatusCode, res.Header)
	}
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	var sheet string
	for _, f := range z.File {
		if f.Name == "xl/worksheets/sheet1.xml" {
			rc, _ := f.Open()
			d, _ := io.ReadAll(rc)
			sheet = string(d)
		}
	}
	if !strings.Contains(sheet, `t="inlineStr"><is><t xml:space="preserve">=HYPERLINK(&quot;x&quot;)</t>`) {
		t.Fatalf("sheet: %s", sheet)
	}
	admin.must(http.StatusUnprocessableEntity, "GET", "/api/v1/projects/AAA/work-items/export?format=pdf", nil, nil)
	pm.must(http.StatusNotFound, "GET", "/api/v1/projects/BBB/work-items/export", nil, nil)
}

// raw sends a GET and returns the response (caller closes the body).
func (c *client) raw(method, path string) *http.Response {
	c.e.t.Helper()
	req, _ := http.NewRequest(method, c.e.srv.URL+path, nil)
	res, err := c.hc.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	return res
}
