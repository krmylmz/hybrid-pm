package httpapi

import (
	"net/http"

	"github.com/krmylmz/hybrid-pm/internal/project"
)

// Words in server-made files (CSV / XLSX). The web client sends ?lang=en
// with the language on screen; without it files are Turkish, as before.
// Every key here is a Turkish text; keep the English next to it.
var fileWords = map[string]string{
	"Efor": "Effort", "Kişi": "Person", "Proje": "Project", "İş": "Item", "Etkinlik": "Activity", "Hafta": "Week", "Ay": "Month",
	"Saat": "Hours", "Faturalanır saat": "Billable hours", "Onaylı saat": "Approved hours", "Kayıt": "Entries",
	"Analiz": "Analysis", "Geliştirme": "Development", "Test": "Testing", "Toplantı": "Meeting", "Destek": "Support", "Diğer": "Other",
	"Anahtar": "Key", "WBS": "WBS", "Tür": "Type", "Başlık": "Title", "Durum": "Status", "Öncelik": "Priority", "Sorumlu": "Assignee",
	"Başlangıç": "Start", "Bitiş": "Finish", "Son tarih": "Deadline", "Süre (iş günü)": "Duration (working days)",
	"Tahmin (sa)": "Estimate (h)", "Kalan (sa)": "Remaining (h)", "Story point": "Story points", "Tamamlanma %": "Complete %", "Açıklama": "Description",
	"Faz": "Phase", "Epic": "Epic", "Feature": "Feature", "Story": "Story", "Görev": "Task", "Subtask": "Subtask", "Bug": "Bug", "Milestone": "Milestone",
	"Seyahatler": "Trips", "Seyahat bütçesi": "Travel budget", "Amaç": "Purpose", "Şehir": "City", "Ülke": "Country", "Gidiş": "Departure", "Dönüş": "Return",
	"Gün": "Days", "Tahmin": "Estimate", "Gerçekleşen": "Actual", "Para birimi": "Currency", "Ad": "Name", "Bütçe": "Budget",
	"Ayrılmış": "Reserved", "Kalan": "Remaining", "Sırada": "Queued", "Gün bütçesi": "Day budget", "Kullanılan gün": "Days used",
	"Ayrılmış gün": "Days reserved", "Kalan gün": "Days left",
	"Taslak": "Draft", "Yanıt bekliyor": "Awaiting answer", "Onaylandı": "Accepted", "Aktif": "Active", "Tamamlandı": "Completed", "İptal": "Cancelled",
	// file names
	"efor": "effort", "is-listesi": "work-items", "seyahatler": "trips", "seyahat-butcesi": "travel-budget",
}

var itemTypeLabel = map[string]string{"phase": "Faz", "epic": "Epic", "feature": "Feature", "story": "Story", "task": "Görev",
	"subtask": "Subtask", "bug": "Bug", "milestone": "Milestone"}

// words translates the texts of a file.
type words struct{ en bool }

func wordsFor(r *http.Request) words { return words{en: r.URL.Query().Get("lang") == "en"} }

func (l words) t(tr string) string {
	if en, ok := fileWords[tr]; ok && l.en {
		return en
	}
	return tr
}

func (l words) row(tr ...string) []string {
	out := make([]string, len(tr))
	for i, s := range tr {
		out[i] = l.t(s)
	}
	return out
}

func (l words) column(name string) string {
	if l.en {
		return project.ColumnEN(name)
	}
	return name
}
