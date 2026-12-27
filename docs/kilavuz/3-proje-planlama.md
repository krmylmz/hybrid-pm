# Proje planlama ve takip

Bir projeyi baştan kurmanın sırası: projeyi açın, ekibi ekleyin, işleri girin ya da dosyadan alın, bağımlılıkları kurun, planı kaydedin, saatleri atayın ve baseline alın.

## Proje açma

1. **Projeler** ekranının üstündeki forma kısa bir anahtar (ör. ERP), ad, metodoloji, para birimi ve başlangıç tarihini girin.
2. **Proje oluştur**’a basın. Projenin yöneticisi siz olursunuz.
3. Projeye tıklayıp **Künye** sekmesinde kalan bilgileri tamamlayın.

Anahtar iş numaralarının parçasıdır (ERP-12) ve sonradan değişmez. Başlangıç tarihi olmadan Gantt ve zamanlama çalışmaz.

### Künye

Künyede ad, durum, sağlık (Yeşil, Sarı, Kırmızı), müşteri, tarihler, çalışma takvimi, proje sahibi, portföy / program ve para birimi bulunur. Sahip yaptığınız kişi proje yöneticilerine eklenir. Para birimini değiştirirseniz kayıtlı tutarlar yeniden yazılmaz, döviz kurlarıyla çevrilir.

![Künye sekmesi](img/kunye.png)

### Ekip

**Ekip** sekmesinde kişiyi ve proje rolünü seçip **Ekibe ekle**’ye basın. “Kaynak yok” yazan kişinin maliyeti hesaplanamaz; PMO aynı satırdan kaynak oluşturabilir. **Projede engelle**, kişinin yalnızca bu projeyi görmesini engeller; üyeliği korunur.

![Ekip sekmesi: proje rolleri ve kaynaklar](img/ekip.png)

## İş listesi

**Liste** sekmesi bütün iş ağacını gösterir.

![Liste sekmesi](img/liste.png)

- **Eklemek için** tip, başlık ve üst öğeyi seçip **Ekle**’ye basın. Üst öğe, işin ağaçtaki yerini belirler; ekranda sonradan değiştirilemediği için ekleme sırasında doğru seçin.
- **Düzenlemek için** hücreye çift tıklayın ya da F2’ye basın; Tab sonraki hücreye geçer.
- **Ayrıntı için** anahtara tıklayın ya da Enter’a basın.
- **Toplu işlem için** satırları seçin (Boşluk, Shift ile aralık, Ctrl+A tümü); durum, sorumlu, öncelik, sprint ve son tarih birlikte değişir.
- **Silmek için** satırları seçip toplu düzenleme çubuğundaki **Sil**’e basın. Alt işler de silinir.

Fazların süresi ve tarihleri alt işlerinden hesaplanır, elle yazılmaz.

## Gantt ve zamanlama

**Gantt**, süre ve bağımlılıklara göre hesaplanan planı gösterir. Kritik yol kırmızıdır: buradaki bir gecikme proje bitişini erteler.

![Gantt, aylık görünüm; gri çizgiler seçili baseline](img/gantt.png)

| Yapmak istediğiniz | Nasıl |
| --- | --- |
| İşi ileri almak | Çubuğu sürükleyin; “şu tarihten önce başlamasın” kısıtı konur |
| Süreyi değiştirmek | Çubuğun sağ kenarını çekin |
| İki işi bağlamak | Çubuğun sağındaki noktayı diğer çubuğa sürükleyin (biri bitince diğeri başlar) |
| Bağlantıyı silmek | Oka tıklayıp seçin, **Seçili bağlantıyı sil**’e basın |
| Yakınlaştırmak | Gün, Hafta, Ay, Çeyrek |
| Tabloyu genişletmek | Sütun kenarlarını ya da tablo ile grafik arasındaki ayırıcıyı sürükleyin |

Gantt’ta görünen tarihler bir önizlemedir. Kalıcı yapmak için **Planı kaydet**’e basın (Liste sekmesindeki **Zamanla** da aynı işi yapar). İşlerim, Takvim ve Kapasite kaydedilen tarihleri kullanır.

Dört bağlantı türü (FS, SS, FF, SF), gecikme günü ve sekiz tarih kısıtı işin ayrıntı panelinden ayarlanır.

### Başka projeye bağlama

