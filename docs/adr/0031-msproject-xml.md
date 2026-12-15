# ADR 0031 — MS Project XML içe ve dışa aktarma

- Durum: Kabul edildi
- Tarih: 2026-12-15

## Bağlam

FR-1004: MS Project XML içe ve dışa aktarma. MS Project'in "Farklı Kaydet >
XML" çıktısı MSPDI biçimidir (`http://schemas.microsoft.com/project`).
Ekiplerin mevcut planlarını taşıyabilmesi ve planı geri verebilmesi gerekiyor.

## Karar

- `internal/msproject`: saf (I/O yok) okuyucu ve yazıcı, yalnızca
  `encoding/xml`. Eşlenenler: görev adı, outline düzeyi (ağaç), özet /
  milestone, başlangıç / bitiş, süre (saat / dosyanın `MinutesPerDay` değeri,
  yoksa 8 sa, yukarı yuvarlanır), Work (tahmin saati), % tamamlanma, deadline,
  notlar, kısıtlar (ASAP, MSO, SNET, FNLT; diğerleri ASAP + uyarı) ve
  predecessor bağlantıları (tip FS/SS/FF/SF, lag onda bir dakikadan iş gününe).
- İçe aktarma: `POST /projects/{key}/import/msproject` gövdesi
  `{xml, dry_run}` (JSON, en çok 20 MB; CSRF kuralı değişmedi). Yalnızca proje
  yöneticileri. Tek transaction: özetler `phase`, milestone'lar `milestone`,
  diğerleri `task` olarak mevcut işlerin sonuna eklenir; her iş normal oluşturma
  yolundan geçer (doğrulama, audit, bildirim). Bağımlılıklar sonra eklenir ve
  döngü kontrolü bir kez yapılır; döngü varsa hiçbir şey yazılmaz. Dosyada
  olmayan öncül, özetine bağlanan alt görev gibi bağlantılar uyarıyla atlanır.
  Projenin başlangıç tarihi boşsa dosyadakini alır.
- `dry_run: true` her şeyi kontrol eder, sayıları ve uyarıları döner, geri alır.
  Arayüz önce önizleme gösterir, onaydan sonra yazar.
- Dışa aktarma: `GET /projects/{key}/export/msproject` MSPDI dosyası; UID = iş
  numarası, ad = `ANAHTAR-n Başlık`, tarihler kayıtlı plan tarihleri (zamanlama
  sonrası), başka projeden gelen bağlantılar dışarıda kalır.

## Varsayımlar / açık noktalar

- Kaynaklar, atamalar, takvimler ve baseline'lar aktarılmaz (ileride).
- Saatler 08:00–17:00 yazılır; gün içi saatler okunmaz.
- Uyarı metinleri şimdilik İngilizce (İngilizce arayüz işiyle birlikte ele alınacak).
