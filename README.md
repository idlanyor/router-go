# IrengRouter Laravel Go

IrengRouter memakai backend Laravel Go 0.2 dan SQLite serta dashboard React/Vite di `gateway/web/`. Go menyajikan dashboard dari `gateway/web/dist/`. Server berjalan di `127.0.0.1:20132` dan memakai database di `gateway/storage/` secara default.

## Menjalankan

Gunakan Go 1.27 atau lebih baru. Jalankan dari `gateway/`.

```sh
mkdir -p -m 700 storage
cp .env.example .env
chmod 600 .env
go run . key:generate
```

Isi `IR_DASHBOARD_PASSWORD` di `.env` atau gunakan password dashboard Bun melalui impor data. Untuk meneruskan permintaan model, isi `IR_OPENAI_BASE_URL` dengan URL lengkap upstream, misalnya `https://api.openai.com/v1`. Isi `IR_OPENAI_API_KEY` bila diperlukan dan `IR_OPENAI_MODELS` dengan ID model yang dipisahkan koma agar muncul di `/v1/models`.

Untuk `/v1/messages`, isi `IR_ANTHROPIC_BASE_URL` dengan URL dasar upstream Anthropic-compatible, termasuk prefiks `/v1` jika digunakan. Isi `IR_ANTHROPIC_API_KEY` bila diperlukan.

```sh
go run . migrate
go run .
```

Build dashboard dari `gateway/` dengan `cd web && bun install --frozen-lockfile && bun run build`. Buka `http://127.0.0.1:20132/dashboard` setelah build selesai. Untuk build terpisah, jalankan `bun run build --outDir ../storage/web --emptyOutDir` dari `gateway/web/`, lalu atur `IR_WEB_DIST=storage/web` di `.env`. Gunakan halaman **Endpoint** untuk membuat API key dan arahkan klien ke `http://127.0.0.1:20132/v1`.

## Deploy produksi

Jalankan dari repo `gateway/` di server produksi sebagai pengguna layanan `irengrouter-go.service`.

```sh
./deploy.py --check
./deploy.py
```

`--check` membangun Go dan React/Vite, mencoba migrasi pada salinan SQLite, lalu menguji rilis baru dan binary lama di loopback. `./deploy.py` menjalankan pemeriksaan yang sama, membackup binary, aset, dan database aktif, lalu menghentikan layanan sebentar untuk migrasi dan pemasangan build. Setelah layanan aktif, skrip memeriksa health, status autentikasi dashboard, dan bundle JavaScript melalui loopback serta domain publik. Tahap produksi butuh `sudo -n` untuk mengelola layanan dan memasang binary.

Jika pemeriksaan produksi gagal, skrip mengembalikan binary dan aset lama. Database dikembalikan dari snapshot hanya jika layanan baru belum dicoba dijalankan. Setelah itu, rollback memakai database saat ini agar usage dan token yang sudah berotasi tetap tersimpan. Backup ada di `~/.local/state/irengrouter-deploy/` dengan akses privat.

## Cakupan saat ini

