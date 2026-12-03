// Stako Static Website — Bilingual ID / EN Switcher
(function () {
  const STORAGE_KEY = 'stako_site_lang';

  const DICT = {
    id: {
      'nav.home': 'Beranda',
      'nav.about': 'Tentang',
      'nav.installation': 'Instalasi',
      'nav.contact': 'Kontak',
      'nav.license': 'Lisensi',
      'home.title': 'Stako — Panel Kontrol Hosting Open-Source',
      'home.pill': 'Open Source • Lisensi MIT • Ubuntu 22.04 / 24.04 LTS',
      'home.h1': 'Control Panel Hosting Modern, Ringan, dan Aman Berbasis Go',
      'home.subtitle':
        'Kelola Nginx & Apache2, multi-PHP, MariaDB & PostgreSQL (PgBouncer + PITR), Rootless Docker, Git Preview Environments, WordPress Toolkit, Mail + SMTP Relay, Analitik Traffic VPS, dan Plugin komunitas dalam satu binary ringan.',
      'home.ctaInstall': 'Mulai Instalasi & Simulator',
      'home.ctaAbout': 'Pelajari Arsitektur',
      'home.previewAlt': 'Tampilan Dashboard Admin Stako Control Panel',
      'home.featuresTitle': 'Fitur Unggulan',
      'home.featuresSub': 'Dirancang untuk VPS pribadi, agensi web, hingga penyedia hosting skala produksi.',
      'home.f1Title': 'Web Server & Cache CDN',
      'home.f1Body':
        "Nginx, Apache2, atau hybrid Nginx+Apache2 dengan Let's Encrypt otomatis (termasuk Wildcard DNS-01), Cloudflare real-IP & purge, Redis Object Cache satu klik, dan Nginx Microcache.",
      'home.f2Title': 'Docker & Git Preview',
      'home.f2Body':
        'Rootless Docker + Compose, build dari GitHub atau path lokal dengan live rebuild tracker, serta Preview Environment otomatis per branch/PR lengkap dengan subdomain reverse proxy.',
      'home.f3Title': 'WordPress Toolkit',
      'home.f3Body':
        'Deteksi semua instalasi WordPress, update massal core/plugin/tema, staging satu klik, hardening keamanan, dan auto-login aman.',
      'home.f4Title': 'Database Lanjutan',
      'home.f4Body':
        'MariaDB + phpMyAdmin dan PostgreSQL + phpPgAdmin, lengkap dengan PgBouncer connection pooler, streaming replication, dan Point-in-Time Recovery (PITR).',
      'home.f5Title': 'Mail + SMTP Relay',
      'home.f5Body':
        'Postfix, Dovecot, Rspamd, DKIM/SPF/DMARC, dan dukungan Smarthost (Amazon SES, Mailgun, Brevo, SendGrid) per server maupun per domain.',
      'home.f6Title': 'Observabilitas & Traffic VPS',
      'home.f6Body':
        'Analitik bandwidth & traffic VPS real-time, log terpusat lintas layanan (Loki/Syslog), monitoring uptime & SSL, kesehatan SMART/inode/PSI, serta migrasi dari HestiaCP, cPanel, & VestaCP.',
      'home.quickTitle': 'Instalasi Cepat (Standard Preset)',
      'home.quickSub': 'Atau gunakan Simulator Installer untuk memilih paket secara kustom.',
      'home.openSim': 'Buka Simulator',

      'about.title': 'Tentang — Stako Control Panel',
      'about.h1': 'Tentang Stako',
      'about.subtitle':
        'Panel kontrol hosting open-source berlisensi MIT yang menggabungkan performa Go, antarmuka Svelte modern, dan isolasi keamanan berlapis.',
      'about.c1Title': 'Arsitektur Dual-Process (Least Privilege)',
      'about.c1Body':
        'stako-core berjalan sebagai user non-privileged untuk melayani Web UI, REST API (OpenAPI 3.1), dan SQLite WAL. Semua operasi sistem dieksekusi oleh stako-agent melalui Unix domain socket dengan allowlist perintah yang ketat.',
      'about.c2Title': 'Keamanan Bawaan',
      'about.c2Body':
        'Dilengkapi autentikasi TOTP 2FA, CSRF protection, enkripsi amplop AES-256-GCM untuk kredensial, audit log berantai hash (tamper-evident), nftables firewall, Fail2ban, ModSecurity WAF, dan mode Lockdown darurat.',
      'about.c3Title': 'Ekosistem Plugin Komunitas',
      'about.c3Body':
        'Komunitas dapat menambahkan modul, webhook event hook, halaman dashboard kustom, serta manifest aplikasi katalog baru tanpa perlu melakukan fork terhadap kode inti Stako.',
      'about.c4Title': 'Teknologi Inti',
      'about.c4Body':
        'Backend ditulis dalam Go (single static binary), frontend menggunakan Svelte 5 + Astro yang di-embed ke dalam binary, serta mendukung penuh Ubuntu 22.04 dan 24.04 LTS (amd64 & arm64).',

      'install.title': 'Instalasi & Simulator — Stako Control Panel',
      'install.h1': 'Instalasi & Simulator install.sh',
      'install.subtitle':
        'Pilih preset atau centang paket yang ingin Anda install pada server Ubuntu 22.04 / 24.04 LTS. Parameter install.sh akan diperbarui otomatis dan siap disalin.',
      'install.step1': '1. Pilih Preset Profil',
      'install.step1Desc':
        'Memilih preset otomatis menandai paket bawaan profil tersebut. Anda juga dapat mencentang/menghapus paket secara manual untuk mode Custom.',
      'install.presetBasic': 'Basic',
      'install.badgeLight': 'Ringan',
      'install.presetStd': 'Standard',
      'install.badgeRec': 'Direkomendasikan',
      'install.presetFull': 'Full',
      'install.badgeFull': 'Lengkap',
      'install.presetCustom': 'Custom',
      'install.presetCustomDesc': 'Otomatis aktif saat memilih paket manual',
      'install.step2': '2. Pilih Paket & Layanan',
      'install.coreReq': 'Wajib (Core)',
      'install.step3': '3. Opsi Tambahan',
      'install.verLabel': 'Versi Release:',
      'install.optUpdate': 'Update Binary Saja (--update)',
      'install.optSkip': 'Lewati apt upgrade (--skip-upgrade)',
      'install.optDry': 'Simulasi Dry-Run (--dry-run)',
      'install.step4': '4. Perintah Instalasi Siap Pakai',
      'install.copyBtn': 'Salin Perintah',
      'install.planTitle': 'Ringkasan Simulasi Paket',

      'contact.title': 'Kontak & Komunitas — Stako Control Panel',
      'contact.h1': 'Kontak & Komunitas',
      'contact.subtitle':
        'Stako dikembangkan secara terbuka oleh komunitas open-source. Gunakan kanal berikut untuk melaporkan bug, berdiskusi, atau berkontribusi.',
      'contact.c1Title': 'Bug & Permintaan Fitur',
      'contact.c1Body': 'Laporkan kendala instalasi, bug API/UI, atau ajukan ide fitur baru melalui GitHub Issues.',
      'contact.c1Btn': 'Buka GitHub Issues',
      'contact.c2Title': 'Diskusi Komunitas',
      'contact.c2Body': 'Tanya jawab seputar konfigurasi server, plugin komunitas, atau integrasi billing/WHMCS.',
      'contact.c2Btn': 'GitHub Discussions',
      'contact.c3Title': 'Laporan Keamanan',
      'contact.c3Body': 'Menemukan kerentanan keamanan? Laporkan secara privat melalui kebijakan keamanan repositori kami.',
      'contact.c3Btn': 'Security Advisories',
      'contact.c4Title': 'Kontribusi Kode & Plugin',
      'contact.c4Body': 'Kirim Pull Request atau publikasikan manifest plugin komunitas sesuai panduan kontribusi.',
      'contact.c4Btn': 'CONTRIBUTING.md',

      'license.title': 'Lisensi (MIT) — Stako Control Panel',
      'license.h1': 'Lisensi MIT',
      'license.subtitle':
        'Stako Control Panel dirilis sebagai perangkat lunak bebas dan sumber terbuka di bawah Lisensi MIT.',
    },
    en: {
      'nav.home': 'Home',
      'nav.about': 'About',
      'nav.installation': 'Installation',
      'nav.contact': 'Contact',
      'nav.license': 'License',
      'home.title': 'Stako — Open-Source Hosting Control Panel',
      'home.pill': 'Open Source • MIT License • Ubuntu 22.04 / 24.04 LTS',
      'home.h1': 'Modern, Lightweight, and Secure Go-Powered Hosting Control Panel',
      'home.subtitle':
        'Manage Nginx & Apache2, multi-PHP, MariaDB & PostgreSQL (PgBouncer + PITR), Rootless Docker, Git Preview Environments, WordPress Toolkit, Mail + SMTP Relay, VPS Traffic Analytics, and community plugins in one lightweight binary.',
      'home.ctaInstall': 'Start Installation & Simulator',
      'home.ctaAbout': 'Explore Architecture',
      'home.previewAlt': 'Stako Control Panel Admin Dashboard Preview',
      'home.featuresTitle': 'Key Features',
      'home.featuresSub': 'Built for personal VPS servers, web agencies, and production hosting providers.',
      'home.f1Title': 'Web Server & Cache CDN',
      'home.f1Body':
        "Nginx, Apache2, or hybrid Nginx+Apache2 with automated Let's Encrypt (including Wildcard DNS-01), Cloudflare real-IP & purge, 1-click Redis Object Cache, and Nginx Microcache.",
      'home.f2Title': 'Docker & Git Previews',
      'home.f2Body':
        'Rootless Docker + Compose, build from GitHub or local paths with a live rebuild tracker, plus automatic per-branch/PR Preview Environments with subdomain reverse proxy.',
      'home.f3Title': 'WordPress Toolkit',
      'home.f3Body':
        'Auto-discover WordPress sites, bulk core/plugin/theme updates, 1-click staging, security hardening, and secure auto-login.',
      'home.f4Title': 'Advanced Databases',
      'home.f4Body':
        'MariaDB + phpMyAdmin and PostgreSQL + phpPgAdmin, complete with PgBouncer connection pooling, streaming replication, and Point-in-Time Recovery (PITR).',
      'home.f5Title': 'Mail + SMTP Relay',
      'home.f5Body':
        'Postfix, Dovecot, Rspamd, DKIM/SPF/DMARC, plus per-server and per-domain Smarthost relay support (Amazon SES, Mailgun, Brevo, SendGrid).',
      'home.f6Title': 'Observability & VPS Traffic',
      'home.f6Body':
        'Real-time VPS bandwidth & traffic analytics, centralized cross-service logs (Loki/Syslog), uptime & SSL monitoring, SMART/inode/PSI health, and migration from HestiaCP, cPanel, & VestaCP.',
      'home.quickTitle': 'Quick Install (Standard Preset)',
      'home.quickSub': 'Or use the Installer Simulator to customize your server packages.',
      'home.openSim': 'Open Simulator',

      'about.title': 'About — Stako Control Panel',
      'about.h1': 'About Stako',
      'about.subtitle':
        'An MIT-licensed open-source hosting control panel combining Go performance, a modern Svelte UI, and defense-in-depth isolation.',
      'about.c1Title': 'Dual-Process Architecture (Least Privilege)',
      'about.c1Body':
        'stako-core runs as an unprivileged user serving the Web UI, REST API (OpenAPI 3.1), and SQLite WAL. All privileged OS operations run in stako-agent over a Unix domain socket with a strict command allowlist.',
      'about.c2Title': 'Built-in Security',
      'about.c2Body':
        'Includes TOTP 2FA authentication, CSRF protection, AES-256-GCM envelope encryption for credentials, tamper-evident hash-chained audit logs, nftables firewall, Fail2ban, ModSecurity WAF, and emergency Lockdown mode.',
      'about.c3Title': 'Community Plugin Ecosystem',
      'about.c3Body':
        'Community developers can add modules, webhook event hooks, custom dashboard pages, and catalog app manifests without forking Stako core.',
      'about.c4Title': 'Core Stack',
      'about.c4Body':
        'Backend written in Go (single static binary), frontend built with Svelte 5 + Astro embedded into the binary, with full support for Ubuntu 22.04 and 24.04 LTS (amd64 & arm64).',

      'install.title': 'Installation & Simulator — Stako Control Panel',
      'install.h1': 'Installation & install.sh Simulator',
      'install.subtitle':
        'Pick a preset or toggle packages to install on Ubuntu 22.04 / 24.04 LTS. The install.sh command updates live and is ready to copy.',
      'install.step1': '1. Choose a Profile Preset',
      'install.step1Desc':
        'Selecting a preset checks its default packages automatically. You can also toggle packages manually for Custom mode.',
      'install.presetBasic': 'Basic',
      'install.badgeLight': 'Lightweight',
      'install.presetStd': 'Standard',
      'install.badgeRec': 'Recommended',
      'install.presetFull': 'Full',
      'install.badgeFull': 'Complete',
      'install.presetCustom': 'Custom',
      'install.presetCustomDesc': 'Automatically active when selecting packages manually',
      'install.step2': '2. Select Packages & Services',
      'install.coreReq': 'Required (Core)',
      'install.step3': '3. Additional Options',
      'install.verLabel': 'Release Version:',
      'install.optUpdate': 'Update Binaries Only (--update)',
      'install.optSkip': 'Skip apt upgrade (--skip-upgrade)',
      'install.optDry': 'Dry-Run Simulation (--dry-run)',
      'install.step4': '4. Ready-to-Run Install Command',
      'install.copyBtn': 'Copy Command',
      'install.planTitle': 'Simulated Package Summary',

      'contact.title': 'Contact & Community — Stako Control Panel',
      'contact.h1': 'Contact & Community',
      'contact.subtitle':
        'Stako is developed openly by the open-source community. Use these channels to report bugs, ask questions, or contribute.',
      'contact.c1Title': 'Bugs & Feature Requests',
      'contact.c1Body': 'Report installation issues, API/UI bugs, or propose new features via GitHub Issues.',
      'contact.c1Btn': 'Open GitHub Issues',
      'contact.c2Title': 'Community Discussions',
      'contact.c2Body': 'Ask questions about server configuration, community plugins, or billing/WHMCS integrations.',
      'contact.c2Btn': 'GitHub Discussions',
      'contact.c3Title': 'Security Advisories',
      'contact.c3Body': 'Found a security vulnerability? Report it privately through our repository security policy.',
      'contact.c3Btn': 'Security Advisories',
      'contact.c4Title': 'Code & Plugin Contributions',
      'contact.c4Body': 'Submit a Pull Request or publish a community plugin manifest following our contribution guide.',
      'contact.c4Btn': 'CONTRIBUTING.md',

      'license.title': 'License (MIT) — Stako Control Panel',
      'license.h1': 'MIT License',
      'license.subtitle':
        'Stako Control Panel is released as free and open-source software under the MIT License.',
    },
  };

  function detectLang() {
    try {
      const saved = window.localStorage.getItem(STORAGE_KEY);
      if (saved === 'id' || saved === 'en') return saved;
    } catch {
      // ignore
    }
    return (navigator.language || '').toLowerCase().startsWith('id') ? 'id' : 'en';
  }

  function applyLang(lang) {
    const t = DICT[lang] || DICT.id;
    document.documentElement.lang = lang;

    const titleKey = document.body.getAttribute('data-page-title');
    if (titleKey && t[titleKey]) {
      document.title = t[titleKey];
    }

    document.querySelectorAll('[data-i18n]').forEach((el) => {
      const key = el.getAttribute('data-i18n');
      if (key && t[key] !== undefined) {
        el.textContent = t[key];
      }
    });

    document.querySelectorAll('[data-i18n-alt]').forEach((el) => {
      const key = el.getAttribute('data-i18n-alt');
      if (key && t[key] !== undefined) {
        el.setAttribute('alt', t[key]);
      }
    });

    document.querySelectorAll('.lang-btn[data-lang]').forEach((btn) => {
      const active = btn.getAttribute('data-lang') === lang;
      btn.classList.toggle('active', active);
      btn.setAttribute('aria-pressed', active ? 'true' : 'false');
    });

    try {
      window.localStorage.setItem(STORAGE_KEY, lang);
    } catch {
      // ignore
    }
  }

  const initial = detectLang();
  applyLang(initial);

  document.querySelectorAll('.lang-btn[data-lang]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const next = btn.getAttribute('data-lang');
      if (next === 'id' || next === 'en') {
        applyLang(next);
      }
    });
  });
})();
