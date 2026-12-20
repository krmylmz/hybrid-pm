package main

// Jira projects: epics with stories, filled into two-week sprints in
// backlog order. Sprints whose end has passed are closed (their stories are
// Done), the one around today is active, the next ones are planned.

type jiraSpec struct {
	team     []string
	epics    []jEpic
	capacity float64 // story points per sprint
	closed   int     // sprints already closed
	planned  int     // planned sprints after the active one
	kanban   bool    // no sprints (CRM)
	columns  []map[string]any
	extra    []jStory // bugs and chores outside epics
	unknown  string   // an assignee who is not a user (left the company)
}

type jEpic struct {
	name    string
	stories []jStory
}

type jStory struct {
	name   string
	pts    float64
	typ    string // Story (default), Bug, Task
	who    string
	subs   []string
	prio   string
	blocks bool // blocks the next story of its epic
	loe    bool // ongoing task outside sprints (project management)
}

func st(name string, pts float64, subs ...string) jStory {
	return jStory{name: name, pts: pts, subs: subs}
}
func bug(name string, pts float64, prio string) jStory {
	return jStory{name: name, pts: pts, typ: "Bug", prio: prio}
}
func (j jStory) by(who string) jStory { j.who = who; return j }
func (j jStory) blk() jStory          { j.blocks = true; return j }

// pmTask is the scrum master / project manager's ongoing task.
func pmTask(who string) jStory {
	return jStory{name: "Proje yönetimi ve paydaş iletişimi", typ: "Task", who: who, loe: true, prio: "Medium"}
}

var devSubs = []string{"Backend servisi", "Arayüz bileşeni", "Test senaryoları"}

