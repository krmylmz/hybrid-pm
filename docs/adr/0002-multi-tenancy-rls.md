# ADR 0002 — Tenant izolasyonu: PostgreSQL Row Level Security

- Durum: Kabul edildi
- Tarih: 2026-12-15

## Bağlam

Ürün önce şirket içinde, sonra dış müşterilerle kullanılacak. Dışa açılırken
yeniden yazım istemiyoruz; tenant'lar arası veri sızıntısı kabul edilemez.

## Karar

- Tenant'a ait her tabloda `tenant_id` ve RLS (`ENABLE` + `FORCE`).
- Politika: `tenant_id = app.current_tenant()`; ayar yoksa hiçbir satır görünmez (fail closed).
- Uygulama her transaction'da `SET LOCAL app.tenant_id` yapar ve tabloların sahibi
  olmayan bir rolle bağlanır.
- Uygulama katmanında da tenant kontrolü yapılır; RLS ikinci savunma hattıdır.

## Sonuçlar

- Yeni tablo eklerken RLS döngüsüne ve `test/sql` testlerine eklenmesi zorunlu.
- On-premise kurulum tek tenant ile aynı şemayı kullanır.
- Raporlama ve yönetim işleri için ayrı, denetlenen bir rol gerekir (ileride).
