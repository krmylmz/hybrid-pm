# ADR 0034 — Proje künyesi ve para birimi değişikliği

- Durum: Kabul edildi
- Tarih: 2026-12-15
- İlgili: FR-202, FR-204, ADR 0005, ADR 0013, ADR 0014, ADR 0018

## Bağlam

Pilot testte projeyi etkileyen tanımların (başlangıç tarihi, takvim, sahip,
portföy, para birimi) arayüzde düzenlenecek bir yeri yoktu; API'de vardı.
Para birimi proje oluştururken seçilemiyordu ve PR 5'teki "para birimi
oluşturulduktan sonra değişmez" varsayımı yüzünden sonradan da
değiştirilemiyordu.

## Karar

- Projeyi açınca "Künye" sekmesi (Projeler listesinde satırdaki "Künye"
  bağlantısı doğrudan buraya açar): ad, metodoloji, durum, sağlık, müşteri,
  başlangıç / hedef bitiş, çalışma takvimi, sahip, portföy, proje ve
  raporlama para birimi. Proje yöneticisi (ve admin / PMO) düzenler, diğerleri
  okur; anahtar değişmez (iş öğesi numaralarının parçası).
- Proje oluşturma formu para birimi (varsayılan: kiracının ana para birimi)
  ve başlangıç tarihi alır.
- `PATCH /projects/{key}` artık `currency` ve `reporting_currency` kabul eder.
  Değişiklik hiçbir tutarı yeniden yazmaz:
  - oran kartları, zaman kaydı maliyet anlık görüntüleri ve bütçe kalemleri
    kendi para birimlerinde kalır ve gösterilirken manuel kur tablosuyla
    yeni proje para birimine çevrilir (zaten böyle çalışıyordu); kur yoksa
    uyarı + `complete: false`, asla sessizce 0;
  - planlanan maliyet her istekte hesaplandığı için yeni para biriminde gelir;
  - temel planların dondurulmuş maliyeti (`baseline.currency`) temel planın
    alındığı günün (veya öncesindeki en son) kuruyla çevrilir. Kur yoksa
    karşılaştırmada maliyet sapması boş kalır ve uyarı döner; kazanılmış değer
    422 ile "kur ekleyin ya da yeni temel plan alın" der.
- Arayüz para birimini kaydetmeden önce sonuçları söyleyip onay ister.

## Sonuçlar

- Kur girilmemiş bir para birimine geçmek raporları eksik gösterir; bu
  bilinçli (uyarıyla görünür).
- Temel plan çevrimi tek bir günün kurunu kullanır; kalem bazında farklı
  günler yok.
