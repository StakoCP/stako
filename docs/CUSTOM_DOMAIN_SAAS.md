# Studi Kasus: Mengelola Multi-Domain & Custom Domain SaaS di Stako

Panduan ini menjelaskan cara mengarahkan banyak domain maupun custom domain milik pelanggan (*white-label / SaaS multi-tenant*) ke satu atau beberapa aplikasi Anda di Stako **tanpa perlu mengedit manual `/home/<akun>/web/<domain>/conf/nginx/server_addr.conf`** dan tanpa membuat daemon/systemd watcher sendiri untuk me-restart Nginx.

---

## Mengapa Tidak Perlu `server_addr.conf` + Systemd Watcher Manual?

Pada panel tradisional (seperti HestiaCP/VestaCP), alur manual biasanya terlihat seperti ini:

```text
[Aplikasi SaaS] -> tulis manual /home/akun/web/domain.com/conf/nginx/server_addr.conf
                -> systemd path watcher mendeteksi perubahan file
                -> systemctl reload/restart nginx
```

Di **Stako**, mekanisme tersebut sudah ditangani secara otomatis dan aman di level core daemon:

1. Setiap kali domain atau alias ditambahkan/diubah (melalui **Dashboard UI**, **CLI**, maupun **REST API**), Stako otomatis me-render ulang vhost Nginx di `/etc/nginx/sites-available/` (atau direktori vhost terkelola).
2. Stako menjalankan validasi `nginx -t` terlebih dahulu sebelum menerapkan perubahan (mencegah Nginx crash jika ada konfigurasi tidak valid).
3. Stako otomatis melakukan `nginx reload` (*zero-downtime reload*), serta bisa langsung menerbitkan sertifikat SSL Let's Encrypt.

---

## Arsitektur & Pilihan Pola

Pilih salah satu dari tiga pola berikut sesuai kebutuhan arsitektur aplikasi SaaS Anda:

| Pola | Kapan Digunakan | SSL / HTTPS |
| :--- | :--- | :--- |
| **Opsi 1: Wildcard Alias (`*.domain.com`)** | Pelanggan menggunakan subdomain milik Anda (mis. `toko1.saasanda.com`, `toko2.saasanda.com`) | 1 Sertifikat Wildcard (DNS-01, mis. Cloudflare) |
| **Opsi 2A: Custom Domain via Alias (API)** | Pelanggan menggunakan domain sendiri (CNAME ke `app.saasanda.com`), semua masuk ke vhost yang sama | Perlu SAN cert / SSL per domain jika HTTPS |
| **Opsi 2B: Dedicated Proxy Domain + Auto SSL (Direkomendasikan untuk SaaS)** | Pelanggan pakai domain sendiri (`tokositi.com`) dan butuh **HTTPS otomatis** | Let's Encrypt HTTP-01 otomatis per domain pelanggan |

---

## Opsi 1: Wildcard Subdomain (`*.domain.com`)

Cocok untuk arsitektur *multi-tenant* berbasis subdomain (`tenant1.domainanda.com`, `tenant2.domainanda.com`) yang diarahkan ke satu aplikasi utama.

### Langkah Setup
1. **DNS Record:** Buat wildcard `A` record `*` (dan `@`) pada DNS Anda mengarah ke IP server Stako.
2. **Domain / Alias di Stako:**
   - Tambahkan domain utama `domainanda.com` (atau pilih template `proxy` jika mengarah ke container/port aplikasi).
   - Pada kolom **Aliases**, masukkan `*.domainanda.com`.
3. **Wildcard SSL (DNS-01):**
   - Untuk HTTPS pada seluruh subdomain sekaligus, gunakan challenge `dns-01` dengan provider DNS (mis. Cloudflare) melalui UI SSL atau API:

```bash
curl -X POST https://panel.domainanda.com:8443/api/v1/domains/{DOMAIN_ID}/ssl \
  -H "Authorization: Bearer $STAKO_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "challenge": "dns-01",
    "wildcard": true,
    "dns_provider": "cloudflare"
  }'
```

