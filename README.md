# Hybrid PM

Waterfall ve agile işleri tek veri modelinde yöneten, efor, maliyet ve kapasiteyi
anlık gösteren, sade arayüzlü ve API-first proje yönetim platformu.

- Kullanım kılavuzu: [docs/kilavuz](docs/kilavuz/README.md)
- Kapsam ve fonksiyon listesi: [docs/requirements.md](docs/requirements.md)
- Mimari kararlar: [docs/adr](docs/adr)
- API taslağı: [api/openapi.yaml](api/openapi.yaml)

## Hızlı başlangıç

Gerekenler: Go 1.26+, Node 22+, Docker (veritabanı için) veya yerel PostgreSQL 16.

```bash
make db-up        # PostgreSQL'i Docker'da başlatır
make web          # arayüzü derler (web/dist)
make run          # sunucu: http://localhost:8080
```

Arayüz geliştirirken iki terminal kullanın: birinde `make run`, diğerinde
`cd web && npm run dev` (http://localhost:5173, API çağrıları :8080'e yönlenir).

## Sadece Docker ile (Mac / kendi bilgisayarınız)

Go, Node veya yerel PostgreSQL gerekmez; repo klasöründe tek komut:

```bash
./scripts/local.sh              # git pull + imajı derle + uygulamayı yeniden başlat (veri silinmez)
./scripts/local.sh demo         # aynısı + veritabanını SİLİP güncel demo verisiyle doldurur (onay sorar)
./scripts/local.sh --port 8081  # başka portta ayrı bir uygulama (veritabanı ortak)
./scripts/local.sh logs         # uygulama logu
./scripts/local.sh stop         # uygulamayı durdurur
```

Veritabanı `hpm-pg` konteynerinde (port 5433, ilk seferde kurulur), uygulama
http://localhost:8080 adresinde arka planda çalışır. Demo girişi: organizasyon `demo`,
kullanıcı `admin`, şifre `Demo.2026!` (bkz. [docs/demo-data.md](docs/demo-data.md)).

## Testler

```bash
make test         # Go vet + testler, web lint + tip kontrolü
make test-sql     # boş bir veritabanına migration'ları uygular ve SQL testlerini koşar
```

## Üretim imajı

```bash
make docker       # tek binary, distroless, root olmayan kullanıcı
docker compose up -d --build
```

## Durum

Faz 1: HTTP sunucusu, gömülü arayüz, zamanlama motoru (CPM), çekirdek
veritabanı şeması (RLS ile tenant izolasyonu), veritabanı bağlantısı,
e-posta + parola ile oturum (Argon2id, ADR 0007; deneme sınırı, parola
sıfırlama ve değiştirme, kullanıcı daveti ve yönetimi), proje ve iş öğesi
CRUD (WBS ağacı, taşıma, sıralama, arşiv), bağımlılıklar ve zamanlama API'si
(ADR 0008), CI.

Uç noktalar: `/healthz` (süreç ayakta), `/readyz` (veritabanı erişilebilir),
`/api/v1/...` (bkz. [api/openapi.yaml](api/openapi.yaml)).

İlk kullanım: arayüzde "Yeni organizasyon oluştur" ile bir organizasyon ve
yönetici hesabı açın (dev'de açık; prod'da `ALLOW_SIGNUP=true` ile bir kez açın).

Veritabanı entegrasyon testleri (API uçtan uca testleri dahil) için:

```bash
TEST_DATABASE_URL=postgres://postgres:postgres@localhost:5432/postgres go test ./...
```
