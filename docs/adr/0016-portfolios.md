# ADR 0016 — Portföy ve program tanımı

- Durum: Kabul edildi (ilk sürüm)
- Tarih: 2026-12-15

## Karar

- `portfolio` tablosu (0001) kullanılır: tür `portfolio` (en üst, üstü yok) ya
  da `program` (bir portföyün ya da programın altında; kendi altına
  taşınamaz).
- API: `GET /portfolios` (herkes; üstler altlardan önce, ada göre),
  `POST /portfolios`, `PATCH /portfolios/{id}` (ad, sahip, programın üstü),
  `DELETE /portfolios/{id}` (altında program ya da proje varsa 409).
  Tanımlama yalnızca admin ve PMO.
- Proje, `PATCH /projects/{key}` ile `portfolio_id` alanından bir portföye ya
  da programa bağlanır (proje yöneticisi).
- Web "Portföy" ekranı: yapı listesi ve ekleme, projelerin yeri, ve çok
  projeli Gantt'ta kapsam olarak portföy/program seçimi (alt programlar dahil).

## Varsayımlar

- Portföy düzeyinde rol yok (FR-107 ile sonra); portföyü herkes görür ama
  Gantt yalnızca kullanıcının görebildiği projeleri gösterir.

> Güncelleme (ADR 0055): portföyün / programın sahibi artık yöneticisidir; altındaki projeleri görür ve
> kuralların verdiği onayları verir.
