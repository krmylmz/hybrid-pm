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
- Eksikler, sıradaki işler: kullanıcı daveti (FR-105), süresi geçmiş
  oturumların temizliği, API token'ları (M10).

## Ek (2026-12-15): giriş denemesi sınırlama

- Bellekte, sabit pencereli sayaçlar (`internal/ratelimit`); Redis yok.
  Sayaçlar sunucu başına tutulur ve yeniden başlatmada sıfırlanır. Tek sunucu
  dağıtımı için yeterli; birden çok kopya çalışırsa her biri kendi sayacını
  tutar (limit en kötü kopya sayısı kadar gevşer). Gerekirse Postgres'e taşınır.
- Giriş: IP başına 15 dakikada 50 **başarısız** deneme (başarılı girişler
  sayılmaz; aynı NAT arkasındaki ofis sabah giriş yapabilsin), organizasyon +
  e-posta başına 15 dakikada 10 başarısız deneme (başarılı giriş sıfırlar).
  Limit aşılınca parola kontrol edilmeden 429 + `Retry-After` döner.
- Kayıt (signup): IP başına saatte 10 deneme.
- IPv6 adresleri /64 olarak sayılır.
- İstemci IP'si varsayılan olarak TCP bağlantısından alınır. Ters proxy
  arkasında `CLIENT_IP_HEADER` (ör. `X-Forwarded-For`) ayarlanır; en sağdaki
  değer kullanılır (tek proxy varsayımı). Proxy yokken ayarlanırsa IP
  sahtelenebilir.
- Hesap kilidi kalıcı değildir; pencere bitince açılır. Saldırgan bir hesabı
  15 dakikalığına kilitleyebilir; bu kabul edilen bir ödünleşimdir.

## Ek (2026-12-15): parola sıfırlama ve e-posta

- E-postayla gönderilen tek kullanımlık bağlantılar `user_token` tablosunda
  (RLS'li; amaç `password_reset` veya `invite`). Biçim oturumla aynı:
  `<tenant_id>.<32 bayt>`, yalnızca sha256 saklanır.
- Bağlantı `<PUBLIC_URL>/reset-password#token=...`. Token URL fragment'ında:
  tarayıcı onu sunucuya, loglara ya da Referer başlığına göndermez.
  `PUBLIC_URL` ayardan gelir; istek Host başlığından asla türetilmez
  (zehirlenmiş sıfırlama bağlantısı saldırısı).
- Sıfırlama bağlantısı 1 saat geçerli, tek kullanımlık; yeni istek eskileri
  geçersiz kılar. Sıfırlama kullanıcının tüm oturumlarını kapatır.
- İstek her durumda 202 döner; e-posta arka planda gönderilir, böylece yanıt
  ne içerikle ne süreyle hesabın varlığını ele verir. Limitler: IP başına
  saatte 10, organizasyon + e-posta başına saatte 3 istek; geçersiz token
  denemesi IP başına 15 dakikada 20.
- Oturum açmış kullanıcı mevcut parolasıyla parolasını değiştirebilir
  (her rol); diğer oturumları kapanır.
- E-posta yalnızca SMTP (`SMTP_URL`, `MAIL_FROM`). STARTTLS zorunlu
  (`smtp://`), ya da `smtps://`; `smtp+plain://` yalnızca yerel geliştirme
  rölesi için. Dev'de SMTP yoksa e-posta loga yazılır, prod'da gönderilmez.
- Olaylar `audit_log`'a yazılır (`password_reset_requested`,
  `password_reset`, `password_change`); sır içermez.

## Ek (2026-12-15): kullanıcı daveti ve yönetimi (FR-105)

- Yalnızca `admin` davet eder, rol/durum değiştirir. Kullanıcı listesi
  misafir (`guest`) dışındaki herkese açık (atama seçicileri için).
- Davet: kullanıcı `invited` durumunda, parolasız oluşturulur;
  `<PUBLIC_URL>/accept-invite#token=...` bağlantısı 7 gün geçerli, tek
  kullanımlık (`user_token`, amaç `invite`). Yeniden gönderme eski bağlantıyı
  iptal eder. Kabul edince parola belirlenir, durum `active` olur ve oturum açılır.
- Davetli kullanıcı giriş yapamaz ve parola sıfırlama alamaz.
- Devre dışı bırakma oturumları kapatır, bekleyen bağlantıları siler. Hiç
  kabul etmemiş biri yeniden etkinleştirilirse `invited` durumuna döner.
- Organizasyonda en az bir aktif admin kalır (409 `last_admin`); kontrol
  admin satırları kilitlenerek yapılır, eşzamanlı iki düşürme ikisini de geçemez.
- Rol değişikliği anında geçerli (rol her istekte veritabanından okunur).
- Değişiklikler `audit_log`'a önce/sonra ile yazılır.
