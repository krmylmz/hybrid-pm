# ADR 0035 — Zaman çizelgesi: iş seçici ve onay yönlendirmesi

- Durum: Kabul edildi
- Tarih: 2026-12-15
- İlgili: FR-503, FR-505..507, FR-901, ADR 0017, ADR 0028

## Bağlam

Pilot testte iki sorun çıktı: satır eklemek için iş anahtarını (HPM-12)
ezbere bilmek gerekiyordu; onaya gönderilen zamanın kime gittiği ve
onaylayanın nerede gördüğü belli değildi (onay listesi zaman çizelgesinin
altındaydı, bildirim yoktu).

## Karar

- `GET /timesheet/items?q=&limit=`: çağıranın yazma yetkisi olan (pm/member,
  admin/PMO hepsi), arşivde olmayan projelerin silinmemiş işleri; anahtar,
  başlık veya proje adıyla aranır (LIKE jokerleri kaçışlı). Kendisine atanmış
  (sorumlu ya da kaynak ataması) işler önce gelir. Web: aranabilir seçici.
- Onaylayan: projenin aktif, salt okunur olmayan proje yöneticileri (pm);
  çağıran dışında pm yoksa kiracının admin ve PMO kullanıcıları (fallback).
  Kendi zamanını yalnızca admin onaylayabildiği için çağıran listeden çıkar
  (admin değilse). `GET /timesheet` ve `POST /timesheet/submit` her proje
  için `approvers` döner; ekranda "Onaya kime gider" satırı, onaydaki
  hücrede "Onayda, bekleyen: …".
- Bildirimler: gönderimde onaylayanlara proje başına bir `time_submitted`
  (varsayılan e-posta açık), onayda sahibine proje başına bir
  `time_approved` (varsayılan yalnızca uygulama içi). Migration 0018 tür
  listesini genişletir. Bildirime tıklamak İşlerim > Onaylar (onaylayan) ya da
  Zaman çizelgesi (sahip) sekmesini açar.
- Onay listesi İşlerim'de ayrı "Onaylar" sekmesi; bekleyen sayısı sekmede ve
  sol menüde İşlerim yanında rozet (60 sn'de bir yenilenir).

## Sonuçlar

- Onay yetkisi değişmedi (pm, admin, PMO); yalnızca görünür ve bildirimli.
- Vekalet / onay zinciri yok; gerekirse ayrı karar.
