# Deploy sweg-ai lists backend

Pipeline mengirim biner ke server lewat SSH. Migrasi jalan sebagai unit
systemd oneshoot. API jalan sebagai service systemd. Tanpa Docker.

## Berkas

- `.github/workflows/ci.yml` - CI (vet, test, build) dan CD (deploy).
- `deploy/sweg-ai.service` - unit service API.
- `deploy/sweg-ai-migrate.service` - unit migrasi (`goose up`).
- `deploy/sudoers` - izin sudo terbatas untuk user deploy.

## Setup server (sekali jalan)

Asumsi: Ubuntu/Debian dengan systemd. Pastikan `rsync` dan `curl` terpasang.

1. Buat user system untuk service:

   ```sh
   useradd --system --home /opt/sweg-ai \
     --shell /usr/sbin/nologin sweg-ai
   ```

2. Buat direktori. User deploy memiliki `/opt/sweg-ai`:

   ```sh
   install -d -o deploy -g deploy -m 755 /opt/sweg-ai
   install -d -o root -g root -m 755 /etc/sweg-ai
   ```

3. Tulis `/etc/sweg-ai/env` dengan mode 600 milik root. Isi lihat
   `.env-example`: `DB_URL`, `MIGRATE_DB_URL`, `JWT_SECRET`, `JWT_ACCESS_TTL`,
   `JWT_REFRESH_TTL`, `SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`,
   `SMTP_PASSWORD`, `MAIL_FROM`, `MAGIC_LINK_TTL`,
   `MAGIC_LINK_BASE_URL`. Tambah `APP_ENV=prod` dan `APP_ADDR=:8080`.
   Di `APP_ENV=prod`, `SMTP_HOST`, `SMTP_USERNAME`, `SMTP_PASSWORD`,
   `MAIL_FROM`, dan `MAGIC_LINK_BASE_URL` wajib terisi (kosong = proses panic
   saat boot). Ambil kredensial SMTP dari dashboard Sumopod: host
   `smtp.sumopod.com`, port `465`, SSL aktif. Koneksi hanya implicit TLS
   (SSL); port STARTTLS seperti 587 tidak didukung. Pastikan domain pengirim
   aktif di sisi Sumopod sebelum mengaktifkan prod. Publikasikan juga SPF,
   DKIM, DMARC, dan Null MX untuk domain `MAIL_FROM`. Tanpa itu email OTP
   masuk spam. Ikuti `deploy/EMAIL-DNS-CHECKLIST.md` langkah demi langkah.
   Set `DOCS_UI=1` bila UI Scalar di `/docs` mau hidup di prod.
   Set `CORS_ORIGINS=https://ai.swegrowth.id` agar frontend statis boleh
   memanggil API dari browser (tanpa ini register/login kena blok CORS).
   Set `SUPABASE_URL` dan `SUPABASE_PUBLISHABLE_KEY` dari project Supabase
   swegrowth.id agar tombol "Masuk dengan swegrowth.id" jalan; jalankan
   `make migrate-up` (00013 dan 00014) dulu. Kosong = endpoint
   `/auth/supabase` menjawab 503.
   Opsional untuk katalog tools: set `TOOLS_SOURCE` untuk override sumber
   markdown (URL raw base atau direktori lokal `.md`, kosong = repo GitHub
   default) dan `TOOLS_SYNC_INTERVAL` untuk jadwal sync (default `24h`).
   Pastikan migrasi `00016_create_tools.sql` sudah terpasang untuk tabel
   `tools`.

4. Pasang unit service:

   ```sh
   install -m 644 deploy/sweg-ai.service /etc/systemd/system/
   install -m 644 deploy/sweg-ai-migrate.service /etc/systemd/system/
   systemctl daemon-reload
   systemctl enable sweg-ai.service
   ```

5. Pasang sudoers. Ganti user `deploy` di `deploy/sudoers` dengan user SSH
   deploy kamu. Lalu pasang:

   ```sh
   visudo -cf deploy/sudoers
   install -m 440 deploy/sudoers /etc/sudoers.d/deploy-sweg-ai
   ```

6. Amankan jaringan. Batasi port 8080 ke reverse proxy saja. Contoh Caddy:
   `reverse_proxy 127.0.0.1:8080`.

## Konfigurasi GitHub

Set secrets di Settings > Secrets and variables > Actions:

| Secret | Wajib | Nilai |
| --- | --- | --- |
| `DEPLOY_HOST` | ya | alamat server |
| `DEPLOY_USER` | ya | user SSH deploy, mis. `deploy` |
| `DEPLOY_SSH_KEY` | ya | private key ED25519 user deploy |
| `DEPLOY_PORT` | tidak | default `22` |
| `DEPLOY_PATH` | tidak | default `/opt/sweg-ai` |

