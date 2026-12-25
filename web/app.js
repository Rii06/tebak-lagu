(() => {
  const SUBGENRES = {
    Semua: ["Semua"],
    Pop: ["Semua", "Pop Galau", "Pop Ballad", "Pop Viral", "Pop 2000an", "Synth Pop", "K-Pop Gen 3", "K-Pop Gen 4", "J-Pop Modern"],
    Rock: ["Semua", "Pop Rock", "Rock Alternatif", "Classic Rock", "Rock 90an", "Grunge / 90an", "Punk / Emo"],
    "Indie/Folk": ["Semua", "Indie Pop", "Folk Pop", "Bedroom Pop", "Akustik"],
    "R&B/Hip-Hop": ["Semua", "Hipdut", "Contemporary R&B", "Hip-Hop Indonesia", "Hip-Hop 2000an", "Trap / Rap Modern", "Soul"],
    "Ballad/Galau": ["Semua", "Pop Ballad", "Galau Indonesia", "Power Ballad"],
    "Dangdut/Koplo": ["Semua", "Hipdut", "Dangdut Koplo", "Dangdut Klasik", "Dangdut Modern"],
    EDM: ["Semua", "Progressive House", "Future Bass", "Electro Pop"],
    "OST/Anime": ["Semua", "Anime Opening", "Anime Ending", "Film Soundtrack"],
  };

  const PRESETS = {
    deepseek: { baseUrl: "https://api.deepseek.com/v1", model: "deepseek-chat" },
    openrouter: { baseUrl: "https://openrouter.ai/api/v1", model: "deepseek/deepseek-chat" },
    groq: { baseUrl: "https://api.groq.com/openai/v1", model: "llama-3.3-70b-versatile" },
    openai: { baseUrl: "https://api.openai.com/v1", model: "gpt-4o-mini" },
    custom: { baseUrl: "http://localhost:11434/v1", model: "llama3.1" },
  };

  const STORAGE_KEYS = {
    moderator: "tebaklagu_moderator",
    ai: "tebaklagu_ai_config",
  };

  const state = {
    queue: [],
    playedTitles: [],
    currentSong: null,
    lastFilterKey: "",
    source: "",
    hasServerKey: false,
    lyricsVisible: true,
    answerRevealed: false,
    answerBlurred: false,
    moderatorMode: localStorage.getItem(STORAGE_KEYS.moderator) === "true",
    loading: false,
    aiConfig: loadAIConfig(),
  };

  // DOM elements
  const $ = (id) => document.getElementById(id);
  const moderatorToggle = $("moderatorToggle");
  const openSettingsBtn = $("openSettingsBtn");
  const aiStatusDot = $("aiStatusDot");
  const toastEl = $("toast");
  const noticeBanner = $("noticeBanner");
  const noticeText = $("noticeText");
  const closeNoticeBtn = $("closeNoticeBtn");
  const sourceBadge = $("sourceBadge");
  const customPrompt = $("customPrompt");
  const clearPromptBtn = $("clearPromptBtn");
  const presetChips = $("presetChips");
  const regionSelect = $("regionSelect");
  const genreSelect = $("genreSelect");
  const subgenreSelect = $("subgenreSelect");
  const eraSelect = $("eraSelect");
  const difficultySelect = $("difficultySelect");
  const maxPerArtistInput = $("maxPerArtistInput");
  const avoidNonOriginalCheck = $("avoidNonOriginalCheck");
  const searchSongsBtn = $("searchSongsBtn");
  const nextSongBtn = $("nextSongBtn");
  const queueInfo = $("queueInfo");

  const emptyState = $("emptyState");
  const activeStage = $("activeStage");
  const songMetaPill = $("songMetaPill");
  const toggleLyricsBtn = $("toggleLyricsBtn");
  const lyricsText = $("lyricsText");
  const lyricsHiddenOverlay = $("lyricsHiddenOverlay");

  const playPauseBtn = $("playPauseBtn");
  const restartBtn = $("restartBtn");
  const stopBtn = $("stopBtn");
  const forceIndoAccent = $("forceIndoAccent");
  const rateSlider = $("rateSlider");
  const pitchSlider = $("pitchSlider");
  const rateVal = $("rateVal");
  const pitchVal = $("pitchVal");
  const ttsStatus = $("ttsStatus");

  const playerAnswerBar = $("playerAnswerBar");
  const revealAnswerBtn = $("revealAnswerBtn");
  const answerContent = $("answerContent");
  const answerBadge = $("answerBadge");
  const blurAnswerBtn = $("blurAnswerBtn");
  const answerDetails = $("answerDetails");
  const answerTitle = $("answerTitle");
  const answerArtist = $("answerArtist");
  const answerSub = $("answerSub");

  // Settings Modal
  const settingsModal = $("settingsModal");
  const modalBackdrop = $("modalBackdrop");
  const closeSettingsBtn = $("closeSettingsBtn");
  const serverKeyNotice = $("serverKeyNotice");
  const providerPreset = $("providerPreset");
  const aiBaseUrl = $("aiBaseUrl");
  const aiModel = $("aiModel");
  const aiApiKey = $("aiApiKey");
  const aiTestResult = $("aiTestResult");
  const testAIBtn = $("testAIBtn");
  const saveSettingsBtn = $("saveSettingsBtn");
  const clearSettingsBtn = $("clearSettingsBtn");

  function loadAIConfig() {
    try {
      const raw = localStorage.getItem(STORAGE_KEYS.ai);
      if (raw) return JSON.parse(raw);
    } catch (_) {}
    return { baseUrl: "", model: "", apiKey: "" };
  }

  let toastTimer = null;
  function showToast(msg, duration = 4500) {
    if (!msg) return;
    toastEl.textContent = msg;
    toastEl.classList.remove("hidden");
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => toastEl.classList.add("hidden"), duration);
  }

  function showNotice(msg) {
    if (!msg) {
      noticeBanner.classList.add("hidden");
      return;
    }
    noticeText.textContent = "⚠️ " + msg;
    noticeBanner.classList.remove("hidden");
  }

  function updateSubgenres() {
    const list = SUBGENRES[genreSelect.value] || ["Semua"];
    subgenreSelect.innerHTML = "";
    list.forEach((sg) => {
      const opt = document.createElement("option");
      opt.value = sg;
      opt.textContent = sg === "Semua" ? "Semua Subgenre" : sg;
      subgenreSelect.appendChild(opt);
    });
  }

  function updateAIStatusDot() {
    const active = Boolean(state.hasServerKey || (state.aiConfig.apiKey || "").trim());
    aiStatusDot.classList.toggle("active", active);
  }

  function currentFilterPayload() {
    const rawMax = Number(maxPerArtistInput.value);
    const maxPerArtist = Number.isFinite(rawMax) && rawMax > 0 ? Math.floor(rawMax) : 0;
    return {
      region: regionSelect.value,
      genre: genreSelect.value,
      subgenre: subgenreSelect.value,
      era: eraSelect.value,
      difficulty: difficultySelect.value,
      customPrompt: customPrompt.value.trim(),
      maxPerArtist,
      avoidNonOriginal: avoidNonOriginalCheck.checked,
    };
  }

  function filterKeyOf(p) {
    return JSON.stringify(p);
  }

  function invalidateQueueIfFilterChanged() {
    const key = filterKeyOf(currentFilterPayload());
    if (key !== state.lastFilterKey) {
      state.queue = [];
      updateQueueInfo();
    }
  }

  function updateQueueInfo() {
    if (state.queue.length > 0) {
      queueInfo.textContent = `Batch ini: ${state.queue.length} lagu tersisa • otomatis isi ulang saat habis`;
    } else {
      queueInfo.textContent = "";
    }
  }

  function updateSourceBadge() {
    sourceBadge.className = "badge";
    if (state.source === "deezer+ai") {
      sourceBadge.textContent = "Deezer + AI + LRCLIB";
      sourceBadge.classList.add("ai");
    } else if (state.source === "deezer") {
      sourceBadge.textContent = "Deezer + LRCLIB";
      sourceBadge.classList.add("deezer");
    } else if (state.source === "ai") {
      sourceBadge.textContent = "AI + LRCLIB";
      sourceBadge.classList.add("ai");
    } else if (state.source === "fallback") {
      sourceBadge.textContent = "Katalog Lokal";
      sourceBadge.classList.add("fallback");
    } else {
      sourceBadge.textContent = "Siap";
    }
  }

  async function fetchBatch(filterPayload) {
    const body = {
      ...filterPayload,
      excludeTitles: state.playedTitles.slice(-40),
    };
    if (state.aiConfig.apiKey || state.aiConfig.baseUrl || state.aiConfig.model) {
      body.aiConfig = {
        baseUrl: state.aiConfig.baseUrl || "",
        model: state.aiConfig.model || "",
        apiKey: state.aiConfig.apiKey || "",
      };
    }

    const res = await fetch("/api/songs/batch", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
    if (!res.ok) {
      throw new Error(`HTTP ${res.status}`);
    }
    return res.json();
  }

  function setLoadingButtons(loading) {
    searchSongsBtn.disabled = loading;
    nextSongBtn.disabled = loading;
    searchSongsBtn.textContent = loading ? "⏳ Mencari lagu..." : "🔍 Acak / Cari Lagu";
    nextSongBtn.textContent = loading ? "⏳ Memuat..." : "⏭ Lagu Berikutnya";
  }

  async function loadAndShowSong(forceFreshBatch) {
    if (state.loading) return;
    window.RobotTTS.stop();
    setTTSState("idle", "");

    const payload = currentFilterPayload();
    const key = filterKeyOf(payload);
    if (forceFreshBatch || key !== state.lastFilterKey) {
      state.queue = [];
      state.lastFilterKey = key;
    }

    if (state.queue.length === 0) {
      state.loading = true;
      setLoadingButtons(true);
      try {
        const data = await fetchBatch(payload);
        state.source = data.source || "fallback";
        state.queue = Array.isArray(data.songs) ? data.songs : [];
        updateSourceBadge();
        if (data.notice) {
          showNotice(data.notice);
        } else {
          showNotice("");
        }
      } catch (err) {
        showNotice("Gagal memuat lagu dari server: " + err.message);
        return;
      } finally {
        state.loading = false;
        setLoadingButtons(false);
      }
    }

    if (state.queue.length === 0) {
      showNotice("Tidak ada lagu ditemukan untuk filter ini.");
      return;
    }

    const song = state.queue.shift();
    state.currentSong = song;
    state.playedTitles.push(song.title);
    if (state.playedTitles.length > 80) {
      state.playedTitles = state.playedTitles.slice(-60);
    }

    state.answerRevealed = false;
    state.answerBlurred = false;
    renderSong();
    updateQueueInfo();
  }

  function renderSong() {
    const s = state.currentSong;
    if (!s) return;

    emptyState.classList.add("hidden");
    activeStage.classList.remove("hidden");

    const metaParts = [s.region, s.genre, s.subgenre].filter(Boolean);
    songMetaPill.textContent = metaParts.join(" • ") || "Tebak Lagu";

    lyricsText.textContent = s.lyrics;
    renderLyricsVisibility();

    answerTitle.textContent = s.title;
    answerArtist.textContent = s.artist;
    answerSub.textContent = [s.year ? `Tahun ${s.year}` : "", s.genre, s.subgenre]
      .filter(Boolean)
      .join(" • ");

    renderAnswerPanel();
  }

  function renderLyricsVisibility() {
    if (state.lyricsVisible) {
      lyricsText.classList.remove("hidden");
      lyricsHiddenOverlay.classList.add("hidden");
      toggleLyricsBtn.textContent = "🙈 Sembunyikan Lirik";
    } else {
      lyricsText.classList.add("hidden");
      lyricsHiddenOverlay.classList.remove("hidden");
      toggleLyricsBtn.textContent = "👁 Tampilkan Lirik";
    }
  }

  function renderAnswerPanel() {
    if (!state.currentSong) return;

    if (state.moderatorMode) {
      playerAnswerBar.classList.add("hidden");
      answerContent.classList.remove("hidden");
      answerContent.classList.add("moderator-mode");
      answerBadge.textContent = "👑 Mode Moderator — Jawaban Langsung";
      blurAnswerBtn.classList.remove("hidden");
      answerDetails.classList.toggle("blurred", state.answerBlurred);
      blurAnswerBtn.textContent = state.answerBlurred ? "👁 Tampilkan Lagi" : "🙈 Blur Sementara";
    } else {
      answerContent.classList.remove("moderator-mode");
      blurAnswerBtn.classList.add("hidden");
      answerDetails.classList.remove("blurred");
      if (state.answerRevealed) {
        playerAnswerBar.classList.add("hidden");
        answerContent.classList.remove("hidden");
        answerBadge.textContent = "✅ Jawaban";
      } else {
        playerAnswerBar.classList.remove("hidden");
        answerContent.classList.add("hidden");
      }
    }
  }

  function setTTSState(ttsState, label = "") {
    if (ttsState === "playing") {
      playPauseBtn.textContent = "⏸ Jeda";
      stopBtn.disabled = false;
    } else if (ttsState === "paused") {
      playPauseBtn.textContent = "▶ Lanjut";
      stopBtn.disabled = false;
    } else {
      playPauseBtn.textContent = "▶ Putar Suara Robot";
      stopBtn.disabled = true;
    }
    ttsStatus.textContent = label;
  }

  function speakCurrentSong() {
    if (!state.currentSong) return;
    if (!window.RobotTTS.isSupported()) {
      ttsStatus.textContent = "⚠️ Browser tidak mendukung Web Speech API (TTS).";
      return;
    }
    window.RobotTTS.speak({
      text: state.currentSong.lyrics,
      lang: state.currentSong.lang,
      forceIndo: forceIndoAccent.checked,
      rate: rateSlider.value,
      pitch: pitchSlider.value,
      onStart: (voiceInfo) => setTTSState("playing", `🔊 Membacakan dengan: ${voiceInfo}`),
      onPause: (voiceInfo) => setTTSState("paused", `⏸ Dijeda (${voiceInfo})`),
      onResume: (voiceInfo) => setTTSState("playing", `🔊 Melanjutkan: ${voiceInfo}`),
      onEnd: () => setTTSState("idle", ""),
      onError: (err) => setTTSState("idle", `⚠️ ${err}`),
    });
  }

  // Modal helpers
  function openSettings() {
    aiBaseUrl.value = state.aiConfig.baseUrl || "";
    aiModel.value = state.aiConfig.model || "";
    aiApiKey.value = state.aiConfig.apiKey || "";
    aiTestResult.classList.add("hidden");
    serverKeyNotice.classList.toggle("hidden", !state.hasServerKey);
    settingsModal.classList.remove("hidden");
  }

  function closeSettings() {
    settingsModal.classList.add("hidden");
  }

  // Event listeners
  moderatorToggle.checked = state.moderatorMode;
  moderatorToggle.addEventListener("change", () => {
    state.moderatorMode = moderatorToggle.checked;
    state.answerBlurred = false;
    localStorage.setItem(STORAGE_KEYS.moderator, String(state.moderatorMode));
    renderAnswerPanel();
  });

  genreSelect.addEventListener("change", () => {
    updateSubgenres();
    invalidateQueueIfFilterChanged();
  });
  [regionSelect, subgenreSelect, eraSelect, difficultySelect, maxPerArtistInput, avoidNonOriginalCheck].forEach((el) =>
    el.addEventListener("change", invalidateQueueIfFilterChanged)
  );
  maxPerArtistInput.addEventListener("input", invalidateQueueIfFilterChanged);
  customPrompt.addEventListener("input", invalidateQueueIfFilterChanged);

  clearPromptBtn.addEventListener("click", () => {
    customPrompt.value = "";
    invalidateQueueIfFilterChanged();
    customPrompt.focus();
  });

  closeNoticeBtn.addEventListener("click", () => showNotice(""));

  presetChips.addEventListener("click", (e) => {
    const btn = e.target.closest(".chip");
    if (!btn) return;
    customPrompt.value = btn.dataset.prompt || "";
    if (btn.dataset.region) regionSelect.value = btn.dataset.region;
    if (btn.dataset.genre) {
      genreSelect.value = btn.dataset.genre;
      updateSubgenres();
    }
    if (btn.dataset.era) eraSelect.value = btn.dataset.era;
    loadAndShowSong(true);
  });

  searchSongsBtn.addEventListener("click", () => loadAndShowSong(true));
  nextSongBtn.addEventListener("click", () => loadAndShowSong(false));

  toggleLyricsBtn.addEventListener("click", () => {
    state.lyricsVisible = !state.lyricsVisible;
    renderLyricsVisibility();
  });

  playPauseBtn.addEventListener("click", () => {
    const s = window.RobotTTS.getState();
    if (s === "playing") {
      window.RobotTTS.pause();
    } else if (s === "paused") {
      window.RobotTTS.resume();
    } else {
      speakCurrentSong();
    }
  });

  restartBtn.addEventListener("click", speakCurrentSong);

  stopBtn.addEventListener("click", () => {
    window.RobotTTS.stop();
    setTTSState("idle", "");
  });

  rateSlider.addEventListener("input", () => {
    rateVal.textContent = `${Number(rateSlider.value).toFixed(2).replace(/\.00$/, ".0")}x`;
  });
  pitchSlider.addEventListener("input", () => {
    pitchVal.textContent = Number(pitchSlider.value).toFixed(2).replace(/\.00$/, ".0");
  });

  revealAnswerBtn.addEventListener("click", () => {
    state.answerRevealed = true;
    renderAnswerPanel();
  });

  blurAnswerBtn.addEventListener("click", () => {
    state.answerBlurred = !state.answerBlurred;
    renderAnswerPanel();
  });

  openSettingsBtn.addEventListener("click", openSettings);
  closeSettingsBtn.addEventListener("click", closeSettings);
  modalBackdrop.addEventListener("click", closeSettings);

  providerPreset.addEventListener("change", () => {
    const p = PRESETS[providerPreset.value];
    if (p) {
      aiBaseUrl.value = p.baseUrl;
      aiModel.value = p.model;
    }
  });

  testAIBtn.addEventListener("click", async () => {
    testAIBtn.disabled = true;
    testAIBtn.textContent = "⏳ Menguji...";
    aiTestResult.className = "ai-test-result hidden";
    try {
      const res = await fetch("/api/ai/test", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          baseUrl: aiBaseUrl.value.trim(),
          model: aiModel.value.trim(),
          apiKey: aiApiKey.value.trim(),
        }),
      });
      const data = await res.json();
      if (data.ok) {
        aiTestResult.textContent = `✅ Koneksi berhasil! Model aktif: ${data.model}`;
        aiTestResult.className = "ai-test-result ok";
      } else {
        aiTestResult.textContent = `❌ Gagal: ${data.error || "Unknown error"}`;
        aiTestResult.className = "ai-test-result err";
      }
    } catch (err) {
      aiTestResult.textContent = `❌ Error jaringan: ${err.message}`;
      aiTestResult.className = "ai-test-result err";
    } finally {
      testAIBtn.disabled = false;
      testAIBtn.textContent = "🔌 Tes Koneksi";
    }
  });

  saveSettingsBtn.addEventListener("click", () => {
    state.aiConfig = {
      baseUrl: aiBaseUrl.value.trim(),
      model: aiModel.value.trim(),
      apiKey: aiApiKey.value.trim(),
    };
    localStorage.setItem(STORAGE_KEYS.ai, JSON.stringify(state.aiConfig));
    state.queue = [];
    updateAIStatusDot();
    closeSettings();
    showToast("Pengaturan AI disimpan.");
  });

  clearSettingsBtn.addEventListener("click", () => {
    state.aiConfig = { baseUrl: "", model: "", apiKey: "" };
    localStorage.removeItem(STORAGE_KEYS.ai);
    aiBaseUrl.value = "";
    aiModel.value = "";
    aiApiKey.value = "";
    state.queue = [];
    updateAIStatusDot();
    showToast("Pengaturan AI direset.");
  });

  // Init
  updateSubgenres();
  fetch("/api/config")
    .then((r) => r.json())
    .then((cfg) => {
      state.hasServerKey = Boolean(cfg.hasServerKey);
      if (!state.aiConfig.baseUrl && cfg.defaultBaseUrl) {
        aiBaseUrl.placeholder = cfg.defaultBaseUrl;
      }
      if (!state.aiConfig.model && cfg.defaultModel) {
        aiModel.placeholder = cfg.defaultModel;
      }
      updateAIStatusDot();
    })
    .catch(() => updateAIStatusDot());
})();