- Login dashboard dengan password dari konfigurasi dan sesi terenkripsi Laravel.
- Buat, lihat, ubah, nonaktifkan, dan hapus API key. Gateway memeriksa pembatasan endpoint dan model.
- Kelola combo (`/api/combos`) serta strategi combo, termasuk batas sticky round-robin, lewat `PATCH /api/settings`. Pengaturan yang belum didukung ditolak dengan HTTP 400.
- Token saver RTK (kompresi hasil tool), Caveman, dan Ponytail (instruksi tambahan di system prompt), dengan pengaturan dari snapshot atau dashboard. Klien bisa mematikannya per request dengan header `x-9router-token-saver: off`. Headroom dan capacity adapter tidak dipindahkan. Golden test di `tokensaver/testdata` membandingkan filter RTK dengan implementasi JavaScript.
- Daftar akun, custom provider, alias, model kustom, dan model nonaktif untuk pemilih model dashboard tanpa kredensial atau base URL. Dashboard bisa mengubah nama dan prioritas, menjeda, mengaktifkan, atau menghapus akun OAuth yang sudah dikelola Go. Setelah migrasi, impor ulang snapshot agar nama provider, model kustom, dan model nonaktif tersedia.
- Satu upstream OpenAI-compatible untuk `/v1/chat/completions`, `/v1/responses`, dan `/v1/embeddings`, termasuk meneruskan SSE.
- Satu upstream Anthropic-compatible untuk `/v1/messages`, termasuk meneruskan SSE dan header versi serta beta.
- `/v1/models` berisi combo, model custom provider yang punya akun (daftar aktif akun, atau diambil dari `/models` upstream), model Codex/Claude dari `routes/static_models.json`, dan `IR_OPENAI_MODELS`. Daftar disaring menurut scope API key.
- Klien `/v1/messages` dan `/v1/responses` bisa memakai model custom provider Chat Completions. `/v1/messages` juga bisa memakai Codex, dan `/v1/responses` bisa memakai Claude. Terjemahan lewat Chat Completions: blok thinking dan tool bawaan vendor (misalnya web search) tidak diteruskan, argumen tool dikirim setelah lengkap, dan `previous_response_id` ditolak.
- `/v1/responses/compact` diteruskan ke endpoint compact milik Codex atau provider Responses. Provider lain memperlakukannya seperti `/v1/responses` biasa, sama dengan Bun. Pada 8 Desember 2026 endpoint compact milik backend Codex menjawab `404`. Pemadatan lewat item `compaction_trigger` di `/v1/responses` berhasil diuji ke Codex asli.
- Halaman Quota menampilkan kuota akun OAuth Claude dan Codex (di-cache 5 menit) dan sisa kredit reset Codex. Memakai kredit reset dan *auto-ping* belum dipindahkan.
- Halaman publik `/quota` menampilkan sisa kuota dan waktu reset akun OAuth aktif tanpa login. Akun hanya diberi label seperti `Codex 1`; nama, ID, dan paket akun tidak dikirim. Baris yang disembunyikan di halaman Quota juga tidak muncul. API-nya (`/api/public/quota`) membaca upstream paling sering sekali per 5 menit untuk tiap akun, dan tidak tersedia selama `IR_LEGACY_PORT` aktif.
- Status akun di halaman Providers: aktif, atau error setelah upstream menolak akun (`401`, `402`, `403`) sampai ada request yang berhasil. Tombol uji model dan koneksi berfungsi, begitu juga tambah/hapus/nonaktifkan model dan alias. Custom provider dan API key-nya bisa ditambah, diubah, dinonaktifkan, dan dihapus, dan daftar modelnya bisa diambil. Provider bawaan ber-API-key dan proxy belum didukung. Impor ulang snapshot tidak menghapus provider yang dibuat di Go.
- Playground dashboard (`/api/dashboard/chat/completions` dan `/api/dashboard/models`) memakai routing yang sama dengan klien, diotorisasi sesi dashboard.
- Request `/v1/responses` ke Codex disesuaikan dengan syarat backend Codex seperti di Bun, dan model `-review` dipetakan ke model dasarnya.
- Ke upstream OAuth, gateway meneruskan `User-Agent`, `X-App`, dan `Originator` dari klien. Untuk Claude OAuth via `/v1/messages`, gateway juga meneruskan header sesi Claude Code dan metadata SDK yang benar-benar dikirim klien.
- Estimasi token Anthropic di `/v1/messages/count_tokens`, serta health, locale, dan aset dashboard.
- Dashboard Usage menampilkan jumlah request dan token menurut model, API key, endpoint, dan source IP. Grafik memakai UTC. Jumlah token berasal dari metadata upstream pada respons JSON hingga 2 MiB atau event SSE hingga 256 KiB. Tab Details memuat metadata request dengan filter dan pagination, termasuk status dan durasi. Usage tidak menyimpan payload atau kredensial. Dashboard menampilkan biaya historis hasil impor. Perhitungan biaya request baru belum tersedia.

