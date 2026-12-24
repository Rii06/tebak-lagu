# Desain Proyek: Tebak Lagu Suara Robot (Go + Hybrid AI & LRCLIB)

**Tanggal:** 2026-12-24  
**Stack:** Go (pure standard library, zero external dependencies) + Vanilla HTML/CSS/JS (embedded via `embed.FS`) + Docker  

---

## 1. Ringkasan & Tujuan

Aplikasi web game pesta **"Tebak Lagu Suara Robot"** di mana pemain memilih kategori lagu (melalui filter Genre/Subgenre/Era atau prompt bebas ke AI), lalu aplikasi membacakan potongan lirik dengan suara robot datar ala Google Translate menggunakan Web Speech API. Pemain menebak secara bebas bersama teman, sementara host dapat mengaktifkan **Mode Moderator** agar jawaban langsung terlihat untuk koreksi.

### Prinsip Desain
- **Zero-dependency Go backend**: Memanfaatkan standard library Go (`net/http`, `encoding/json`, `embed`, `sync`, `time`) sehingga kompilasi cepat, image Docker kecil (~12 MB), dan pemakaian RAM sangat rendah (~10–15 MB) di VPS.
- **Hemat token & lirik akurat**: AI hanya diminta membuat batch 12–15 judul + artis dalam 1 request (~400–500 token), lalu Go mengambil lirik aslinya secara paralel dari **LRCLIB API** (gratis, tanpa API key).
- **Selalu bisa dimainkan**: Jika API key AI belum diatur atau terjadi error jaringan, aplikasi otomatis fallback ke database lokal terkurasi (~40 lagu lintas wilayah/genre).

---

## 2. Fitur Utama

### 2.1 Pemilihan Lagu (Dual Input)
1. **Filter Terstruktur**:
   - **Wilayah / Bahasa**: Semua, Indonesia, Barat/Inggris, K-Pop, J-Pop/Anime
   - **Genre**: Semua, Pop, Rock, Indie/Folk, R&B/Hip-Hop, Dangdut/Koplo, Ballad/Galau, EDM, OST/Anime
   - **Subgenre**: Dinamis mengikuti genre (contoh Pop: *Pop 2000an*, *Pop Galau*, *Pop Viral/TikTok*, *City Pop*, *Teen Pop*; Rock: *Pop Rock*, *Rock Alternatif*, *Punk/Emo*, *Classic Rock*, dll.)
   - **Era / Rentang Tahun**: Semua Era, **3 Tahun Terakhir**, 2020-an, 2010-an, 2000-an, 90-an, Klasik (<1990)
   - **Tingkat Kesulitan**: Hits Populer, Campuran, Agak Susah / Deep Cut
2. **Prompt Bebas AI + Preset Cepat**:
   - Input teks bebas untuk permintaan natural, misal: *"Lagu pop Indonesia 3 tahun terakhir"*, *"Band galau Indonesia 2000an"*, *"OST anime shounen legendaris"*.
   - Jika prompt bebas diisi, AI memprioritaskan prompt tersebut sebagai tema utama.
   - Tersedia 5–6 tombol **Preset Cepat** (chips) agar bisa langsung main 1 klik.

### 2.2 Pengacakan Anti-Klise & Anti-Repeat
- AI diminta menghasilkan **12–15 lagu dengan artis berbeda-beda** (`temperature: 0.95`), menyertakan daftar judul yang sudah dimainkan di sesi ini (`excludeTitles`) agar tidak terulang.
- Backend melakukan **shuffle** terhadap hasil batch yang berhasil mendapatkan lirik dari LRCLIB.
- Frontend menyimpan antrean batch di memori sesi; saat antrean tersisa ≤ 2 lagu atau filter berubah, frontend mengambil batch baru.

### 2.3 Pemutar Suara Robot (Google Translate Style)
- Menggunakan **Web Speech API (`window.speechSynthesis`)** bawaan browser.
- Otomatis memilih voice sesuai bahasa lagu (`id-ID`, `en-US`, `ko-KR`, `ja-JP`).
- **Toggle "Paksa Aksen Indo (Google Translate)"**: Membacakan lirik bahasa Inggris/Korea/Jepang menggunakan suara robot Indonesia (`id-ID`) untuk efek lucu dan tantangan ekstra.
- Kontrol: **Putar / Berhenti**, **Ulangi**, slider **Kecepatan** (`0.7x`–`1.5x`, default `1.0x`), slider **Pitch** (`0.6`–`1.4`, default `1.0` datar).

