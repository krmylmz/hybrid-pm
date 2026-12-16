# ADR 0037 — İçe aktarma inceleme ekranı: kişiler, kaynaklar, sprintler, günlük

- Durum: Kabul edildi
- Tarih: 2026-12-16
- İlgili: FR-1004, FR-1005, FR-601, FR-408, ADR 0031, ADR 0032, ADR 0036

## Bağlam

İçe aktarma testinde: dosyalardaki kişiler (MS Project kaynakları, Jira
atananları) sistemde yoksa işler sessizce atamasız kalıyordu; MS Project
kaynak, atama ve ücretleri hiç alınmıyordu; Jira sprintleri yok sayılıyordu;
uyarılar İngilizce, gruplanmamış bir listeydi; içe aktarma "Liste"nin üstünde
küçük bir bağlantıydı. RAYS ayrı bir ekran, eksik kaynakları isteğe bağlı
açabilme ve anlaşılır bir günlük istedi.

## Karar

- Projede yöneticilere görünen **"İçe aktar"** sekmesi (`ImportWizard.tsx`):
  kaynak seç (MS Project XML / Jira CSV) → dosya kuru çalıştırılır → özet
  kartlar, kişiler tablosu, (Jira) sprintler, gruplu günlük → "İçe aktar".
  Her seçim değişikliği kuru çalıştırmayı yeniler; önizleme her zaman
  yazılacak olanın aynısıdır. Sonuç ekranı + günlüğü .txt indirme.
- İstek gövdesine `people: [{name, action, id}]` (action: `user`, `resource`,
  `create`, `skip`; yoksa otomatik), `add_members` (varsayılan açık), Jira için
  `sprints`, `sprint_start`, `sprint_days` eklendi. Yanıt: `people`, `sprints`,
  `by_type`, `assigned`, `assignments`, `resources_created`, `rates_created`,
  `members_added`, `sprints_created`, `can_create_resources`, `log`.
  `warnings` eski istemciler için kalır (log'un uyarı mesajları).
- Otomatik eşleme: kullanıcı e-postayla, sonra adla; sonra kaynak adla. Birden
  fazla eşleşme = eşleşme yok + uyarı. Eşleşmeyen kişi varsayılan olarak
  atamasız kalır (veri kendiliğinden oluşmaz); "Eşleşmeyenler için kaynak
  oluştur" tek tıkla seçer.
- Kaynak oluşturma yalnızca admin/PMO (kaynak ve ücret kuralı, ADR 0013);
  pm'e seçenek kapalı gösterilir, API 403 döner. Oluşan kaynak generic'tir
  (kullanıcıya sonradan Kaynaklar ekranından bağlanır), bölüm = MS Project
  Group, günlük kapasite = dosyanın gün saati × MaxUnits. MS Project
  StandardRate > 0 ise kaynağa açık uçlu maliyet ücreti eklenir (dosyanın para
  birimi, yoksa projenin; proje başlangıcından geçerli). Mevcut kaynakların
  ücretine dokunulmaz (bilgi notu).
- Etki: kullanıcıyla eşleşen kişi işin sorumlusu (`assignee_id`; MS Project'te
  ilk atanan kullanıcı); kaynağı olan kişi için `assignment` (MS Project
  Work, yoksa görev işi / atama sayısı, yoksa Units × süre × gün saati; Jira'da
  Original Estimate). Kaynağı olmayan kullanıcıya saat yazılamaz (bilgi notu).
  Eşleşen ama üye olmayan kullanıcılar ekibe `member` olarak eklenir.
- Jira sprintleri: her işin son "Sprint" değeri. Projede aynı adlı sprint
  varsa kullanılır (kapalıysa işler backlog'da kalır), yoksa doğal ad
  sırasıyla (Sprint 2 < Sprint 10) art arda `planned` sprintler açılır (CSV'de
  tarih yok). Yalnızca story/task/bug sprinte girer.
- Günlük `internal/importlog`: `{level, code, item, args, message}`; web
  `importText.ts` kodları kullanıcının dilinde cümleye çevirir ve kod başına
  gruplar. Bilinmeyen kod İngilizce mesajla gösterilir.
- Bütçe dosyalardan alınmaz (MSPDI ve Jira CSV'de proje bütçesi yok); planlı
  maliyet, oluşturulan ücretlerle Maliyet/Bütçe ekranlarında hesaplanır.

## Sonuçlar

- Büyük dosyalar (1.560 görev ≈ 4 sn, 3.805 Jira satırı ≈ 12 sn) 60 sn sınırının
  altında; her seçim değişikliği bir kuru çalıştırma demek, büyük dosyada
  önizleme birkaç saniye sürer.
- Kişi eşleme ad bazlıdır; dosyada aynı kişi farklı yazılmışsa iki satır görünür.
