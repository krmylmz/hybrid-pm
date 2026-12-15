# ADR 0006 — Dağıtım: bulut veya on-premise, aynı imaj

- Durum: Kabul edildi
- Tarih: 2026-12-15

## Karar

- Tek Docker imajı (distroless, root olmayan kullanıcı) hem bulutta hem müşterinin
  kendi sunucusunda çalışır.
- On-premise paketi: `docker-compose.yml`, örnek `.env`, kurulum ve güncelleme talimatı.
- Başlangıçta tek Hetzner sunucusu; büyümede durumsuz uygulama kopyaları + ayrı PostgreSQL.

## Sonuçlar

- Uygulama yerel diske durum yazmaz; dosyalar S3 uyumlu depolamada.
- Dışa bağımlı özellikler (e-posta, SSO, kur beslemesi) ayarla kapatılabilir olmalı.
