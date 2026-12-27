package main

import (
	"fmt"
	"net/url"
	"regexp"
)

type msg struct{ who, text string }

type talk struct {
	project, item string
	msgs          []msg
	acceptance    []string
	checks        []string // a "✓" prefix = done
	file          string
	watch         []string
}

var mentionRe = regexp.MustCompile(`@([A-ZÇĞİÖŞÜ][a-zçğıöşü]+(?: [A-ZÇĞİÖŞÜ][a-zçğıöşü-]+)+)`)

var talks = []talk{
	{project: "ERP", item: "e-Fatura / e-İrsaliye entegrasyonu",
		msgs: []msg{
			{"emre", "GİB test ortamında e-İrsaliye senaryosu hata veriyor; özel entegratör yeni şema sürümüne geçmiş."},
			{"burak", "@Gizem Erdoğan bu gecikme analiz onayını etkiler mi? Müşteriye haftalık raporda bildirmem gerekiyor."},
			{"gizem", "Konfigürasyonu etkilemiyor ama 1. tur entegrasyon testine yetişmesi zor. Test senaryolarını sona alalım."},
			{"emre", "Entegratörden yeni WSDL geldi, yarın tekrar deniyorum. @Fatma Yıldız test verisini hazırlayabilir misin?"},
			{"fatma", "Hazırladım, 25 örnek fatura ve 10 irsaliye ekte."},
		},
		checks: []string{"✓Entegratör test hesabı açıldı", "✓e-Fatura gönderim senaryosu", "e-İrsaliye gönderim senaryosu", "Ret ve iptal senaryoları", "Arşiv raporu"},
		file:   "e-fatura-test-senaryolari.csv", watch: []string{"hakan"}},
	{project: "ERP", item: "Finans konfigürasyonu",
		msgs: []msg{
			{"gizem", "Hesap planı ve maliyet merkezleri tamam; amortisman alanları kaldı."},
			{"zeynep", "Kur değerleme için müşterinin muhasebe ekibinden onay bekliyoruz."},
			{"burak", "Onay geldi, toplantı notunu ekledim. @Gizem Erdoğan devam edebilirsin."},
		},
		checks: []string{"✓Hesap planı", "✓Maliyet merkezleri", "✓Kur değerleme", "Sabit kıymet ve amortisman"}},
	{project: "ERP", item: "Kullanıcı kabul testi (UAT)",
		acceptance: []string{"Tüm kritik süreçler (satın alma, satış, üretim, finans) uçtan uca geçti", "Açık kritik hata yok", "Anahtar kullanıcılar imzaladı"}},
	{project: "DCM", item: "Depolama ve sanallaştırma kurulumu",
		msgs: []msg{
			{"kerem", "SAN anahtarlarından biri arızalı geldi, değişim 5 iş günü sürecek."},
			{"can", "Bu kritik yolda. @Elif Şahin PMO raporunda kırmızıya çekiyorum, dalga 1'i bir hafta kaydırmamız gerekebilir."},
			{"elif", "Tamam, yönetim kuruluna not düşüyorum. Ek maliyet varsa bütçe satırına ekleyin."},
		},
		checks: []string{"✓Depolama ünitesi rafa takıldı", "SAN zoning", "Sanallaştırma kümesi", "Yedekleme ajanları"}, watch: []string{"elif"}},
	{project: "SHOP", item: "Kredi kartı ile ödeme (sanal POS)",
		acceptance: []string{"Visa, Mastercard ve Troy kartlarla ödeme yapılabilir", "Hatalı kartta anlaşılır mesaj gösterilir", "Ödeme sonucu sipariş durumuna yansır"},
		msgs: []msg{
			{"murat", "Banka sanal POS test anahtarları geldi, entegrasyon tamam."},
			{"ayse", "Harika. @Fatma Yıldız 3D Secure ile birlikte regresyona ekler misin?"},
		}},
	{project: "SHOP", item: "Sunucu tarafı render (SSR)",
		msgs: []msg{
			{"kim", "SSR with streaming is ready on the staging server; Lighthouse is at 92 on mobile."},
			{"ayse", "Süper! @Mehmet Çelik önbellek başlıklarını da kontrol edelim."},
		},
		checks: []string{"✓Streaming SSR", "✓Önbellek başlıkları", "Hata sayfaları"}},
	{project: "MOB", item: "FAST ile anlık transfer",
		acceptance: []string{"7/24 FAST transferi yapılabilir", "Limit aşımında uyarı verilir", "Dekont PDF olarak paylaşılabilir"},
		msgs: []msg{
			{"selin", "Banka güvenlik ekibi işlem imzası için ek doğrulama istiyor."},
			{"kim", "We can reuse the device binding token from the login story; estimate +3 points."},
		}},
	{project: "HRIS", item: "PDKS entegrasyonu",
		msgs: []msg{
			{"murat", "Turnike sisteminin API'si yalnızca CSV dışa aktarım veriyor."},
			{"burak", "Gece çalışan bir aktarım işi yeterli. @Zeynep Arslan İK ile kabul kriterini netleştirir misin?"},
			{"zeynep", "İK günlük aktarımı kabul etti; geç kalan kayıtlar ertesi gün düzeltilebilir."},
		},
		acceptance: []string{"Giriş-çıkış kayıtları her gece aktarılır", "Hatalı kayıtlar raporlanır"}},
	{project: "LOJ", item: "Saha kurulumu (400 araç)",
		msgs: []msg{
			{"can", "Duisburg deposunda araçlar ancak hafta sonu boş; kurulum hızı planın altında."},
			{"kerem", "Taşerona ikinci ekip için teklif sorduk."},
		},
		checks: []string{"✓1. parti (100 araç)", "2. parti (150 araç)", "3. parti (150 araç)"}, file: "kurulum-takvimi.csv"},
	{project: "PORT", item: "Online ödeme",
		acceptance: []string{"Kayıtlı kartla tek adımda ödeme", "Ödeme sonrası fatura durumu güncellenir"}},
	{project: "CRM", item: "SLA süreleri ve uyarılar",
		msgs: []msg{{"oguz", "SLA ihlali yaklaşan talepler için e-posta ve uygulama içi uyarı eklendi."}, {"selin", "UAT'ye alalım."}}},
	{project: "DATA", item: "Satış tahmin modeli (pilot)",
		msgs: []msg{{"zeynep", "Pilot için son 3 yılın satış verisi gerekiyor, 2023 eksik."}, {"ayse", "@Kim Min-jun ERP arşivinden çekebilir misin?"}}},
}

