# ADR 0001 — Go modüler monolit + PostgreSQL + gömülü React SPA

- Durum: Kabul edildi
- Tarih: 2026-12-15

## Bağlam

Küçük bir ekip; performans sorunu ve altyapıda çok parçalı yapı istenmiyor.
Hem bulut hem on-premise kurulum hedefleniyor.

## Karar

- Backend Go ile, tek binary, modüler monolit. Router için standart kütüphane `net/http`.
- Tek veritabanı PostgreSQL. Kuyruk, realtime (LISTEN/NOTIFY) ve arama da PostgreSQL ile.
- Arayüz React + TypeScript + Vite; derlenen çıktı binary'nin içine gömülür.
- Canlıda iki parça: uygulama imajı ve PostgreSQL (+ TLS için Caddy veya Traefik).

## Sonuçlar

- Deploy = imaj değiştirmek. On-premise paketi bir Compose dosyası.
- Redis, Kafka, Elasticsearch, GraphQL ve mikroservis, ölçülmüş bir ihtiyaç olmadan eklenmez.
- Bir modül ileride ayrı servise çıkarılacaksa sınırları kod içinde şimdiden net tutulur.