Gantt’ın üstündeki **Başka projeden bağlantı** alanına önceki projenin milestone anahtarını yazın, bu projedeki milestone’u seçip **Bağla**’ya basın. Bağlantı yalnızca iki milestone arasında kurulur ve diğer projenin **kaydedilmiş** tarihini kullanır.

### Baseline

Plan onaylanınca **Yeni baseline adı**’nı yazıp **Baseline al**’a basın. Sonra listeden bir baseline seçerseniz eski plan gri çizgiyle, bitiş farkı “Sapma” sütununda iş günü olarak görünür. Baseline sınırı yoktur. Maliyetli bir baseline, Kazanılmış değer sekmesi için gereklidir; bu yüzden önce saat atamalarını yapın.

## Backlog ve sprintler

Backlog; story, görev ve bug’ları öncelik sırasıyla gösterir.

![Backlog: aktif sprint üstte, planlanan sprint altta](img/backlog.png)

1. **+ Sprint oluştur** ile ad, tarih, kapasite (story point) ve hedefi girin.
2. İşleri sürükleyerek sıralayın ve sprint’e taşıyın. Kapasite aşılırsa uyarı çıkar.
3. **Başlat**’a basın. Bir projede aynı anda tek aktif sprint olur; taahhüt edilen puan bu anda sabitlenir.
4. Süre dolunca **Sprinti kapat**’a basın ve bitmeyen işlerin gideceği yeri seçin (sonraki sprint ya da backlog).

Kapanan sprint değiştirilemez.

### Board

Board aktif sprint’in kartlarını gösterir; aktif sprint yoksa bütün açık işlerle Kanban olarak çalışır. Kartı başka sütuna sürüklemek işin durumunu değiştirir. **Kulvar** ile sorumluya ya da epic’e göre gruplayın.

![Board sekmesi](img/board.png)

Proje yöneticisi **Sütunları düzenle** ile sütun ekler, ad ve WIP limiti verir. Limit aşılınca sütun kırmızı olur, ama taşıma engellenmez. “Bitti” kategorisindeki sütunlar tamamlanmış sayılır.

### Sprint raporları

**Sprintler** sekmesinde burn-down (puan ya da saat), burn-up ve kapanan sprintlerin hızı (velocity) bulunur. Gerçek çizgi ideal çizginin üstündeyse sprint geridedir.

![Burn-down grafiği](img/sprintler.png)

## Proje özeti

**Özet** sekmesi ilerleme, efor, bütçe ve durumu tek sayfada verir; altında milestone’lar, geciken işler ve önümüzdeki 14 günün işleri vardır. İlerleme, alt işi olmayan işlerden hesaplanır.

![Proje özeti](img/ozet.png)

## İçe aktarma

**İçe / dışa aktar** sekmesinde MS Project (XML) ya da Jira (CSV) dosyası yükleyebilirsiniz; en fazla 20 MB.

1. MS Project’te **Farklı Kaydet > XML**, Jira’da **Filtre > Dışa aktar > CSV (tüm alanlar)** ile dosyayı hazırlayın.
2. **Dosya seç** ile yükleyin. Program önce kontrol eder ve ne ekleneceğini gösterir.
3. Dosyadaki kişileri kullanıcılarla ya da kaynaklarla eşleyin. Yeni kaynak oluşturmak için PMO ya da yönetici yetkisi gerekir.
4. Jira’da sprint varsa ilk sprint’in başlangıcını ve süresini girin.
5. Uyarıları okuyun, sonra **… işi içe aktar** düğmesine basın. Bu düğmeye kadar hiçbir şey yazılmaz.

![İçe aktarma önizlemesi: ne ekleneceği ve kişi eşleme](img/icepreview.png)

## Dışa aktarma

- **Bütün proje:** aynı sekmeden MS Project XML, Excel ya da CSV indirin.
- **Yalnızca ekrandaki tablo:** ilgili sekmedeki **Excel’e aktar** düğmesini kullanın.
- **Kağıt ya da PDF:** Gantt, Özet ve raporlardaki **Yazdır** düğmesini kullanın ([5. bölüm](5-portfoy-ve-raporlar.md)).

---

[← Günlük kullanım](2-gunluk-kullanim.md) · [Bölümler](README.md) · [Bütçe ve onaylar →](4-butce-ve-onaylar.md)