func (s *seeder) collaboration() {
	s.step("comments, checklists, attachments, watchers, help requests")
	byName := map[string]string{}
	for _, p := range people {
		byName[p.name] = p.key
	}
	for _, t := range talks {
		p := s.projects[t.project]
		it := p.byName[t.item]
		if it == nil {
			fatal("talk: %s/%s not found", t.project, t.item)
		}
		for _, m := range t.msgs {
			var ids []string
			for _, mm := range mentionRe.FindAllStringSubmatch(m.text, -1) {
				if k, ok := byName[mm[1]]; ok {
					ids = append(ids, s.users[k].id)
				}
			}
			body := map[string]any{"body": m.text}
			if len(ids) > 0 {
				body["mentions"] = ids
			}
			s.must(s.as(m.who), "POST", "/work-items/"+it.Key+"/comments", body, nil)
		}
		pm := s.as(p.spec.pm)
		for _, a := range t.acceptance {
			s.must(pm, "POST", "/work-items/"+it.Key+"/checklist", map[string]any{"kind": "acceptance", "text": a}, nil)
		}
		for _, c := range t.checks {
			done := false
			if len(c) > 3 && c[:3] == "✓" {
				c, done = c[3:], true
			}
			var out struct{ ID string }
			s.must(pm, "POST", "/work-items/"+it.Key+"/checklist", map[string]any{"kind": "check", "text": c}, &out)
			if done {
				s.must(pm, "PATCH", "/checklist/"+out.ID, map[string]any{"done": true}, nil)
			}
		}
		if t.file != "" {
			data := []byte("tarih;konu;durum\n" + s.today.Format("02.01.2006") + ";Örnek kayıt;açık\n")
			s.must(pm, "POST", "/work-items/"+it.Key+"/attachments", data, nil, "X-File-Name", url.QueryEscape(t.file), "X-File-Type", "text/csv")
		}
		for _, w := range t.watch {
			s.must(s.as(w), "PUT", "/work-items/"+it.Key+"/watch", nil, nil)
		}
	}

	// Raise your hand (ADR 0039): open, taken and resolved requests.
	type help struct {
		project, item, who, msg, urgency, helper, resolution string
		comments                                             []msg
	}
	helps := []help{
		{"ERP", "Veri taşıma programları", "mehmet", "Malzeme ana verisinde 3.000 kayıtta birim dönüşümü eksik; LSMW mi yoksa migration cockpit mi kullanalım?", "high", "gizem", "", []msg{
			{"gizem", "Kayıt sayısı 5.000'in altındaysa migration cockpit yeterli olur. Birim dönüşüm tablosunu Excel olarak paylaşabilir misin?"},
			{"mehmet", "Tabloyu işin eklerine koydum; 214 malzemede hedef birim boş."},
			{"burak", "Boş olanları malzeme sorumlusuyla yarın netleştirelim, geçiş takvimini etkilemesin."}}},
		{"SHOP", "Filtreleme ve sıralama", "murat", "Elasticsearch sorgusu 2 sn üzeri sürüyor, indeks tasarımına bakabilecek biri var mı?", "normal", "kim", "Çok alanlı indeks + önbellekle 180 ms'ye indi.", []msg{
			{"kim", "Can you share the slow query and the index mapping?"},
			{"murat", "İşin yorumlarına ekledim, facet sayımı en pahalı kısım."}}},
		{"DCM", "Dalga 1: test ve geliştirme sistemleri", "oguz", "Eski ortamdaki lisans sunucusu yeni IP'yi kabul etmiyor, üretici desteği gerekiyor.", "blocker", "", "", []msg{{"can", "Üreticiyle destek kaydı açtım, bugün dönüş bekliyoruz."}}},
		{"HRIS", "Vardiya planlama", "emre", "Vardiya kurallarında yasal 11 saat dinlenme kuralını kim doğrulayabilir?", "normal", "", "", nil},
		{"MOB", "Kart limitleri ve ekstre", "oguz", "Ekstre PDF'i Türkçe karakterlerde bozuk çıkıyor, font gömme konusunda deneyimi olan?", "normal", "deniz", "", nil},
	}
	for _, h := range helps {
		it := s.projects[h.project].byName[h.item]
		if it == nil {
			fatal("help: %s/%s not found", h.project, h.item)
		}
		var hr struct{ ID string }
		s.must(s.as(h.who), "POST", "/work-items/"+it.Key+"/help-requests", map[string]any{"message": h.msg, "urgency": h.urgency}, &hr)
		for _, c := range h.comments {
			s.must(s.as(c.who), "POST", "/help-requests/"+hr.ID+"/comments", map[string]any{"body": c.text}, nil)
		}
		if h.helper != "" {
			s.must(s.as(h.helper), "POST", "/help-requests/"+hr.ID+"/take", map[string]any{}, nil)
			if h.resolution != "" {
				s.must(s.as(h.helper), "POST", "/help-requests/"+hr.ID+"/resolve", map[string]any{"resolution": h.resolution}, nil)
			}
		}
	}

	// Personal settings and access.
	s.must(s.as("hakan"), "PUT", "/notification-prefs", map[string]any{"items": []map[string]any{
		{"kind": "comment", "in_app": false, "email": false}, {"kind": "status", "in_app": true, "email": false}}}, nil)
	ahmet := s.as("ahmet")
	s.must(ahmet, "POST", "/api-tokens", map[string]any{"name": "Power BI raporları", "scope": "read", "expires_in_days": 180}, nil)
	var svc struct{ ID string }
	s.must(ahmet, "POST", "/service-accounts", map[string]any{"display_name": "CI/CD entegrasyonu", "role": "member"}, &svc)
	s.must(ahmet, "POST", "/api-tokens", map[string]any{"name": "GitLab pipeline", "scope": "write", "expires_in_days": 90, "user_id": svc.ID}, nil)
	s.must(s.as("kerem"), "POST", "/api-tokens", map[string]any{"name": "Kişisel betikler", "scope": "read", "expires_in_days": 30}, nil)
	// A per-project block (ADR 0047): a member kept out of one project.
	s.must(s.as("selin"), "PUT", "/projects/MOB/members/"+s.users["emre"].id, map[string]string{"role": "member"}, nil)
	s.must(ahmet, "PUT", "/projects/MOB/blocks/"+s.users["emre"].id, map[string]any{"reason": "Müşteri talebi: banka projesinde yalnızca NDA imzalı ekip"}, nil)
	fmt.Print("")
}
