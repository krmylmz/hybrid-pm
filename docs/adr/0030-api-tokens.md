# ADR 0030 — Kişisel API token'ları ve servis hesapları

- Durum: Kabul edildi
- Tarih: 2026-12-15

## Bağlam

FR-1002: kişisel API token ve servis hesabı, kapsamlı yetki. Şimdiye kadar
API'ye yalnızca tarayıcı oturumunun token'ıyla (ADR 0007) erişilebiliyordu;
bu da kısa ömürlü ve parolaya bağlıydı.

## Karar

- `api_token` tablosu (RLS). Biçim `hpmt_<tenant_id>.<32 bayt gizli>`; yalnızca
  sha256 saklanır, gizli değer oluşturulurken bir kez gösterilir. Listede ayırt
  etmek için `prefix` (hash'in ilk 3 baytı) tutulur.
- Token sahibinin kimliğiyle çalışır: sistem rolü ve proje rolleri aynen
  geçerlidir. Kapsam bunu daraltır: `read` = yalnızca GET/HEAD (kişisel
  ayarlar dahil hiçbir yazma), `write` = sahibin yapabildiği her şey.
- Süre: 1–365 gün, varsayılan 90; süresiz token yok. Sahibi devre dışı
  kalınca token da çalışmaz. İptal anında geçerlidir. `last_used_at` en çok
  5 dakikada bir yazılır.
- Token yönetimi yalnızca oturumla: bir token yeni token üretemez, iptal
  edemez, parola değiştiremez, servis hesabı açamaz (yetki kalıcılaşmasın).
- Servis hesabı = `app_user.kind = 'service'`: parolası yok (DB kısıtı), admin
  olamaz (DB kısıtı), giriş yapamaz, parola sıfırlama ve bildirim almaz.
  E-postası `svc-…@service.invalid`. Yalnızca adminler açar ve ona token
  verir; projelere normal üye gibi eklenir. Devre dışı bırakma kullanıcı
  yönetiminden.
- Herkes kendi token'larını görür; adminler tümünü görür ve iptal eder.
- API: `GET/POST /api-tokens`, `DELETE /api-tokens/{id}`,
  `POST /service-accounts`. Web: Ayarlar > "API token'ları".

## Açık noktalar

- Kapsam şimdilik iki düzeyli; kaynak bazında kapsam (ör. yalnızca zaman
  girişi) ileride.
- Token başına hız sınırı yok; oturumlarla aynı.