func shopJira() *jiraSpec {
	return &jiraSpec{
		team: []string{"murat", "mehmet", "kim", "murat", "mehmet", "deniz"}, capacity: 28, closed: 6, planned: 2,
		unknown: "Barış Önal",
		columns: []map[string]any{
			{"status": "todo", "name": "To Do", "category": "todo"},
			{"status": "in_progress", "name": "In Progress", "category": "in_progress", "wip_limit": 6},
			{"status": "review", "name": "In Review", "category": "in_progress", "wip_limit": 3},
			{"status": "done", "name": "Done", "category": "done"},
		},
		epics: []jEpic{
			{"Ödeme altyapısı", []jStory{
				st("Kredi kartı ile ödeme (sanal POS)", 8, devSubs...).blk(), st("3D Secure doğrulaması", 5).blk(), st("Taksit seçenekleri", 3),
				st("Kayıtlı kart ile tek tıkla ödeme", 5), st("İade ve kısmi iade akışı", 8, devSubs...), st("Havale/EFT ile ödeme bildirimi", 3),
			}},
			{"Ürün kataloğu", []jStory{
				st("Ürün listeleme ve sayfalama", 5).blk(), st("Filtreleme ve sıralama", 8, devSubs...), st("Ürün detay sayfası", 5, devSubs...),
				st("Beden ve renk varyantları", 5), st("Stok uyarısı (gelince haber ver)", 3), st("Ürün karşılaştırma", 5),
			}},
			{"Sepet ve sipariş", []jStory{
				st("Sepete ekleme ve mini sepet", 5).blk(), st("Kampanya kodu uygulama", 3), st("Sipariş özeti ve onay", 5, devSubs...),
				st("Kargo firması seçimi ve ücret hesabı", 5, devSubs...), st("Sipariş takibi", 3), st("e-Fatura oluşturma", 8),
			}},
			{"Üyelik ve hesap", []jStory{
				st("Üye olma ve e-posta doğrulama", 3).by("murat"), st("Google / Apple ile giriş", 5, devSubs...), st("Adres defteri", 2),
				st("Favori listesi", 3), st("KVKK açık rıza yönetimi", 3),
			}},
			{"Performans ve SEO", []jStory{
				st("Görsel CDN ve WebP dönüşümü", 3).by("kim"), st("Sunucu tarafı render (SSR)", 8, devSubs...), st("Site haritası ve yapılandırılmış veri", 2),
				st("Lighthouse skorunun 90+ olması", 5),
			}},
			{"Tasarım sistemi", []jStory{
				st("Renk, tipografi ve bileşen kütüphanesi", 5).by("deniz"), st("Mobil uyumlu ana sayfa", 5).by("deniz"), st("Erişilebilirlik (WCAG AA) iyileştirmeleri", 3).by("deniz"),
			}},
			{"Mağaza yönetim paneli", []jStory{
				st("Ürün toplu yükleme (Excel)", 8, devSubs...), st("Sipariş yönetimi ekranı", 5, devSubs...), st("İade onay ekranı", 5), st("Kampanya tanımlama", 8),
				st("Satış özet panosu", 5), st("Rol bazlı yetkilendirme", 5),
			}},
			{"Pazaryeri entegrasyonları", []jStory{
				st("Trendyol ürün ve stok senkronizasyonu", 8, devSubs...), st("Hepsiburada sipariş aktarımı", 8), st("Fiyat kuralları", 5), st("Entegrasyon hata kuyruğu", 3),
			}},
		},
		extra: []jStory{
			pmTask("ayse"), bug("Safari'de sepet sayacı güncellenmiyor", 2, "High"), bug("Kampanya kodu büyük/küçük harfe duyarlı", 1, "Medium"),
			bug("Taksit tablosunda yuvarlama hatası", 2, "Highest"), bug("Ürün görselleri iOS'ta bulanık", 1, "Low"),
			bug("Mini sepette ürün adı taşıyor", 1, "Low"), bug("Arama kutusunda Türkçe karakter sorunu", 2, "High"),
			bug("Sipariş e-postasında kargo ücreti görünmüyor", 1, "Medium"), bug("Favori butonu çift tıklamada iki kez ekliyor", 1, "Medium"),
			bug("Kargo takip linki yanlış firmaya gidiyor", 2, "High"), bug("Kayıt formunda telefon doğrulaması", 1, "Medium"),
			bug("Adres defterinde il-ilçe listesi eksik", 1, "Low"), bug("Kampanya bitişinde fiyat eski hâline dönmüyor", 3, "Highest"),
		},
	}
}

func mobJira() *jiraSpec {
	return &jiraSpec{
		team: []string{"kim", "murat", "oguz", "kim", "deniz"}, capacity: 18, closed: 4, planned: 2,
		epics: []jEpic{
			{"Giriş ve güvenlik", []jStory{
				st("Biyometrik giriş (Face ID / parmak izi)", 5, devSubs...).blk(), st("Cihaz eşleştirme ve SMS OTP", 5), st("Oturum zaman aşımı ve kilit", 3),
				st("Kök/jailbreak tespiti", 5),
			}},
			{"Hesaplar ve kartlar", []jStory{
				st("Hesap özeti ve bakiye", 5).blk(), st("Hesap hareketleri ve arama", 5, devSubs...), st("Kart limitleri ve ekstre", 5, devSubs...), st("Sanal kart oluşturma", 8),
			}},
			{"Para transferi", []jStory{
				st("Kendi hesaplarım arası transfer", 3).blk(), st("FAST ile anlık transfer", 8, devSubs...), st("Kolay adres (TC / telefon) ile transfer", 5, devSubs...),
				st("Düzenli ödeme talimatı", 5), st("QR ile ödeme", 8),
			}},
			{"Kullanıcı deneyimi", []jStory{
				st("Karanlık tema", 2).by("deniz"), st("Bildirim merkezi", 5), st("Uygulama içi canlı destek", 8),
			}},
			{"Yatırım", []jStory{
				st("Döviz alım-satım", 8, devSubs...), st("Fon alım-satım", 8), st("Altın hesabı", 5), st("Portföy özeti", 5),
			}},
		},
		extra: []jStory{pmTask("selin"), bug("Android 14'te biyometrik pencere iki kez açılıyor", 2, "High"), bug("Hareket listesinde tarih filtresi kayıyor", 1, "Medium"),
			bug("iOS'ta bildirim izni ekranı tekrar açılıyor", 1, "Medium"), bug("IBAN kopyalamada boşluk kalıyor", 1, "Low"),
			bug("Kart limit grafiği tablette kayıyor", 1, "Low"), bug("FAST dekontunda alıcı adı kesiliyor", 2, "High"),
			bug("Uygulama arka plandan dönünce oturum düşüyor", 3, "Highest")},
	}
}

