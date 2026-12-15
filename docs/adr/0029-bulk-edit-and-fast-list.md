# ADR 0029 — Hızlı liste görünümü ve toplu düzenleme

- Durum: Kabul edildi
- Tarih: 2026-12-15

## Bağlam

FR-310: toplu düzenleme ve klavyeyle hızlı satır ekleme. Liste sekmesi her
satırı DOM'a basan düz bir tabloydu; binlerce işte yavaşlıyordu ve birden çok
işi aynı anda değiştirmenin yolu yoktu.

## Karar

- `POST /projects/{key}/work-items/bulk` gövdesi `{ids, patch}` ya da
  `{ids, delete: true}`. En çok 500 iş, tek transaction: biri bile hata verirse
  hiçbiri yazılmaz. Başka projenin işi 422 (`ids`).
- Her iş tekil düzenlemeyle aynı yoldan geçer (`patchSets` + `updateItemTx`,
  `deleteItemTx`): erişim, arşiv kontrolü, bildirimler (ADR 0028), sprint
  anlık görüntüsü ve audit_log aynen çalışır. Kod tekrarı yok.
- Başlık ve açıklama toplu değiştirilemez; boş patch reddedilir.
- Toplu silmede üst öğe önce silinir, alt ağacındaki seçili işler atlanır;
  `deleted` sorulan kök sayısıdır.
- Web `ItemList.tsx`: sabit satır yüksekliğiyle sanal liste (yalnızca görünen
  satırlar + 12 satır pay çizilir), arama kutusu, onay kutusu / tıklama /
  Shift aralık / Ctrl-Cmd ekleme ile seçim, klavye (↑↓, Boşluk, Enter, Ctrl+A,
  Esc). Seçim varken toplu çubuk: durum, sorumlu, öncelik, sprint, son tarih,
  sil (iki adımlı onay, tarayıcı diyaloğu yok).
- Hızlı satır ekleme: üstteki form Enter ile ekler, odak ve tip / üst öğe
  seçimi kalır; art arda yazılabilir.

## Varsayımlar

- Satır içi hücre düzenleme yok (ayrıntılar panelde).
- Liste hâlâ projenin tüm işlerini tek istekte alır; 20k üstü için sayfalama
  ileride.