Letakkan public key di `~/.ssh/authorized_keys` user deploy.
Environment `production` dibuat otomatis oleh workflow. Tambahkan
protection rules di environment itu bila perlu tinjauan manual.

## Alur deploy

- Push ke `main` atau pull request memicu job `checks`.
- Push ke `main` memicu job `deploy` setelah `checks` lulus.
- Urutan: rsync biner + `migrations/` + `release.env`, lalu migrasi,
  lalu restart API, lalu cek `http://127.0.0.1:8080/readyz`.
- Jika migrasi gagal, deploy berhenti. API lama tetap jalan.
- Jika cek kesehatan gagal, pipeline merah. Periksa server dengan
  `systemctl status sweg-ai` dan `journalctl -u sweg-ai`.

## Catatan

- Rollback: jalankan ulang workflow dari commit lama, atau `git revert`.
  Biner lama masih membaca `users.supabase_id`. Sebelum memasang biner lama,
  jalankan `goose down` untuk 00014 dulu. Tanpa itu login swegrowth.id dan
  register menjawab 500.
- Sebelum deploy yang menjalankan migrasi `00020_drop_wanted_posts.sql`, ekspor
  tabel `wanted_posts` bila data masih diperlukan. Rollback ke biner lama wajib
  menjalankan `goose down` untuk 00020 lebih dulu. Down membuat ulang tabel
  kosong dengan RLS; baris yang terhapus tidak kembali.
- `APP_VERSION` terisi otomatis dari git SHA via `release.env`.
- Bila `APP_ADDR` bukan port 8080, sesuaikan langkah `Health check`
  di `.github/workflows/ci.yml`.
- Sync news dan tools jalan di dalam proses API, bukan unit systemd terpisah:
  - News: sekali saat start, lalu tiap 6 jam. Gagal sync = log warning, daftar
    news lama tetap tersaji.
  - Tools: markdown (`providers.md`, `codingagents.md`, `ade.md`,
    `personalagents.md`) tetap
    menjadi SSOT dan disinkronkan ke tabel Postgres `tools` (migrasi
    `00016_create_tools.sql` dan `00021_tools_personal_agents_category.sql`) sekali saat start lalu tiap 24 jam (atau sesuai
    `TOOLS_SYNC_INTERVAL`, sumber lewat `TOOLS_SOURCE`). Untuk sync manual,
    jalankan `make sync-tools` di lokal atau `/opt/sweg-ai/bin/synctools`
    (opsional `-source <url-atau-dir>`) di server. Gagal sync = log warning,
    data terakhir di Postgres tetap tersaji.
  - Tools: flag `is_indonesian_creator` adalah kurasi database, di-seed sekali
    oleh migrasi seed (`00017_tools_indonesian_creator.sql` 15 id,
    `00018_tools_indonesian_backfill.sql` 13 id hasil re-audit), dan sync
    harian tidak pernah mengubahnya. Tandai manual bila perlu:
    `UPDATE tools SET is_indonesian_creator = true WHERE id = 'P-066';`

## Keamanan koneksi Supabase

- `DB_URL` untuk aplikasi boleh memakai pooler transaksi port `6543` atau koneksi langsung port `5432`.
- `MIGRATE_DB_URL` wajib untuk migrasi bila `DB_URL` memakai port `6543`. Pakai port `5432` (direct atau session pooler). Jangan pakai port `6543` untuk goose.
- Host remote wajib TLS. Kode menaikkan `sslmode` kosong menjadi `require`. Mode `disable`, `allow`, dan `prefer` untuk host remote ditolak.
- Untuk produksi, pakai `sslmode=verify-full` dan `sslrootcert=/etc/sweg-ai/supabase-ca.crt` bila sertifikat CA Supabase sudah dipasang.
- Aktifkan SSL enforcement di dashboard Supabase. Aktifkan network restrictions dan izinkan hanya IP server bila tersedia.
- Jalankan migrasi `00019_enable_rls.sql` agar tabel `public` tidak terbuka untuk role `anon` dan `authenticated`.
- Jalankan migrasi `00020_drop_wanted_posts.sql` untuk menghapus tabel, index, dan seluruh baris wanted. Deploy menjalankan migrasi ini sebelum me-restart API. Route Wanted lama dapat menjawab 500 selama jeda singkat.
- Putar password database bila pernah tersebar. Jaga `/etc/sweg-ai/env` mode `600` milik root.