func dataJira() *jiraSpec {
	return &jiraSpec{
		team: []string{"mehmet", "kim", "kerem", "zeynep"}, capacity: 18, closed: 3, planned: 2,
		epics: []jEpic{
			{"Veri entegrasyonu", []jStory{
				st("ERP satış verisinin aktarımı (ETL)", 8, devSubs...).blk(), st("CRM verisinin aktarımı", 5), st("Artımlı yükleme ve CDC", 8, devSubs...), st("Veri kalitesi kuralları", 5).by("zeynep"),
			}},
			{"Veri modeli", []jStory{
				st("Satış yıldız şeması", 5).by("zeynep").blk(), st("Müşteri boyutu (SCD tip 2)", 5), st("Stok ve finans veri martları", 8),
			}},
			{"Raporlar", []jStory{
				st("Yönetim özet panosu", 5), st("Bölge satış raporu", 3), st("Satış tahmin modeli (pilot)", 13), st("Stok devir hızı raporu", 5),
				st("Müşteri kârlılık analizi", 8, devSubs...), st("Tedarikçi performans raporu", 5),
			}},
			{"Platform", []jStory{
				pmTask("ayse"), st("Veri ambarı ortamlarının kurulumu", 5).by("kerem"), st("Yetkilendirme ve satır bazlı güvenlik", 5).by("kerem"), st("İş akışı zamanlayıcı (Airflow)", 5).by("kerem"),
			}},
		},
	}
}

func crmJira() *jiraSpec {
	return &jiraSpec{
		team: []string{"oguz", "emre", "oguz", "zeynep"}, kanban: true,
		columns: []map[string]any{
			{"status": "todo", "name": "To Do", "category": "todo"},
			{"status": "analysis", "name": "Analysis", "category": "in_progress", "wip_limit": 2},
			{"status": "in_progress", "name": "In Progress", "category": "in_progress", "wip_limit": 3},
			{"status": "uat", "name": "UAT", "category": "in_progress", "wip_limit": 2},
			{"status": "done", "name": "Done", "category": "done"},
		},
		epics: []jEpic{
			{"Müşteri kartı", []jStory{
				st("Müşteri 360 görünümü", 8), st("Yetkili kişi ve iletişim geçmişi", 5), st("Müşteri segmenti alanı", 2), st("Çift kayıt birleştirme", 5),
			}},
			{"Satış fırsatları", []jStory{
				st("Fırsat aşamaları ve olasılık", 5), st("Teklif PDF şablonu", 3), st("Satış hunisi raporu", 5), st("Hedef ve prim takibi", 8),
			}},
			{"Destek talepleri", []jStory{
				st("E-postadan otomatik talep açma", 5), st("SLA süreleri ve uyarılar", 5), st("Memnuniyet anketi", 3), st("Hazır yanıt şablonları", 2),
			}},
		},
		extra: []jStory{
			pmTask("selin"), bug("Fırsat listesinde tutar sıralaması hatalı", 1, "Medium"), bug("Excel dışa aktarımında Türkçe karakter bozuluyor", 2, "High"),
			bug("Talep atama bildirimi iki kez gidiyor", 1, "Low"), {name: "Kullanıcı yetki matrisi güncellemesi", pts: 2, typ: "Task"},
		},
	}
}
