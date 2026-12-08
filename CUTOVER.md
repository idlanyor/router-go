# Rencana cutover Bun ke gateway Go

**Status: selesai dijalankan 8 Desember 2026.** Produksi dilayani Go native dan Go memegang refresh token. Rollback sekarang memakai jalur B. Refresh pertama ke provider asli belum terverifikasi.

Nginx tidak perlu diubah. `router.irengcloud.com` sudah menuju `irengrouter-go.service` di `127.0.0.1:20132`. Cutover berarti mengubah layanan itu dari mode proxy ke mode native lewat sebuah *drop-in* systemd.

## Yang akan hilang atau berubah

Putuskan dulu apakah daftar ini bisa diterima.

| Hal | Dampak |
| --- | --- |
| Claude untuk klien selain Claude Code (termasuk bot) | HTTP `429`, kecuali `IR_CLAUDE_API_KEY` diisi |
| `/v1/responses/compact` untuk Codex | Backend Codex menjawab `404`. Pemadatan lewat `/v1/responses` (`compaction_trigger`) berjalan |
| `/v1/images`, `/v1/audio`, `/v1/search`, `/v1/web/fetch`, `/v1/models/{kind}`, `/v1beta` | Belum ada |
| Dashboard: tunnel, translator, media, pricing | Belum berfungsi. Halaman CLI tools, proxy pool, dan skills sudah dibuang. Custom provider sudah dipindahkan |
| Pengaturan selain combo dan token saver (termasuk ganti password) | Ditolak dengan HTTP `400` |
| Biaya untuk request baru | Tidak dihitung |
| Klien yang menembak port `20128` langsung | Terputus. Go hanya mendengarkan loopback `20132` |
| Antigravity dan DeepSeek bawaan | Tidak ada rute |

`IR_CLAUDE_API_KEY` adalah cadangan untuk **semua** klien Claude. Claude Code juga akan memakai key itu (dan ditagih) saat akun OAuth kena limit.

Belum teruji: rotasi refresh token ke provider asli, dashboard native di browser, dan model Codex `-review` ke provider asli.

## 1. Persiapan (tanpa downtime)

```sh
cd /home/roy/9router/apps/gateway
go test ./... && go vet ./...
go build -o /tmp/irengrouter-go.new .
sudo cp /usr/local/libexec/irengrouter-go /usr/local/libexec/irengrouter-go.pre-cutover
sudo install -m 755 /tmp/irengrouter-go.new /usr/local/libexec/irengrouter-go
```

Binary baru masih berjalan dalam mode proxy sampai drop-in dipasang.

Buat file konfigurasi privat. `APP_KEY` mengenkripsi token OAuth, jadi jangan diganti setelah impor.

```sh
sudo install -m 640 -o root -g roy /dev/null /etc/irengrouter-go.env
sudo tee /etc/irengrouter-go.env >/dev/null <<EOF
APP_KEY=base64:$(openssl rand -base64 32)
IR_DATABASE_URL=sqlite:/var/lib/irengrouter-go/irengrouter.sqlite
IR_CODEX_OAUTH_BASE_URL=https://chatgpt.com/backend-api/codex
IR_CODEX_OAUTH_TOKEN_URL=https://auth.openai.com/oauth/token
IR_CODEX_OAUTH_CLIENT_ID=app_EMoamEEZ73f0CkXaXp7hrann
IR_CLAUDE_OAUTH_BASE_URL=https://api.anthropic.com/v1
IR_CLAUDE_OAUTH_TOKEN_URL=https://api.anthropic.com/v1/oauth/token
IR_CLAUDE_OAUTH_CLIENT_ID=9d1c250a-e61b-44d9-88ed-5944d1962f5e
EOF
```

Tambahkan `IR_CLAUDE_API_KEY=...` ke file itu jika bot harus tetap memakai Claude.

Cek apakah ada klien yang memakai port `20128` langsung. Ulangi beberapa kali pada jam sibuk. Hasil selain `127.0.0.1` harus dipindahkan ke domain publik lebih dulu.

```sh
ss -tn state established '( sport = :20128 )'
```

## 2. Hentikan Bun

Mulai dari sini API tidak tersedia sampai langkah 3 selesai.

```sh
pm2 stop 9
pgrep -af 'bun src/index.js'                       # periksa sisa instance lain
sudo fuser -v /home/roy/.9router/db/data.sqlite    # harus kosong
```

