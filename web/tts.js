// Robot TTS wrapper around the browser's Web Speech API (window.speechSynthesis).
window.RobotTTS = (() => {
  const synth = "speechSynthesis" in window ? window.speechSynthesis : null;
  let voices = [];
  let status = "idle"; // "idle" | "playing" | "paused"
  let activeVoiceLabel = "";
  let callbacks = {};
  let sessionId = 0;

  function loadVoices() {
    if (!synth) return;
    voices = synth.getVoices() || [];
  }

  if (synth) {
    loadVoices();
    synth.onvoiceschanged = loadVoices;
  }

  function langToBCP47(code) {
    switch ((code || "id").toLowerCase().slice(0, 2)) {
      case "id":
        return "id-ID";
      case "ko":
        return "ko-KR";
      case "ja":
        return "ja-JP";
      case "en":
        return "en-US";
      default:
        return "id-ID";
    }
  }

  const FEMALE_VOICE_RE =
    /\b(female|woman|gadis|damayanti|google bahasa indonesia|google uk english female|google us english|google 한국의|google 日本語|zira|aria|jenny|emma|ava|samantha|victoria|karen|moira|tessa|fiona|serena|hazel|susan|sonia|libby|sunhi|yuna|sora|heami|nanami|haruka|kyoko|o-ren|ayumi|sayaka)\b/i;

  const MALE_VOICE_RE =
    /\b(male|man|ardi|david|mark|guy|george|daniel|alex|fred|ryan|eric|christopher|andrew|brian|injoon|keita|ichiro|otoya|takumi|google uk english male)\b/i;

  // Returns an ordered list of candidate voices (female first, then non-male, then remaining,
  // and finally null for browser-default fallback) so playback can auto-recover on synthesis-failed.
  function rankVoices(targetLang) {
    if (!voices.length) loadVoices();
    const prefix = targetLang.toLowerCase().slice(0, 2);
    const matching = voices.filter((v) =>
      (v.lang || "").toLowerCase().startsWith(prefix)
    );

    const female = [];
    const nonMale = [];
    const rest = [];
    for (const v of matching) {
      if (FEMALE_VOICE_RE.test(v.name) && !MALE_VOICE_RE.test(v.name)) {
        female.push(v);
      } else if (!MALE_VOICE_RE.test(v.name)) {
        nonMale.push(v);
      } else {
        rest.push(v);
      }
    }

    // Within each tier, keep localService voices as easy fallbacks after online/preferred ones
    const ordered = [...female, ...nonMale, ...rest, null];
    const seen = new Set();
    return ordered.filter((v) => {
      const key = v ? `${v.name}|${v.lang}` : "__default__";
      if (seen.has(key)) return false;
      seen.add(key);
      return true;
    });
  }

  // Splits lyrics into short chunks (~2 lines / <=140 chars) to avoid Chrome/Edge
  // cloud TTS synthesis-failed errors on long utterances.
  function splitChunks(text) {
    const lines = (text || "")
      .split(/\r?\n+/)
      .map((l) => l.trim())
      .filter(Boolean);
    if (lines.length === 0) return [];

    const chunks = [];
    let buf = "";
    for (const line of lines) {
      if (!buf) {
        buf = line;
      } else if (buf.length + line.length + 2 <= 140) {
        buf += ", " + line;
      } else {
        chunks.push(buf);
        buf = line;
      }
    }
    if (buf) chunks.push(buf);
    return chunks;
  }

  function isSupported() {
    return Boolean(synth);
  }

  function getState() {
    return status;
  }

  function stop() {
    sessionId++;
    status = "idle";
    activeVoiceLabel = "";
    if (synth) synth.cancel();
  }

  function pause() {
    if (!synth || status !== "playing") return;
    synth.pause();
    status = "paused";
    if (callbacks.onPause) callbacks.onPause(activeVoiceLabel);
  }

  function resume() {
    if (!synth || status !== "paused") return;
    synth.resume();
    status = "playing";
    if (callbacks.onResume) callbacks.onResume(activeVoiceLabel);
  }

  function speak({ text, lang, forceIndo, rate = 1.0, pitch = 1.0, onStart, onPause, onResume, onEnd, onError }) {
    if (!synth) {
      if (onError) onError("Browser ini tidak mendukung Web Speech API.");
      return;
    }

    const chunks = splitChunks(text);
    if (chunks.length === 0) {
      if (onError) onError("Lirik kosong.");
      return;
    }

    const mySession = ++sessionId;
    const wasActive = synth.speaking || synth.pending;
    synth.cancel();
    callbacks = { onStart, onPause, onResume, onEnd, onError };

    const targetLang = forceIndo ? "id-ID" : langToBCP47(lang);
    const candidates = rankVoices(targetLang);
    let voiceIdx = 0;
    let chunkIdx = 0;
    let startedNotified = false;

    const speakChunk = () => {
      if (mySession !== sessionId) return;

      const voice = candidates[voiceIdx];
      activeVoiceLabel = voice ? `${voice.name} (${voice.lang})` : `${targetLang} (default)`;

      const utter = new SpeechSynthesisUtterance(chunks[chunkIdx]);
      utter.lang = voice ? voice.lang : targetLang;
      if (voice) utter.voice = voice;
      utter.rate = Number(rate) || 1.0;
      utter.pitch = Number(pitch) || 1.0;

      utter.onstart = () => {
        if (mySession !== sessionId) return;
        status = "playing";
        if (!startedNotified) {
          startedNotified = true;
          if (callbacks.onStart) callbacks.onStart(activeVoiceLabel);
        }
      };

      utter.onend = () => {
        if (mySession !== sessionId) return;
        chunkIdx++;
        if (chunkIdx < chunks.length) {
          speakChunk();
        } else {
          status = "idle";
          if (callbacks.onEnd) callbacks.onEnd();
        }
      };

      utter.onerror = (ev) => {
        if (mySession !== sessionId) return;
        if (ev.error === "canceled" || ev.error === "interrupted") {
          return;
        }
        // Auto-fallback to next available voice on synthesis-failed / network errors
        if (voiceIdx + 1 < candidates.length) {
          voiceIdx++;
          startedNotified = false;
          synth.cancel();
          setTimeout(speakChunk, 40);
          return;
        }
        status = "idle";
        if (callbacks.onError) callbacks.onError(`Gagal memutar suara (${ev.error || "unknown"})`);
      };

      status = "playing";
      synth.speak(utter);
    };

    // Short delay after cancel() avoids Chrome/Edge same-tick synthesis-failed bug
    if (wasActive) {
      setTimeout(speakChunk, 40);
    } else {
      speakChunk();
    }
  }

  return { isSupported, getState, speak, pause, resume, stop };
})();
