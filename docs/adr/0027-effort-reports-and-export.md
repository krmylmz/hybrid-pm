# ADR 0027 — Efor raporları ve CSV / Excel dışa aktarma

- Durum: Kabul edildi (ilk sürüm)
- Tarih: 2026-12-15

## Bağlam

FR-804: kişi, proje, dönem ve aktivite tipine göre efor raporları. FR-807:
CSV ve Excel dışa aktarma. Zaman kayıtları ADR 0017 ile geldi.

## Karar

- `GET /reports/effort?from=&to=&by=&project=&status=`: girilen saatler en
  çok üç boyuta göre gruplanır: kişi, proje, iş, etkinlik, hafta (pazartesi),
  ay. Varsayılan: bu ayın başından bugüne, kişi + proje, reddedilenler
  hariç tüm kayıtlar. Aralık en çok iki yıl, sonuç en çok 5000 satır.
  Satırda saat, onaylı, faturalanır saat ve kayıt sayısı. Maliyet yok
  (oranlar admin / PMO'ya özel, ADR 0013); maliyet raporu bütçe / EV
  ekranlarında.
- Kapsam: admin ve PMO tüm kayıtları; proje yöneticileri yönettikleri
  projelerin kayıtlarını ve kendi kayıtlarını; diğerleri yalnızca kendi
  kayıtlarını görür (`scope` alanı).
- **Dışa aktarma**: rapor `format=csv|xlsx` ile dosya olarak iner; iş listesi
  `GET /projects/{key}/work-items/export?format=xlsx|csv`.
- `internal/export`: bağımlılıksız yazıcı. CSV UTF-8 BOM'lu (Excel Türkçe
  karakterleri doğru açar); `= + - @` ile başlayan metin hücreleri `'` ile
  etkisizleştirilir (CSV injection). XLSX `archive/zip` ile en küçük OOXML
  paketi: tek sayfa, satır içi metin, sayılar sayı olarak, kalın ve
  dondurulmuş başlık satırı. Excel metin hücresini formül olarak
  çalıştırmaz.
- Web: **Raporlar** menüsünde efor raporu (tarih, üç grup, proje, durum,
  Excel / CSV indir); proje listesinde "Excel'e aktar".

## Varsayımlar ve sınırlar

- Kayıtlı filtre ve görünümler (FR-806) bu sürümde yok.
- Excel'den içe aktarma faz 3'te (madde 9).