### 2.4 Tampilan Lirik & Mode Permainan
- **Lirik**: Default **tampil penuh** (potongan 3–4 baris) saat lagu diacak, dengan tombol toggle **Sembunyikan / Tampilkan Lirik**.
- **Mode Pemain (Default)**: Panel jawaban tertutup di balik tombol **"Lihat Jawaban"**. Saat dibuka menampilkan Judul, Artis, Tahun, dan Genre/Subgenre.
- **Mode Moderator (Toggle di Header)**:
  - Disimpan di `localStorage`.
  - Menampilkan badge *"Mode Moderator"* di header.
  - Jawaban **langsung terlihat** di kartu jawaban segera setelah lagu diacak agar moderator bisa mengoreksi peserta secara langsung.
  - Dilengkapi tombol **"Blur Jawaban"** untuk menyamarkan jawaban sementara jika layar sempat terlihat peserta.

### 2.5 Pengaturan AI (BYOK + Server Env)
- Mendukung semua API **OpenAI-Compatible** (`/v1/chat/completions`), dengan preset dropdown:
  - **DeepSeek** (`https://api.deepseek.com/v1`)
  - **OpenRouter** (`https://openrouter.ai/api/v1`)
  - **Groq** (`https://api.groq.com/openai/v1`)
  - **OpenAI** (`https://api.openai.com/v1`)
  - **Custom** (termasuk `http://localhost` untuk Ollama/vLLM)
- API Key dapat diatur melalui **environment variable server** (`.env` / Docker env: `AI_API_KEY`, `AI_BASE_URL`, `AI_MODEL`) **atau** diisi langsung lewat modal **Pengaturan AI** di browser (disimpan di `localStorage`, tidak pernah disimpan di server).
- API key dari env server **tidak pernah** dikirim ke browser.

---

## 3. Arsitektur & Struktur File

```text
tebak-lagu/
├── main.go                       # Entry point HTTP server, env loader, embed static files
├── go.mod                        # Module definition (0 external dependencies)
├── Dockerfile                    # Multi-stage build (golang:1.23-alpine -> alpine:3.20)
├── .env.example                  # Contoh konfigurasi env (PORT, AI_BASE_URL, AI_API_KEY, AI_MODEL)
├── internal/
│   ├── ai/
│   │   ├── client.go             # OpenAI-compatible batch song generator + JSON parser
│   │   └── client_test.go        # Unit tests parsing, deduplikasi, validasi URL
│   ├── lyrics/
│   │   ├── lrclib.go             # Client LRCLIB API + concurrent fetcher + excerpt picker
│   │   └── lrclib_test.go        # Unit tests pemotong lirik 3-4 baris & pembersih tag
│   ├── fallback/
│   │   ├── songs.go              # Loader & filter database lokal terkurasi
│   │   ├── songs.json            # ~40 lagu populer (Indo, Barat, K-Pop, J-Pop/Anime)
│   │   └── songs_test.go         # Integritas katalog & test filter/shuffle
│   └── server/
│       ├── handler.go            # HTTP handlers (/api/health, /api/config, /api/songs/batch)
│       └── handler_test.go       # httptest untuk semua endpoint API
└── web/
    ├── index.html                # Struktur UI utama + modal Pengaturan AI
    ├── styles.css                # Dark mode responsif (HP moderator & layar laptop/TV)
    ├── tts.js                    # Modul Web Speech API (voice selector, aksen Indo, controls)
    └── app.js                    # State game, batch queue, filter/prompt, Mode Moderator
```

---

## 4. Kontrak API

### `GET /api/health`
Response `200 OK`:
```json
{ "status": "ok" }
```

### `GET /api/config`
Memberi tahu frontend apakah server sudah memiliki API key default (tanpa membocorkan key-nya).
Response `200 OK`:
```json
{
  "hasServerKey": true,
  "defaultBaseUrl": "https://api.deepseek.com/v1",
  "defaultModel": "deepseek-chat"
}
```

