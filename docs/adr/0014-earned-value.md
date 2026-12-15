# ADR 0014 — Kazanılmış değer (EVM)

- Durum: Kabul edildi (ilk sürüm)
- Tarih: 2026-12-15

## Bağlam

FR-607: PV, EV, AC, CPI, SPI, EAC, ETC. FR-805: kazanılmış değer grafikleri
(S-eğrisi). Planlanan maliyet ve baseline'da maliyet ADR 0013 ile geldi.

## Karar

- `GET /projects/{key}/earned-value?baseline=&date=`: maliyetli bir baseline'a
  (verilmezse en yenisi) ve bir durum tarihine (verilmezse bugün) göre.
  Baseline 0006'dan önce alındıysa 422.
- **BAC**: baseline'daki öğelerin kendi (doğrudan) maliyetlerinin toplamı.
- **PV(t)**: her öğenin kendi maliyeti, baseline tarihlerinin iş günlerine
  (proje takvimi) eşit dağıtılır; milestone tarihinde tamamlanır.
- **EV**: baseline'daki her öğenin kendi maliyeti × bugünkü tamamlanma oranı.
  Tamamlanma: yeni `work_item.percent_complete` (0–100, migration 0007);
  girilmemişse durum `done` ise %100, değilse %0. Baseline'dan sonra
  eklenen işin bütçesi yok, kazanılmış değeri de yok (AC'si sayılır).
- **AC(t)**: t'ye kadarki **onaylı** zaman girişlerinin kayıtta dondurulmuş
  maliyeti (`cost_amount`), elle girilen kurla proje para birimine.
  Maliyeti olmayan ya da kuru bulunmayan girişler dışarıda kalır ve uyarı
  verilir.
- Göstergeler: SV, CV, SPI, CPI, EAC = BAC / CPI, ETC = EAC − AC,
  VAC = BAC − EAC, TCPI = (BAC − EV) / (BAC − AC). Payda 0 ise boş.
- **S-eğrisi**: baseline başlangıcından bitişe (ya da durum tarihine) haftalık
  noktalar + durum tarihi; PV tüm plan boyunca, AC durum tarihine kadar,
  EV tek nokta.

## Varsayımlar (onay bekleyen)

- Tamamlanma yüzdesinin geçmişi tutulmuyor; bu yüzden EV eğrisi yok, yalnızca
  bugünkü değer var. **Karar (2026-12-15, RAYS):** geçmiş (haftalık durum
  anlık görüntüsü) sonraki fazlara ertelendi; faz 1 ve faz 2 testlerinden
  sonra yeniden değerlendirilecek.
- Özet öğelerin kendi atamaları varsa kendi yüzdeleriyle kazanılır
  (alt öğelerden türetilmez).
- AC yalnızca onaylı zaman girişlerinden; doğrudan giderler (FR-605) yok.
  Zaman girişi API'si (FR-501) henüz yok.