Gateway mengambil source IP dari koneksi langsung. Jika gateway hanya bisa dijangkau dari reverse proxy, isi `IR_TRUSTED_PROXIES` dengan CIDR proxy, misalnya `127.0.0.1/32,::1/128`. Untuk proxy tersebut, gateway membaca `CF-Connecting-IP`, entri pertama `X-Forwarded-For`, lalu `X-Real-IP`. Konfigurasikan proxy agar menulis ulang header tersebut sebelum meneruskan permintaan.

Untuk instalasi gateway Go yang sudah ada, jalankan `go run . migrate` sebelum menjalankan versi ini.

## Manajemen Cloudflare

Buka **Cloudflare** di bagian **Tools** dashboard IrengRouter. Halaman React di `/dashboard/cloudflare` memakai sesi dashboard dan API gateway Go native. Gunakan `CF_APITOKEN` dan `CF_ACCID` di konfigurasi privat gateway. Token bersama perlu izin untuk setiap fitur yang dipakai. Variabel berikut dapat dipakai untuk menentukan token terpisah atau mengganti ID akun.

Untuk service systemd produksi, simpan variabel Cloudflare di `/etc/irengrouter-go.env`. File `.env` di workspace dipakai saat menjalankan gateway dari project, sedangkan `deploy.py` mempertahankan konfigurasi service yang sudah terpasang.

| Variabel | Fungsi dan izin token Cloudflare |
| --- | --- |
| `IR_CLOUDFLARE_DNS_API_TOKEN` | Lihat zone dan nameserver, serta buat, ubah, atau hapus record DNS. Batasi token ke zone yang dikelola dengan **Zone Read** dan **DNS Edit**. |
| `IR_CLOUDFLARE_ACCOUNT_ID` | ID akun Cloudflare untuk AI Gateway dan Workers AI. |
| `IR_CLOUDFLARE_AI_GATEWAY_API_TOKEN` | Lihat, buat, ubah pengaturan cache, logging, dan rate limit, atau hapus AI Gateway. Gunakan **AI Gateway Edit** pada akun yang dipilih. |
| `IR_CLOUDFLARE_WORKERS_AI_API_TOKEN` | Cari model Workers AI dan aktifkan model teks atau embedding di IrengRouter. Gunakan token akun dengan izin **Workers AI Read** untuk katalog dan inference. |

Atur `IR_CLOUDFLARE_IPV4_ONLY=true` jika Cloudflare membatasi token ke alamat IPv4. Opsi ini berlaku untuk API manajemen dan inference Workers AI.

Klik **Enable in IrengRouter** pada model yang dipilih. Model teks tersedia dengan prefiks `workers-ai/` dan model embedding memakai `workers-ai-embeddings/`. Prefiks diikuti ID lengkap model dari Cloudflare, misalnya `workers-ai/@cf/meta/llama-3.1-8b-instruct`. Model dapat dikelola kembali dari halaman Providers dan mengikuti scope API key IrengRouter. Token tetap di konfigurasi server dan hanya dikirim ke endpoint akun Cloudflare yang dikonfigurasi. Nyalakan ulang gateway setelah mengganti variabel konfigurasi.

## Impor data Bun

Jalankan dari `gateway/` dengan database Go yang terpisah. Buat snapshot SQLite konsisten melalui backup online SQLite atau fitur backup IrengRouter, lalu simpan snapshot di direktori privat.

```sh
go run . migrate
go run . legacy:import /path/to/bun-snapshot.sqlite
```

Impor membawa hash password dashboard, API key beserta scope dan status, serta riwayat `usageHistory`, termasuk biaya historis dan informasi akun. Jika `IR_DASHBOARD_PASSWORD` diisi, password dari konfigurasi diprioritaskan. Untuk mengulang impor dari instalasi Bun yang sama, gunakan snapshot terbaru. Riwayat yang sudah diimpor diperbarui tanpa duplikasi dan key lama yang sudah dihapus di Bun dinonaktifkan di Go. Key yang dibuat di Go dikelola terpisah.

