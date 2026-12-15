# ADR 0007 — Kimlik doğrulama: sunucu tarafı oturum + Argon2id

- Durum: Kabul edildi (ilk sürüm; SSO ve 2FA v1'de, FR-102/103)
- Tarih: 2026-12-15

## Bağlam

FR-101 e-posta ve parola ile giriş istiyor. Ürün tek binary + PostgreSQL
(ADR 0001); Redis yok. Tenant izolasyonu RLS ile (ADR 0002): oturumu çözmek
için bile hangi tenant'ta olduğumuzu bilmemiz gerekiyor.

## Karar

- Parolalar Argon2id (RFC 9106 ikinci öneri: 64 MiB, t=3, p=4), PHC biçiminde
  saklanır. Parametreler değişirse girişte hash yenilenir. Parola kuralı yalnızca
  uzunluk (10–256), NIST SP 800-63B'ye uygun.
- Oturum sunucu tarafında, `user_session` tablosunda (RLS'li). Tarayıcıya
  `HttpOnly; SameSite=Lax` (prod'da `Secure`) `hpm_session` çerezi verilir.
  API istemcileri aynı token'ı `Authorization: Bearer` ile gönderebilir.
- Token biçimi `<tenant_id>.<32 bayt rastgele>`. Veritabanında yalnızca
  sha256(gizli kısım) tutulur. Token'daki tenant_id yalnızca hangi RLS
  kapsamında aranacağını söyler; başka tenant yazılmış sahte token o tenant'ta
  eşleşme bulamaz.
- Giriş, e-postalar tenant bazında benzersiz olduğundan organizasyon kısa adı
  (slug) + e-posta + parola ile yapılır. Bilinmeyen tenant/kullanıcıda da
  sahte bir hash doğrulanır; yanıt süresi ve mesajı aynı kalır.
- CSRF: SameSite=Lax + API'ye yazan her istekte `Content-Type: application/json`
  zorunlu (HTML formu bunu çapraz siteden gönderemez). Ayrı CSRF token'ı yok.
- Oturum ömrü 7 gün (mutlak). `last_seen_at` en fazla 5 dakikada bir güncellenir.
- Sistem rolleri `app_user.role`: admin, pmo, pm, member yazabilir; viewer ve
  guest yalnızca okur. Portföy/proje seviyesinde roller sonra (FR-106).
- Kayıt (yeni organizasyon) `ALLOW_SIGNUP` ile açılır: dev'de açık, prod'da
  kapalı; ilk kurulumda bir kez açılıp kapatılır.

## Sonuçlar

- Oturum iptali anında (satırı silmek yeter); JWT iptal sorunu yok.
- Her istekte bir oturum sorgusu var (indeksli, tek satır).
- Eksikler, sıradaki işler: giriş denemesi sınırlama (rate limit), parola
  sıfırlama ve e-posta (FR-101), kullanıcı daveti (FR-105), süresi geçmiş
  oturumların temizliği, API token'ları (M10).