### `POST /api/songs/batch`
Request body:
```json
{
  "region": "Indonesia",
  "genre": "Pop",
  "subgenre": "Pop Galau",
  "era": "3 Tahun Terakhir",
  "difficulty": "Campuran",
  "customPrompt": "lagu pop indonesia 3 tahun terakhir",
  "excludeTitles": ["Sial", "Komang"],
  "aiConfig": {
    "baseUrl": "https://api.deepseek.com/v1",
    "model": "deepseek-chat",
    "apiKey": ""
  }
}
```

Alur di server:
1. Tentukan kredensial AI (pakai `aiConfig.apiKey` dari request jika diisi, jika kosong pakai `AI_API_KEY` dari env server).
2. Jika ada API key:
   - Panggil endpoint OpenAI-compatible (`/chat/completions`) dengan timeout 25 detik untuk meminta 14 lagu (judul, artis, tahun, bahasa `id`/`en`/`ko`/`ja`, genre, subgenre).
   - Validasi dan bersihkan respons JSON (tahan terhadap markdown code fence ` ```json `), buang lagu yang ada di `excludeTitles` atau artis duplikat.
   - Jalankan **goroutine worker pool (maks 5 paralel)** untuk mengambil lirik asli tiap lagu dari **LRCLIB** (`/api/get` lalu fallback `/api/search`, timeout 6 detik per lagu).
   - Ekstrak potongan 3–4 baris lirik yang bersih (lewati baris kosong, tag `[Chorus]`/`[Verse]`, dan baris pengisi terlalu pendek; prioritaskan bagian tengah/chorus).
   - Ambil hanya lagu yang berhasil mendapat lirik valid, lalu **shuffle** urutannya.
3. Jika tidak ada API key, AI gagal, atau hasil lirik valid = 0:
   - Otomatis fallback ke database lokal terkurasi (`internal/fallback/songs.json`) yang difilter sesuai kriteria, dan sertakan pesan `notice` informatif agar user tahu alasan fallback.

Response `200 OK`:
```json
{
  "source": "ai",
  "notice": "",
  "songs": [
    {
      "title": "Komang",
      "artist": "Raim Laode",
      "year": 2022,
      "region": "Indonesia",
      "genre": "Pop",
      "subgenre": "Pop Ballad",
      "lang": "id",
      "lyrics": "Sebab kau terlalu indah dari sekedar kata\nDunia berhenti sejenak menikmati indahmu\nDan apabila tak bersamamu\nKu pastikan ku jalani dunia tak seindah kemarin"
    }
  ]
}
```

---

## 5. Keamanan & Penanganan Error

- **Validasi Base URL**: Hanya mengizinkan skema `https://` (atau `http://localhost` / `http://127.0.0.1` untuk LLM lokal) guna mencegah penyalahgunaan proxy.
- **Batas Request Body**: Maksimal 64 KB per request agar aman dari payload berlebih.
- **Timeout Ketat**: Outbound AI request 25s, LRCLIB request 6s, HTTP server `ReadHeaderTimeout: 5s`, `WriteTimeout: 35s`.
- **Fallback Graceful**: Kegagalan AI (rate limit, key salah, timeout) atau LRCLIB tidak membuat game berhenti — UI menampilkan toast ringan dan otomatis menyediakan lagu dari katalog lokal.
- **TTS Compatibility**: Jika `window.speechSynthesis` tidak tersedia di browser tertentu, tombol putar menampilkan pesan jelas namun lirik & fitur tebak lagu tetap berfungsi penuh.

---

## 6. Strategi Verifikasi & Deployment

1. **Unit & Handler Tests (`go test ./...`)**:
   - Parsing JSON AI (raw JSON, fenced JSON, invalid JSON, deduplikasi `excludeTitles`).
   - Ekstraktor potongan lirik LRCLIB (skip header `[Chorus]`, baris kosong, pemilihan 3–4 baris).
   - Integritas katalog lokal (`songs.json` tidak kosong, field wajib terisi, filter berjalan).
   - Test HTTP endpoint (`/api/health`, `/api/config`, `/api/songs/batch` mode fallback).
2. **Docker Build & Smoke Test**:
   - Build image Docker multi-stage (`golang:1.23-alpine` → `alpine:3.20`) dan uji jalankan container lokal/VPS dengan `GET /api/health` & `POST /api/songs/batch`.
3. **Deployment ke VPS**:
   - Opsional di tahap akhir: deploy container ke VPS (`72.60.77.136`) dan siapkan konfigurasi reverse proxy Nginx jika user menginginkan.
