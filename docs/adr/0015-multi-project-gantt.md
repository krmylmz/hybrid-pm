# ADR 0015 — Çok projeli Gantt

- Durum: Kabul edildi (ilk sürüm)
- Tarih: 2026-12-15

## Bağlam

FR-410: program ve portföy seviyesinde çok projeli Gantt. Projeler arası
bağlantılar (ADR 0011) ve kendi Gantt bileşenimiz (ADR 0010) hazır.

## Karar

- `GET /gantt?projects=A,B` ya da `?portfolio=<id>` (portföy ya da program ve
  altındaki programlar); parametresizse kullanıcının görebildiği tüm canlı
  projeler. Adıyla istenen proje görünmüyorsa 404; filtrelerde görünmeyen
  projeler sessizce dışarıda kalır.
- Her proje **güncel önizleme planıyla** (kendi Gantt'ının gösterdiği) bir
  proje satırının (tip `project`, id = proje id) altında gelir; WBS proje
  sırasıyla öneklenir (2.1.3), öğelerde `project_key` vardır.
- Bağlantılar her projeden bir kez listelenir; iki ucu da görünen projeler
  arası bağlantı normal ok olarak çizilir, öteki ucu görünmeyen bağlantı
  eskisi gibi kısa uç olarak.
- Başlangıç tarihi olmayan ya da planı hesaplanamayan (ör. döngü) proje
  satırsız listelenir ve uyarı verir.
- Sınırlar: en çok 50 proje ve 20.000 satır (422).
- Görünüm salt okunur: tarihler, bağlantılar ve baseline her projenin kendi
  Gantt'ında değişir. Web'de "Portföy" ekranı proje seçimiyle bu görünümü açar.

## Varsayımlar (onay bekleyen)

- Takvim şeridi için ilk projenin takvimi kullanılır; projelerin takvimleri
  farklıysa tatil şeritleri yalnızca onunkini gösterir (tarihler yine her
  projenin kendi takvimiyle hesaplanır).
- Ardıl proje, öncül projenin **kaydedilmiş** bitişini kullanır (ADR 0011);
  öncül projede kaydedilmemiş değişiklik varsa iki satır arasında fark
  görülebilir. Bu bilinçli: kaydetme proje yöneticisinin kararı.
- Portföy/program yönetimi için henüz API ve ekran yok; `portfolio`
  parametresi veritabanındaki kayıtlarla çalışır.
