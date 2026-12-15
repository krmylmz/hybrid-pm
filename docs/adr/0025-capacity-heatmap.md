# ADR 0025 — Kapasite ve kaynak yükü ısı haritası

- Durum: Kabul edildi (ilk sürüm)
- Tarih: 2026-12-15

## Bağlam

FR-701: kişi kapasitesi = çalışma takvimi × günlük saat − izinler. FR-702:
kişi × hafta ısı haritası, tüm projelerdeki atamalar. Takvimler ve izinler
ADR 0024 ile geldi; atamalar (planlanan saat) ADR 0013'ten beri var.

## Karar

- `GET /capacity?from=&weeks=` (1–26 hafta, varsayılan 12; haftalar
  pazartesi başlar). Hesap saf fonksiyonlarda (`capacityRow`, `spread`,
  `dayCapacity`), veritabanı yalnızca girdileri okur.
- **Kapasite** (gün): kaynağın takviminde (kaynak takvimi, yoksa varsayılan,
  yoksa Pzt–Cum) iş günüyse `resource.daily_capacity_hours`; istisna gününe
  saat girilmişse onunla sınırlı; izin günü tamamen ya da izin saati kadar
  düşülür.
- **Yük**: atamanın planlanan saati, işin kaydedilmiş başlangıç–bitiş
  tarihleri arasındaki iş günlerine (projenin takvimiyle) eşit dağıtılır;
  iş günü yoksa başlangıç gününe yazılır. Tarihi olmayan işler "tarihsiz"
  sütununda toplanır. Silinen işler ve arşivli projeler hariç; biten işler
  dahil (plan, rezerve edilen yüktür).
- Hücre: yük / kapasite yüzdesi; renkler < %70, %70–100, %100–120, > %120.
  Kapasitesi olmayan haftada yük varsa aşırı yük sayılır. Satır başına aşırı
  yüklü hafta sayısı (FR-703'ün görsel ilk adımı). Satır açılınca proje
  kırılımı.
- Yetki: admin ve PMO bütün kaynakları, diğer kullanıcılar yalnızca kendi
  satırını görür (en çok 500 kaynak).
- Web: "Kaynaklar" menüsünde **Kapasite** sekmesi.

## Varsayımlar ve sınırlar

- Atama dağıtımı her zaman eşit (`distribution` front / manual henüz
  dikkate alınmıyor).
- Proje yöneticileri kendi projelerinin kaynaklarını ayrı bir filtreyle
  göremiyor; şimdilik yalnızca admin / PMO.
- Generic (rol) kaynakların kapasitesi de günlük saatlerinden hesaplanır.
