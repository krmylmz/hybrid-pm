# Gereksinimler (özet)

Tam doküman — proje planı, roadmap, fonksiyon listesi (FR-xxx), fonksiyonel olmayan
gereksinimler, veri modeli, ekranlar, platform ve riskler:
<https://claude.ai/artifact/A5sAy2hZs129ERPiVDKpni>

Bu dosya repo içinde kalıcı bağlam içindir; ayrıntı ve güncel durum için tam
dokümana bakın. Fonksiyon ID'leri commit ve PR'larda kullanılır.

## Hedef

Waterfall ve agile işleri tek veri modelinde yöneten; efor, maliyet ve kapasiteyi
anlık gösteren; sade arayüzlü ve API-first bir proje yönetim platformu.

## Modüller

| Mod. | Konu | ID aralığı |
| --- | --- | --- |
| M1 | Kimlik, organizasyon ve yetki | FR-101..109 |
| M2 | Portföy ve proje yönetimi | FR-201..209 |
| M3 | İş kırılımı (WBS ve agile) | FR-301..312 |
| M4 | Planlama ve zamanlama (Gantt, milestone, sprint) | FR-401..412 |
| M5 | Efor ve zaman takibi (timesheet ve onay) | FR-501..510 |
| M6 | Maliyet ve bütçe | FR-601..610 |
| M7 | Kaynak ve kapasite planlama | FR-701..708 |
| M8 | Raporlama ve dashboard | FR-801..809 |
| M9 | Bildirim ve işbirliği | FR-901..906 |
| M10 | Entegrasyon, API ve veri taşıma | FR-1001..1010 |
| M11 | Yönetim ve denetim | FR-1101..1105 |

## Roadmap

| Dilim | Hafta | Öne çıkanlar |
| --- | --- | --- |
| Hazırlık | 1–6 | Gereksinim ve prototip, Gantt ve motor spike, auth/RBAC/tenant, CI/CD |
| MVP | 7–20 | WBS + agile kırılım, Gantt ve milestone, backlog/board/sprint, timesheet ve onay, bütçe/maliyet/kur, REST API, import |
| v1 | 21–36 | Baseline, kritik yol, kapasite ısı haritası, kazanılmış değer, portföy dashboard, webhook, SSO |
| v2 | 37+ | Senaryo planlama, kaynak dengeleme, ERP ve Git entegrasyonu, otomasyon, mobil |

## Alınan kararlar

- İlk üç fazda yalnızca şirket içi kullanım, ardından dış kullanım. Multi-tenant yapı baştan kurulur.
- Gantt: açık kaynak çekirdek üzerine kendi bileşenimiz; ticari kullanıma açılmadan önce lisans yeniden incelenir (ADR 0003).
- Dağıtım: bulut veya on-premise (aynı Docker imajı).
- Timesheet onayı MVP'de.
- Bir ana para birimi + bir raporlama para birimi; kurlar ilk fazlarda elle girilir (ADR 0005).
- Story point ile saat arasında dönüşüm yok (ADR 0004).

## Performans hedefleri (seçme)

- API p95 < 150 ms; 5.000 satırlık Gantt < 1 sn açılış, 60 fps kaydırma.
- Zamanlama motoru: 5.000 görev / 10.000 bağımlılık < 200 ms.
- RPO 5 dk / RTO 1 saat; %99,9 çalışma süresi.
