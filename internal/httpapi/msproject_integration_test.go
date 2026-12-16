package httpapi

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/krmylmz/hybrid-pm/internal/msproject"
)

const mspdi = `<?xml version="1.0" encoding="UTF-8"?>
<Project xmlns="http://schemas.microsoft.com/project">
  <Title>ERP</Title><StartDate>2027-01-04T08:00:00</StartDate><MinutesPerDay>480</MinutesPerDay>
  <Tasks>
    <Task><UID>0</UID><Name>ERP</Name><OutlineLevel>0</OutlineLevel><Summary>1</Summary></Task>
    <Task><UID>10</UID><ID>1</ID><Name>Analysis</Name><OutlineLevel>1</OutlineLevel><Summary>1</Summary></Task>
    <Task><UID>11</UID><ID>2</ID><Name>Workshops</Name><OutlineLevel>2</OutlineLevel><Duration>PT40H0M0S</Duration><Work>PT60H0M0S</Work></Task>
    <Task><UID>12</UID><ID>3</ID><Name>Spec</Name><OutlineLevel>2</OutlineLevel><Duration>PT24H0M0S</Duration>
      <PredecessorLink><PredecessorUID>11</PredecessorUID><Type>1</Type><LinkLag>4800</LinkLag></PredecessorLink>
      <PredecessorLink><PredecessorUID>99</PredecessorUID><Type>1</Type></PredecessorLink></Task>
    <Task><UID>13</UID><ID>4</ID><Name>Sign-off</Name><OutlineLevel>1</OutlineLevel><Milestone>1</Milestone><Duration>PT0H0M0S</Duration>
      <PredecessorLink><PredecessorUID>10</PredecessorUID><Type>1</Type></PredecessorLink></Task>
  </Tasks>
</Project>`

// MS Project XML (FR-1004): dry run, import, schedule, export round trip,
// manager-only import, cycle rejection.
func TestMSProject(t *testing.T) {
	box := make(outbox, 10)
	e := newEnv(t, withOutbox(box))
	admin := e.client()
	admin.signup("acme")
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "ERP", "name": "ERP"}, nil)
	dev, devID := admin.invitee(box, "d@acme.test", "member")
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/ERP/members/"+devID, map[string]any{"role": "member"}, nil)

	type result struct {
		DryRun       bool     `json:"dry_run"`
		Items        int      `json:"items"`
		Dependencies int      `json:"dependencies"`
		Warnings     []string `json:"warnings"`
	}
	var r result
	admin.must(http.StatusOK, "POST", "/api/v1/projects/ERP/import/msproject", map[string]any{"xml": mspdi, "dry_run": true}, &r)
	if !r.DryRun || r.Items != 4 || r.Dependencies != 2 {
		t.Fatalf("dry run: %+v", r)
	}
	var list struct{ Items []item }
	admin.must(http.StatusOK, "GET", "/api/v1/projects/ERP/work-items", nil, &list)
	if len(list.Items) != 0 {
		t.Fatalf("dry run wrote %d items", len(list.Items))
	}
	if code := dev.do("POST", "/api/v1/projects/ERP/import/msproject", map[string]any{"xml": mspdi}, nil); code != http.StatusForbidden {
		t.Fatalf("member import: %d", code)
	}
	var er errResp
	if code := admin.do("POST", "/api/v1/projects/ERP/import/msproject", map[string]any{"xml": "<html/>"}, &er); code != http.StatusUnprocessableEntity || er.Error.Field != "xml" {
		t.Fatalf("bad xml: %d %+v", code, er)
	}

	admin.must(http.StatusCreated, "POST", "/api/v1/projects/ERP/import/msproject", map[string]any{"xml": mspdi}, &r)
	if r.Items != 4 || r.Dependencies != 2 || len(r.Warnings) != 1 { // unknown predecessor (start date set is info)
		t.Fatalf("import: %+v", r)
	}
	var tree struct {
		Items []struct {
			Key           string   `json:"key"`
			WBS           string   `json:"wbs"`
			Type          string   `json:"type"`
			Title         string   `json:"title"`
			DurationDays  *int     `json:"duration_days"`
			EstimateHours *float64 `json:"estimate_hours"`
		} `json:"items"`
	}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/ERP/work-items", nil, &tree)
	got := []string{}
	for _, w := range tree.Items {
		got = append(got, w.WBS+" "+w.Type+" "+w.Title)
	}
	if strings.Join(got, "|") != "1 phase Analysis|1.1 task Workshops|1.2 task Spec|2 milestone Sign-off" {
		t.Fatalf("tree: %v", got)
	}
	if ws := tree.Items[1]; ws.DurationDays == nil || *ws.DurationDays != 5 || ws.EstimateHours == nil || *ws.EstimateHours != 60 {
		t.Fatalf("workshops: %+v", ws)
	}
	// The plan schedules: Spec starts 1 working day lag after Workshops.
	var sched schedResp
	admin.must(http.StatusOK, "POST", "/api/v1/projects/ERP/schedule", map[string]any{}, &sched)
	if f := sched.item(t, tree.Items[3].Key).FinishDate; f != "2027-01-14" {
		t.Fatalf("sign-off finish %s", f)
	}

	// Export and parse back.
	res := admin.raw("GET", "/api/v1/projects/ERP/export/msproject")
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || !strings.Contains(res.Header.Get("Content-Disposition"), "ERP.xml") {
		t.Fatalf("export: %d %v", res.StatusCode, res.Header)
	}
	f, err := msproject.Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Tasks) != 4 || !f.Tasks[0].Summary || !f.Tasks[3].Milestone || len(f.Tasks[2].Links) != 1 || f.Tasks[2].Links[0].LagDays != 1 || f.Tasks[1].Start != "2027-01-04" {
		t.Fatalf("exported: %+v", f.Tasks)
	}

	// A file whose links form a loop is refused as a whole.
	loop := strings.Replace(mspdi, "<UID>11</UID><ID>2</ID><Name>Workshops</Name>", "<UID>11</UID><ID>2</ID><Name>Workshops</Name><PredecessorLink><PredecessorUID>12</PredecessorUID></PredecessorLink>", 1)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": "LOOP", "name": "x"}, nil)
	if code := admin.do("POST", "/api/v1/projects/LOOP/import/msproject", map[string]any{"xml": loop}, &er); code < 400 {
		t.Fatalf("cyclic import: %d", code)
	}
	admin.must(http.StatusOK, "GET", "/api/v1/projects/LOOP/work-items", nil, &list)
	if len(list.Items) != 0 {
		t.Fatalf("cyclic import left %d items", len(list.Items))
	}
}
