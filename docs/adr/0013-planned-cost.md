# ADR 0013 — İş kalemi bazında planlanan maliyet

- Durum: Kabul edildi (ilk sürüm)
- Tarih: 2026-12-15

## Bağlam

FR-601 (geçerlilik tarihli maliyet oranları) ve FR-603 (planlanan maliyet =
planlanan efor × oran). Şemada `resource`, `rate_card` ve `assignment`
tabloları vardı ama API'leri yoktu. Baseline (ADR 0012) maliyeti henüz
kopyalamıyordu.

## Karar

- **Kaynaklar** (`/resources`): kişi (kullanıcıya bağlı) ya da genel rol
  ("Senior developer"). Listeyi her oturum açmış kullanıcı görür (atama
  seçicisi için); ekleme ve değiştirme yalnızca admin ve PMO.
- **Oran kartları** (`/rate-cards`): kaynağa ya da rol adına saatlik maliyet
  oranı, para birimi ve geçerlilik dönemi (bitiş dahil, boşsa açık uçlu).
  Aynı kaynak veya rol için dönemler çakışamaz (veritabanı kısıtı, 409).
  Oranlar hassas olduğu için okuma ve yazma yalnızca admin ve PMO.
- **Atamalar** (`/work-items/{ref}/assignments/{resource_id}`): kaynak başına
  planlanan saat; proje üyeleri (yazma yetkisi) ekler, günceller, kaldırır.
- **Planlanan maliyet** (`GET /projects/{key}/costs`) hesaplanır, saklanmaz:
  - Atama saati × kaynağın kendi oranı; yoksa rolünün oranı.
  - Oran tarihi: öğenin **planlanan başlangıcı** (Gantt'ın gösterdiği
    hesaplanmış plan). Proje başlangıç tarihi yoksa öğenin kendi
    başlangıcı, o da yoksa bugün.
  - Oran başka para birimindeyse proje para birimine elle girilen kurla
    çevrilir: o günden önceki en yakın kur, doğrudan ya da ters (ADR 0005).
  - Oran ya da kur yoksa atamanın maliyeti boş kalır, uyarı verilir ve
    toplam "eksik" (`complete: false`) işaretlenir; sessizce 0 sayılmaz.
  - Özetler alt ağacı toplar (kendi atamaları + çocukları).
  - Yalnızca `estimate_hours` olan, kimsenin atanmadığı öğenin maliyeti
    yoktur (oran bilinmez); uyarı verilir.
- **Baseline'da maliyet** (migration 0006): `baseline.currency`,
  `baseline_item.planned_hours`, `planned_cost` (alt ağaçla) ve
  `direct_cost` (yalnızca kendi atamaları; kazanılmış değer bunu öğenin
  kendi tarihlerine yayar). Karşılaştırma öğe ve proje maliyet sapmasını
  verir. 0006'dan önce alınan baseline'larda maliyet boştur.

## Varsayımlar (onay bekleyen)

- Bir öğenin tüm saatleri tek bir orandan (başlangıç günündeki) hesaplanır;
  oran dönem ortasında değişirse saatler günlere bölünmez.
- İşçilik dışı planlanan gider (FR-605) ve bütçe karşılaştırması (FR-604)
  bu adımın dışında.
- Kur girişi için henüz API/ekran yok; kurlar şimdilik veritabanına girilir.