Pada 8 Desember 2026 ada instance kedua di port `20194` di luar pm2. Matikan dengan `kill <PID>` setelah memastikan PID-nya. Jangan lanjut selama masih ada proses yang membuka database.

## 3. Impor dan jalankan native (refresh masih mati)

```sh
umask 077
cd /var/lib/irengrouter-go
python3 -I -c 'import sqlite3,sys; s=sqlite3.connect("file:/home/roy/.9router/db/data.sqlite?mode=ro",uri=True); s.backup(sqlite3.connect(sys.argv[1]))' final.sqlite

set -a; . /etc/irengrouter-go.env; set +a
export APP_ENV=production
/usr/local/libexec/irengrouter-go migrate --force
/usr/local/libexec/irengrouter-go legacy:import /var/lib/irengrouter-go/final.sqlite
```

Tanpa `--force`, `migrate` di mode produksi membatalkan diri. Pastikan ringkasan impor menyebut 2 akun OAuth, dan jumlah key, combo, serta akun provider sesuai dengan Bun.

```sh
sudo mkdir -p /etc/systemd/system/irengrouter-go.service.d
sudo tee /etc/systemd/system/irengrouter-go.service.d/native.conf >/dev/null <<'EOF'
[Service]
EnvironmentFile=/etc/irengrouter-go.env
Environment=IR_LEGACY_PORT=
EOF
sudo systemctl daemon-reload
sudo systemctl restart irengrouter-go
```

## 4. Verifikasi

```sh
curl -fsS https://router.irengcloud.com/api/health
read -rs KEY    # tempel API key yang sudah ada
curl -fsS https://router.irengcloud.com/v1/models -H "Authorization: Bearer $KEY" | head -c 300
curl -fsSN https://router.irengcloud.com/v1/chat/completions -H "Authorization: Bearer $KEY" \
  -H 'Content-Type: application/json' \
  -d '{"model":"cx/gpt-6.2-sol","stream":true,"messages":[{"role":"user","content":"Reply OK"}]}'
```

Lalu periksa:

- [ ] Login dashboard dengan password lama.
- [ ] Halaman Usage mencatat request di atas.
- [ ] Combo `kanata-free` menjawab.
- [ ] Model `thv/...` menjawab.
- [ ] Claude Code menjawab lewat `cc/...`.
- [ ] Bot menjawab.
- [ ] `journalctl -u irengrouter-go -n 100` bersih dari error.

Jika ada yang gagal, lakukan **rollback A**. Token belum berubah, jadi Bun kembali seperti semula.

## 5. Ambil alih refresh token

Lakukan segera setelah langkah 4 lulus, sebelum access token Claude kedaluwarsa (umurnya hanya beberapa jam). Setelah langkah ini rollback tidak lagi mulus.

```sh
cd /var/lib/irengrouter-go
set -a; . /etc/irengrouter-go.env; set +a; export APP_ENV=production
/usr/local/libexec/irengrouter-go oauth:take-over bun-stopped
pm2 save    # supaya Bun tidak hidup lagi setelah reboot
```

Pantau sampai satu refresh Claude berhasil: request `cc/...` tetap menjawab setelah waktu kedaluwarsa lama terlewati. Jangan hapus proses atau database Bun sebelum itu.

## Rollback

**A. Sebelum `oauth:take-over`:**

```sh
sudo rm /etc/systemd/system/irengrouter-go.service.d/native.conf
sudo install -m 755 /usr/local/libexec/irengrouter-go.pre-cutover /usr/local/libexec/irengrouter-go
sudo systemctl daemon-reload
pm2 start 9
sudo systemctl restart irengrouter-go
curl -fsS https://router.irengcloud.com/api/health
```

**B. Sesudah `oauth:take-over`:** jalankan perintah yang sama, lalu `pm2 save`. Jika Go sudah sempat me-refresh, login ulang akun Codex dan Claude di dashboard Bun.

Usage, API key, dan combo yang dibuat di Go setelah cutover tidak ikut kembali ke Bun.

## Setelah stabil

Hapus `final.sqlite` (berisi kredensial). Simpan `/etc/irengrouter-go.env` bersama backup database: tanpa `APP_KEY`, token OAuth tidak bisa dibaca.