Aplikasi backend Anda cukup membaca header `Host` (atau `X-Forwarded-Host`) untuk mengenali tenant mana yang sedang diakses.

---

## Opsi 2A: Custom Domain Pelanggan via Update Alias (API)

Jika aplikasi Anda ingin menambahkan custom domain milik pelanggan ke satu vhost utama secara terprogram (pengganti langsung edit `server_addr.conf`):

```bash
curl -X PATCH https://panel.domainanda.com:8443/api/v1/domains/{DOMAIN_ID} \
  -H "Authorization: Bearer $STAKO_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "aliases": [
      "*.domainanda.com",
      "tokopelanggan1.com",
      "www.tokopelanggan1.com"
    ]
  }'
```

> **Catatan:** Setiap panggilan `PATCH` akan mengganti daftar alias, memvalidasi format domain/wildcard, me-render ulang konfigurasi Nginx, menjalankan `nginx -t`, dan me-reload Nginx secara otomatis.

---

## Opsi 2B: Dedicated Proxy Domain + Auto SSL per Pelanggan (Direkomendasikan)

Untuk SaaS yang mengizinkan pelanggan menghubungkan **custom domain sendiri dengan HTTPS otomatis** (Let's Encrypt HTTP-01), pendekatan terbaik adalah mendaftarkan setiap custom domain sebagai domain bertipe `proxy` yang mengarah ke aplikasi/container Anda, lalu memicu penerbitan SSL.

### Alur Otomasi dari Aplikasi SaaS Anda
1. Pelanggan mengarahkan `A` record atau `CNAME` domain mereka ke server Stako Anda.
2. Backend SaaS Anda memanggil REST API Stako untuk mendaftarkan domain sebagai reverse proxy ke container/port aplikasi.
3. Backend SaaS Anda memanggil endpoint SSL untuk menerbitkan sertifikat Let's Encrypt.

### Contoh cURL

**1. Login / ambil JWT token (atau gunakan API Key):**
```bash
TOKEN=$(curl -s -X POST https://panel.domainanda.com:8443/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d '{"username":"admin","password":"PASSWORD_ANDA"}' | jq -r '.token')
```

**2. Daftarkan custom domain pelanggan (langsung proxy ke container Docker):**
```bash
# Cara A: Menggunakan endpoint proxy container langsung
curl -X POST https://panel.domainanda.com:8443/api/v1/docker/containers/{CONTAINER_ID}/proxy \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "domain_id": "{DOMAIN_ID_BARU}",
    "container_port": 8080,
    "path": "/",
    "issue_ssl": true
  }'
```

Atau **Cara B** (membuat domain baru sekaligus proxy target, lalu issue SSL):
```bash
# 1) Buat domain proxy baru
DOMAIN_ID=$(curl -s -X POST https://panel.domainanda.com:8443/api/v1/domains \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "domain": "tokopelanggan.com",
    "aliases": ["www.tokopelanggan.com"],
    "template": "proxy",
    "proxy_target": "http://127.0.0.1:20001"
  }' | jq -r '.id')

# 2) Terbitkan SSL Let'\''s Encrypt (HTTP-01)
curl -X POST "https://panel.domainanda.com:8443/api/v1/domains/${DOMAIN_ID}/ssl" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"challenge": "http-01"}'
```

### Contoh Integrasi Node.js / TypeScript (SaaS Backend)

```ts
const STAKO_API = "https://panel.domainanda.com:8443/api/v1";
const STAKO_TOKEN = process.env.STAKO_API_TOKEN!;

async function attachCustomerDomain(customDomain: string, upstreamPort: number) {
  const headers = {
    Authorization: `Bearer ${STAKO_TOKEN}`,
    "Content-Type": "application/json",
  };

  // 1. Buat vhost proxy (Nginx otomatis di-test & di-reload oleh Stako)
  const createRes = await fetch(`${STAKO_API}/domains`, {
    method: "POST",
    headers,
    body: JSON.stringify({
      domain: customDomain,
      template: "proxy",
      proxy_target: `http://127.0.0.1:${upstreamPort}`,
    }),
  });

  if (!createRes.ok) {
    throw new Error(`Gagal membuat domain: ${await createRes.text()}`);
  }
  const { id: domainId } = await createRes.json();

  // 2. Terbitkan sertifikat SSL Let's Encrypt otomatis
  const sslRes = await fetch(`${STAKO_API}/domains/${domainId}/ssl`, {
    method: "POST",
    headers,
    body: JSON.stringify({ challenge: "http-01" }),
  });

  if (!sslRes.ok) {
    throw new Error(`Domain terbuat, namun SSL gagal: ${await sslRes.text()}`);
  }

  return { domainId, status: "active_https" };
}
```

---

## Studi Kasus Tambahan: Multi-Container Port Sama + Persistent Upload Volume

Jika Anda menjalankan **beberapa aplikasi/tenant berbeda dalam Docker** yang di dalamnya sama-sama mendengarkan port internal `8080` (atau `3000`):

1. **Port Host Otomatis (Tidak Bentrok):**
   Saat membuat container di Stako dengan `ports: ["8080"]` (atau `container_port: 8080`), Stako otomatis mengalokasikan port host lokal yang aman di `127.0.0.1`:
   - Container Aplikasi A (`8080/tcp`) -> `127.0.0.1:20001`
   - Container Aplikasi B (`8080/tcp`) -> `127.0.0.1:20002`
   Port internal container tetap `8080`, sementara Nginx mengarahkan domain masing-masing ke port host `20001` dan `20002`.

2. **Persistent Storage untuk File Upload:**
   Agar file upload pengguna tidak hilang saat container di-restart atau di-update image-nya, mount folder lokal user Stako ke dalam container:
   ```text
   /home/<user>/apps/saas-app/uploads:/app/uploads
   ```
   Via API `POST /api/v1/docker/containers`:
   ```json
   {
     "name": "saas-tenant-a",
     "image": "ghcr.io/org/saas-app:latest",
     "ports": ["8080"],
     "volumes": [
       "/home/akun/apps/saas-app/uploads:/app/uploads"
     ]
   }
   ```

---

## Opsi Lanjutan: Custom Nginx Snippet per Domain

Jika Anda tetap membutuhkan directive Nginx khusus (misalnya custom `proxy_read_timeout`, `client_max_body_size 100M`, header khusus, atau blok `location` tambahan), Anda **tidak perlu** mengedit file konfigurasi inti secara manual.

Gunakan endpoint Custom Nginx di Stako (atau melalui tab Nginx pada halaman Domain di UI):

```bash
curl -X PUT https://panel.domainanda.com:8443/api/v1/domains/{DOMAIN_ID}/custom-nginx \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "snippet": "client_max_body_size 100M;\nproxy_read_timeout 300s;\nproxy_set_header X-Tenant-Host $host;"
  }'
```

Stako akan menyimpan snippet tersebut di direktori konfigurasi Nginx domain terkait (`/home/<user>/web/<domain>/conf/nginx/*.conf`), menjalankan `nginx -t`, dan me-reload Nginx secara otomatis apabila valid.

---

## Ringkasan Best Practice

- **Jangan gunakan cron/systemd file watcher manual** untuk me-restart Nginx; serahkan siklus render + `nginx -t` + `reload` ke API/UI Stako.
- **Gunakan `127.0.0.1:<auto_port>`** untuk container Docker sehingga port aplikasi tidak terekspos langsung ke publik dan melewati Nginx (SSL + rate limit + header forwarding).
- **Selalu verifikasi DNS pelanggan** (CNAME/A record sudah mengarah ke IP server Stako) sebelum memanggil `POST /api/v1/domains/{id}/ssl` dengan `http-01`.