Impor juga membawa alias model dan akun API-key aktif pada custom provider OpenAI-compatible, Anthropic-compatible, dan embeddings yang terhubung langsung, termasuk akun yang berlabel OAuth tetapi hanya memiliki API key. Provider OpenAI-compatible juga melayani `/v1/embeddings`. Database Go hasil impor memuat kredensial provider. Batasi akses direktori database seperti pada panduan di atas.

Dalam mode native Go, panggil model dengan `prefix/model` atau alias yang diimpor. Format request mengikuti endpoint provider. Go memilih akun yang mengizinkan model tersebut menurut prioritas, dan mencoba akun berikutnya setelah respons HTTP 401, 403, 429, atau 5xx sebelum mulai mengirim respons ke klien. Snapshot terbaru memperbarui akun dan alias yang diimpor.

Impor membawa daftar dan strategi combo. Impor ulang mengganti combo hasil impor, strategi default, dan batas sticky dengan isi snapshot, termasuk perubahan yang dibuat di Go. Combo buatan Go beserta strateginya dipertahankan. Jika namanya bentrok dengan combo di snapshot, impor dibatalkan. Dalam mode native Go, combo `fallback` dan `round-robin` menggunakan anggota dengan format API yang sama dari custom provider atau akun OAuth native. Round-robin menghormati batas sticky dari snapshot. API key harus mengizinkan nama combo yang diminta. Jika memakai database Go dari versi sebelumnya, jalankan migrasi dan impor ulang snapshot agar daftar anggota dan ID combo sesuai dengan Bun.

## Akun OAuth native

Atur `APP_KEY` dan variabel `IR_CODEX_OAUTH_*` atau `IR_CLAUDE_OAUTH_*` dengan base URL dan token endpoint dari konfigurasi layanan serta client ID yang sesuai dengan akun. Base URL Codex berakhir sebelum `/responses` dan base URL Claude berakhir sebelum `/messages`. Jalankan `go run . migrate`, lalu `go run . oauth:import /path/to/private-account.json`.

Untuk menghubungkan akun lewat dashboard, isi `IR_CODEX_OAUTH_AUTHORIZE_URL` dan `IR_CLAUDE_OAUTH_AUTHORIZE_URL` dengan endpoint otorisasi yang sesuai dengan client ID masing-masing. Jika pendaftaran klien memerlukan scope khusus, isi `IR_CODEX_OAUTH_SCOPE` atau `IR_CLAUDE_OAUTH_SCOPE`. Go menyimpan otorisasi PKCE selama 10 menit dan mengikatnya ke sesi dashboard. Di dashboard jarak jauh, tempel URL callback dari browser. Untuk Codex, gunakan pilihan tempel URL callback, dengan redirect `http://localhost:1455/auth/callback`. Refresh Codex mengirim form URL-encoded dan Claude mengirim JSON.

File akun memakai field `id`, `provider` (`codex` atau `claude`), `name`, `priority`, `access_token`, `refresh_token`, `expires_at` (RFC 3339), dan `account_id` jika backend Codex membutuhkannya. Token disimpan terenkripsi dan diperbarui saat mendekati kedaluwarsa. Go mengunci refresh per akun dan menyimpan refresh token hasil rotasi sebelum dipakai lagi. Akun yang mengembalikan `invalid_grant` atau kegagalan rotasi permanen dilewati sampai kredensial pengganti diimpor.

Jika Anthropic menolak access token dengan `401` atau `403`, Go mencoba memperbaruinya untuk akun Claude yang refresh-nya dikelola Go. Request diulang sekali jika token berubah. Untuk Claude OAuth, Go menggabungkan beta dari klien dengan penanda OAuth dan beta yang diperlukan isi request untuk context editing, interleaved thinking, atau fast mode.

