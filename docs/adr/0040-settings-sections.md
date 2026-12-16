# ADR 0040 — Ayarlar: bölümlü tasarım

- Durum: Kabul edildi
- Tarih: 2026-12-16
- İlgili: FR-101, FR-105, FR-606, FR-902, FR-1002, FR-1102

## Bağlam

Ayarlar tek sayfada alt alta kartlardı (parola, dil, bildirimler, kurlar,
API token'ları, kullanıcılar). RAYS: daha profesyonel bir tasarım, konular
farklı sekmelerde.

## Karar

- Solda bölüm menüsü, sağda içerik; seçili bölüm tarayıcıda
  (`hpm.settings.section`). Grup "Hesabım": Profil (görünen ad, e-posta,
  sistem rolü, dil), Güvenlik (parola), Bildirimler, API erişimi. Grup
  "Organizasyon": Organizasyon (kiracı adı, kısa ad, ana ve raporlama para
  birimi; salt okunur), Kullanıcılar (yalnızca admin), Döviz kurları.
- Her bölümün başlığı ve tek cümlelik açıklaması var; bileşenler kendi
  kart / başlıklarını taşımaz (`settings-panel`).
- `PATCH /auth/me` artık `display_name` da alır (1-200 karakter, insan
  kullanıcılar); `locale` isteğe bağlı oldu.
- Dar ekranda menü üstte yatay akar.

## Sonuçlar

- Yeni organizasyon ayarı (ör. ay kapanışı, fazla mesai kuralları,
  hakediş) = yeni bölüm.
