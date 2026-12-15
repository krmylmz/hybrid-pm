# ADR 0022 — İş öğesi detay paneli: yorum, ek, kontrol listesi, geçmiş

- Durum: Kabul edildi (ilk sürüm)
- Tarih: 2026-12-15

## Bağlam

FR-309 (yorum, @bahsetme, dosya eki) ve FR-311 (kabul kriterleri, kontrol
listesi, değişiklik geçmişi). İş öğeleri yalnızca listede ve Gantt'ta
düzenlenebiliyordu; tek bir öğenin tüm bilgisini gösteren bir panel yoktu.

## Karar

- **Tablolar** (migration 0014, hepsi RLS): `comment` (metin 1–20000
  karakter, `mentions uuid[]`, düzenlenme / silinme zamanı), `attachment`
  (dosya adı, tür, boyut, sha256, yükleyen) + `attachment_blob` (bytea),
  `checklist_item` (tür `acceptance` / `check`, metin, tamamlandı, sıra).
- **Yorumlar**: projeyi görebilen herkes yorum yazabilir (arşivli projede
  yazılamaz). Yalnızca yazan düzenler; yazan veya proje yöneticisi siler
  (yumuşak silme). `@bahsetme` yalnızca projeyi görebilen etkin kullanıcılar
  için kabul edilir; bildirim yol haritası madde 6'da gönderilecek.
- **Ekler**: en çok 10 MB, veritabanında bytea. Yükleme ham gövde ile
  (`application/octet-stream`, `X-File-Name`, `X-File-Type`) yapılır; bu tek
  uç nokta JSON zorunluluğunun (CSRF koruması) bilinçli istisnasıdır, çünkü
  basit bir HTML formu bu içerik türünü gönderemez. İndirmede yalnızca
  güvenli türler (png, jpeg, gif, webp, pdf, düz metin) satır içi
  gösterilir; diğerleri indirilir. `nosniff` ve `CSP sandbox` her zaman.
  Ek ekleme / silme proje yazma yetkisi ister.
- **Kontrol listesi ve kabul kriterleri**: proje yazma yetkisi ister.
- **Geçmiş** (`GET /work-items/{ref}/activity`): `audit_log` kayıtlarından
  okunur (öğenin kendisi ve `work_item_id` taşıyan bağlı kayıtlar); alan
  bazında önce / sonra farkı, en çok 200 kayıt. Ayrı geçmiş tablosu yok.
- Web: listede, backlog'da ve panoda başlığa tıklayınca sağdan açılan panel;
  sekmeler Ayrıntılar / Yorumlar / Geçmiş.

## Varsayımlar ve sınırlar

- Açıklama ve yorumlar düz metin (Markdown / zengin metin yok).
- Nesne deposu (S3 vb.) yok; büyük dosya ihtiyacı ölçülürse taşınır.
- Geçmişte referans alanları (ör. sprint) ham kimlik olarak görünür.