Gunakan akun yang diotorisasi terpisah untuk pengujian. Pindahkan pengelolaan refresh token produksi ke Go setelah Bun berhenti mengelola akun tersebut. `legacy:import` juga membawa akun OAuth Codex dan Claude yang aktif dan tanpa proxy, dengan refresh dimatikan. Go memakai access token selama masih berlaku, sedangkan Bun tetap me-refresh. Impor ulang memperbarui token akun tersebut. Saat cutover, hentikan Bun, impor snapshot akhir, lalu jalankan `go run . oauth:take-over bun-stopped`. Setelah itu impor ulang tidak lagi menimpa akun tersebut. Untuk rollback ke Bun, akun yang tokennya sudah dirotasi Go perlu login ulang di Bun.

Go meneruskan `cx/model` atau `codex/model` lewat `/v1/responses` dan `cc/model` atau `claude/model` lewat `/v1/messages`. Untuk klien Chat Completions, `/v1/chat/completions` menerjemahkan request Codex ke Responses atau Responses Lite dan request Claude ke Messages, lalu mengembalikan JSON atau SSE. Jalur ini mendukung satu pilihan, teks dan gambar sesuai dukungan upstream, function tools, serta penggunaan token. Parameter sampling dan batas token Chat Completions tidak diteruskan ke Codex karena upstream Codex tidak menerimanya. Jalur Claude menerima batas token tetapi belum menerjemahkan structured `response_format`.

Isi `IR_CLAUDE_API_KEY` di konfigurasi privat untuk memungkinkan model `cc/...` dan `claude/...` memakai Claude Platform API. Gateway mencoba akun OAuth terlebih dahulu, lalu memakai API key ketika akun OAuth tidak tersedia atau mengembalikan `401`, `403`, `429`, atau `5xx` sebelum streaming dimulai. API key juga dapat dipakai tanpa konfigurasi OAuth dan penggunaan ditagihkan ke akun Claude Platform pemilik key. URL bawaan `https://api.anthropic.com/v1` dapat diganti dengan `IR_CLAUDE_BASE_URL`.

Untuk klien HTTP biasa yang perlu tetap memakai OAuth, isi `IR_CLAUDE_PLATFORM_ACCESS_TOKEN_FILE` dengan path privat ke access token dari aplikasi [Claude Platform OAuth yang terdaftar](https://platform.claude.com/docs/en/manage-claude/oauth-apps/linked-billing/credential-for-each-customer). Go memakai kredensial tersebut untuk `cc/...` dan `claude/...` di Messages dan Chat Completions. Mode ini memilih satu organisasi penagihan dan melewati akun Claude Code yang diimpor serta cadangan API key. Go membaca file setiap request sehingga proses yang mengelola OAuth Platform dapat menggantinya secara atomik setelah refresh. Simpan satu access token per file dan batasi izin baca ke proses gateway. URL bawaan `https://api.anthropic.com/v1` dapat diganti dengan `IR_CLAUDE_PLATFORM_BASE_URL`.

Alur OAuth dashboard untuk provider selain Claude dan Codex, impor massal Codex, Gemini, combo Fusion, pemilihan berdasarkan kapabilitas, proxy provider, media, pricing untuk request baru, serta pengaturan dashboard selain combo dan token saver masih perlu dipindahkan.

## Ingress produksi selama transisi

Langkah pindah penuh ke mode native beserta rollback ada di [CUTOVER.md](CUTOVER.md).

Jalankan Go di loopback dengan `IR_LEGACY_PORT` berisi port Bun. Go melayani aset dashboard dari `IR_WEB_DIST` dan meneruskan `/api`, `/v1`, serta `/v1beta` ke Bun. Login, konfigurasi provider, API key, riwayat usage, dan OAuth tetap memakai penyimpanan produksi Bun selama mode ini aktif. Respons API yang melewati Go membawa header `Via: 1.1 irengrouter-go`.

Set `APP_URL` ke URL publik dan `IR_TRUSTED_PROXIES` ke CIDR reverse proxy yang langsung terhubung ke Go. Setelah health, dashboard, sesi, dan streaming lulus dari alamat kandidat, alihkan upstream vhost Nginx ke port Go. Untuk rollback, arahkan kembali upstream Nginx ke port Bun dan reload Nginx.

Jalankan `go test ./...` untuk memeriksa alur login, API key, dan gateway dengan upstream lokal.
