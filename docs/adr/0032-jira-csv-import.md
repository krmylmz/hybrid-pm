# ADR 0032 — Jira CSV içe aktarma

- Durum: Kabul edildi
- Tarih: 2026-12-15

## Bağlam

FR-1005: Jira'dan geçiş. Jira'nın standart "Export > CSV (all fields)"
çıktısı, API anahtarı ya da ağ erişimi gerektirmeden her Jira sürümünde
(Cloud ve Data Center) alınabiliyor. MS Project içe aktarması (ADR 0031) ile
aynı akışı kullanmak istiyoruz: önce kontrol (dry run), sonra onay.

## Karar

- `internal/jira`: saf CSV okuyucu (`encoding/csv`, BOM atlanır, tekrar eden
  başlıklar birleştirilir, en çok 5.000 satır). Okunan sütunlar: Summary,
  Issue key, Issue id, Issue Type, Status, Status Category, Priority,
  Description, Parent id / Parent, Custom field (Epic Link), Assignee,
  Due date, Story Points / Story point estimate, Original / Remaining
  Estimate (saniye → saat), Inward / Outward issue link (Blocks).
  Kullanılmayan sütunlar tek bir uyarıda listelenir.
- `POST /projects/{key}/import/jira` `{csv, dry_run}`: proje yöneticileri,
  tek transaction, `createItemTx` ile (doğrulama, audit, sprint snapshot aynı
  yol). Hata olursa hiçbir şey yazılmaz.
- Ağaç: önce Parent id (alt görevler ve yeni Jira hiyerarşisi), yoksa Epic
  Link. Dosyada olmayan ebeveyn ya da ebeveyn döngüsü → kök seviye + uyarı.
  Ebeveynler çocuklardan önce oluşturulur; kardeşler dosya sırasını korur.
- Tip: Epic, Feature, Story, Task, Sub-task, Bug (ve yaygın eş adlar); diğerleri
  görev + uyarı.
- Durum: aynı adlı / aynı anahtarlı board sütunu; yoksa Status Category'ye
  (ya da yaygın adlardan tahmin edilen kategoriye) göre o kategorinin ilk
  sütunu; o da yoksa ilk sütun + uyarı.
- Öncelik: Highest/Blocker/Critical 1, High/Major 2, Medium 3, Low/Minor 4,
  Lowest/Trivial 5; bilinmeyen → 3 + uyarı.
- Sorumlu: e-posta ya da görünen ad (büyük/küçük harf duyarsız) tek bir aktif
  kullanıcıyla eşleşirse atanır; yoksa boş + uyarı.
- "Blocks" bağlantıları FS, gecikme 0 bağımlılık olur; döngü varsa içe aktarma
  bütünüyle reddedilir.
- İçe aktarma bildirim göndermez (`quiet(ctx)`): yüzlerce atama tek tek
  e-posta üretmesin. Takipçi kaydı normal şekilde yapılır.

## Varsayımlar / sonraki adımlar

- Sprint, etiket, bileşen, yorum, ek, iş kaydı (worklog) ve özel alanlar
  aktarılmıyor. Jira anahtarı saklanmıyor (yeniden içe aktarma yeni iş açar;
  eşleme/güncelleme yok).
- Jira API'den doğrudan çekme yok; yalnızca CSV dosyası.
- Uyarı metinleri İngilizce (9c İngilizce arayüz ile birlikte ele alınacak).
