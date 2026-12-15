# ADR 0008 — Bağımlılık ve zamanlama API'si

- Durum: Kabul edildi (ilk sürüm)
- Tarih: 2026-12-15

## Bağlam

`internal/schedule` saf bir CPM motoru (FS/SS/FF/SF, gecikme, takvim, kritik
yol). İş kırılımı ise ağaç: faz/epic gibi özet öğeler ve onların altındaki
yapraklar. API'nin bu ikisini birleştirmesi ve tarihleri iş öğelerine yazması
gerekiyor (FR-307, FR-401..404).

## Karar

- **Yapraklar planlanır, özetler toplanır.** Çocuğu olan öğe özet sayılır:
  başlangıcı çocuklarının en erkeni, bitişi en geçi; bolluğu en küçük çocuk
  bolluğu; çocuklarından biri kritikse kritik.
- **Özete bağlantı** tüm yapraklarına uygulanır (MS Project davranışı):
  `Faz 1 → Milestone` Faz 1'in bütün yapraklarından milestone'a bağlantı
  demektir. Bir öğe kendi atasına veya torununa bağlanamaz.
- **Süre:** `duration_days`; milestone 0. Süresi olmayan yaprak 1 iş günü
  sayılır ve sonuçta `duration_estimated: true` ile işaretlenir.
- **Kısıtlar:** `start_no_earlier_than` motorun "en erken başlangıç"ı olur
  ve özetten yapraklarına geçer. `must_start_on` şimdilik aynı şekilde
  uygulanır; ağ başlangıcı ileri iterse uyarı verilir (kesin sabitleme yok).
  `finish_no_later_than` ve `deadline` tarihleri değiştirmez, kaçırılırsa
  uyarı verir. Proje bitiş tarihi aşılırsa proje uyarısı.
- **Takvim:** projenin takvimi, üst takvimleriyle; yakın takvimin istisnası
  kazanır. Haftalık çalışma günleri projenin kendi takviminden. Takvim yoksa
  Pazartesi–Cuma.
- **Önizleme ve kaydetme:** `GET /projects/{key}/schedule` hesaplar, yazmaz
  (her rol). `POST` hesaplar ve tüm öğelerin `start_date`/`finish_date`'ini
  tek sorguda yazar; yalnızca değişenler güncellenir, `audit_log`'a tek
  kayıt düşer. Planlama elle, kullanıcı tetikler; değişiklikte otomatik
  yeniden planlama yok.
- **Döngüler** bağlantı eklenirken reddedilir (409 `dependency_cycle`,
  özet genişletmesi dahil); taşıma gibi başka yollardan oluşursa planlama
  aynı hatayı verir. Bağlantı yazmaları proje satırı kilitlenerek sıraya
  sokulur, eşzamanlı iki bağlantı birlikte döngü kuramaz.
- Bağlantılar proje içinde planlanır. Projeler arası milestone bağlantıları
  için bkz. ADR 0011.

## Sonuçlar

- 5.000 öğe / ~10.000 yaprak bağlantısı hesaplaması ~30 ms
  (`BenchmarkComputeSchedule5k`); hedef 200 ms.
- Özetten özete bağlantı yaprak sayılarının çarpımı kadar kenar üretir;
  çok büyük fazlar arasında bu maliyet ölçülerek izlenmeli.
- Kaynak dengeleme, baseline, `must_start_on`'un kesin sabitlenmesi ve
  geriye doğru planlama (bitişten) kapsam dışı.
