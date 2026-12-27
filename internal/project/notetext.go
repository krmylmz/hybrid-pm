package project

import (
	"strconv"
	"strings"
	"time"
)

// Notification wording (ADR 0042). Notifications the system words carry
// params (jsonb) next to a Turkish fallback title / body; renderNote words
// them in the reader's locale for e-mail, the web app does the same with
// its own dictionary. User-written text (comments, help requests, reject
// reasons) is never translated.

// noteLocales: the locales with wording; anything else falls back to tr.
var noteLocales = map[string]bool{"tr": true, "en": true}

// defaultColumnEN: the board columns the server creates (ADR 0020) in English.
// ColumnEN is the English name of a default board column; renamed columns
// stay as typed (the web client does the same in colName).
func ColumnEN(name string) string {
	if en, ok := defaultColumnEN[name]; ok {
		return en
	}
	return name
}

var defaultColumnEN = map[string]string{"Yapılacak": "To do", "Devam ediyor": "In progress", "İncelemede": "In review", "Tamamlandı": "Done"}

var budgetLevel = map[string]map[string]string{
	"tr": {"amber": "Uyarı eşiği", "red": "Alarm eşiği"},
	"en": {"amber": "Warning threshold", "red": "Alert threshold"},
}

func noteDate(locale, iso string) string {
	d, err := time.Parse(time.DateOnly, iso)
	if err != nil {
		return iso
	}
	if locale == "en" {
		return d.Format("02/01/2006")
	}
	return d.Format("02.01.2006")
}

func noteNum(locale string, v float64) string {
	s := strconv.FormatFloat(round2(v), 'f', -1, 64)
	if locale != "en" {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s
}

// noteMoney groups thousands and keeps two decimals (1.234.567,50).
func noteMoney(locale string, v float64) string {
	whole, frac, _ := strings.Cut(strconv.FormatFloat(round2(v), 'f', 2, 64), ".")
	sep, dec := ".", ","
	if locale == "en" {
		sep, dec = ",", "."
	}
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + sep + whole[i:]
	}
	return whole + dec + frac
}

func notePct(locale string, v float64) string {
	if locale == "en" {
		return noteNum(locale, v) + "%"
	}
	return "%" + noteNum(locale, v)
}

func pStr(p map[string]any, k string) string {
	s, _ := p[k].(string)
	return s
}

func pNum(p map[string]any, k string) float64 {
	switch v := p[k].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	}
	return 0
}

// renderNote words a notification for locale; it returns the stored title
// and body unchanged when there are no params.
func renderNote(locale, kind, title string, body *string, params map[string]any) (string, *string) {
	if len(params) == 0 {
		return title, body
	}
	if !noteLocales[locale] {
		locale = "tr"
	}
	en := locale == "en"
	pick := func(tr, e string) string {
		if en {
			return e
		}
		return tr
	}
	out := ""
	switch kind {
	case "status":
		from, to := pStr(params, "from"), pStr(params, "to")
		if en {
			if v, ok := defaultColumnEN[from]; ok {
				from = v
			}
			if v, ok := defaultColumnEN[to]; ok {
				to = v
			}
		}
		out = from + " → " + to
	case "deadline_soon":
		out = pick("Son tarih: ", "Due: ") + noteDate(locale, pStr(params, "date"))
	case "milestone_soon":
		out = pick("Tarih: ", "Date: ") + noteDate(locale, pStr(params, "date"))
	case "budget_threshold":
		lvl := budgetLevel[locale][pStr(params, "level")]
		if lvl == "" {
			lvl = pStr(params, "level")
		}
		out = lvl + ": " + pick("bütçenin ", "") + notePct(locale, pNum(params, "pct")) + pick(" kadarı kullanıldı (eşik ", " of the budget used (threshold ") + notePct(locale, pNum(params, "threshold")) + ")"
	case "time_submitted", "time_approved":
		out = pick(noteNum(locale, pNum(params, "entries"))+" kayıt · "+noteNum(locale, pNum(params, "hours"))+" saat",
			noteNum(locale, pNum(params, "entries"))+" entries · "+noteNum(locale, pNum(params, "hours"))+" h")
		if kind == "time_submitted" {
			title = pStr(params, "who") + " · " + pStr(params, "project") + " · " + noteDate(locale, pStr(params, "from")) + "–" + noteDate(locale, pStr(params, "to"))
		}
	case "trip_proposed", "trip_accepted", "trip_activated", "trip_cancelled":
		out = pStr(params, "place") + " · " + noteDate(locale, pStr(params, "from")) + "–" + noteDate(locale, pStr(params, "to"))
	case "budget_requested", "budget_approved", "budget_rejected":
		if kind == "budget_rejected" && pStr(params, "reason") != "" {
			return title, body // the approver's reason
		}
		amount := func(k, cur string) string { return noteMoney(locale, pNum(params, k)) + " " + pStr(params, cur) }
		from, to := "", ""
		if _, ok := params["from"]; ok {
			from = amount("from", "from_currency")
		}
		if _, ok := params["to"]; ok {
			to = amount("to", "currency")
		}
		switch {
		case from == "":
			out = pick("Yeni kalem: ", "New line: ") + to
		case to == "":
			out = pick("Kalem silinecek: ", "Line to be removed: ") + from
			if kind == "budget_approved" {
				out = pick("Kalem silindi: ", "Line removed: ") + from
			}
		default:
			out = from + " → " + to
		}
	case "billing_due":
		out = pick("Hakediş tarihi: ", "Billing date: ") + noteDate(locale, pStr(params, "date"))
	case "time_rejected":
		title = pStr(params, "item") + " · " + noteDate(locale, pStr(params, "date"))
		return title, body // the body is the approver's reason
	default:
		return title, body
	}
	return title, &out
}
