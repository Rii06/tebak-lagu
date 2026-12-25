// Robot TTS wrapper around the browser's Web Speech API (window.speechSynthesis).
window.RobotTTS = (() => {
  const synth = "speechSynthesis" in window ? window.speechSynthesis : null;
  let voices = [];
  let status = "idle"; // "idle" | "playing" | "paused"
  let activeVoiceLabel = "";
  let callbacks = {};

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

  function pickVoice(targetLang) {
    if (!voices.length) loadVoices();
    const prefix = targetLang.toLowerCase().slice(0, 2);
    const matching = voices.filter((v) =>
      (v.lang || "").toLowerCase().startsWith(prefix)
    );
    if (matching.length === 0) return null;

    // 1. Prefer known female voices across Chrome/Edge/Windows/macOS/Android
    const female = matching.find(
      (v) => FEMALE_VOICE_RE.test(v.name) && !MALE_VOICE_RE.test(v.name)
    );
    if (female) return female;

    // 2. Otherwise avoid known male voices
    const nonMale = matching.find((v) => !MALE_VOICE_RE.test(v.name));
    if (nonMale) return nonMale;

    // 3. Fallback to first available voice for the language
    return matching[0];
  }

  function isSupported() {
    return Boolean(synth);
  }

  function getState() {
    return status;
  }

  function stop() {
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

    synth.cancel();
    callbacks = { onStart, onPause, onResume, onEnd, onError };

    const targetLang = forceIndo ? "id-ID" : langToBCP47(lang);
    const voice = pickVoice(targetLang);
    activeVoiceLabel = voice ? `${voice.name} (${voice.lang})` : targetLang;

    // Join lines with commas so the robot reads smoothly with tiny flat pauses
    const spokenText = (text || "").replace(/\n+/g, ", ");
    const utter = new SpeechSynthesisUtterance(spokenText);
    utter.lang = voice ? voice.lang : targetLang;
    if (voice) utter.voice = voice;
    utter.rate = Number(rate) || 1.0;
    utter.pitch = Number(pitch) || 1.0;

    utter.onstart = () => {
      status = "playing";
      if (callbacks.onStart) callbacks.onStart(activeVoiceLabel);
    };
    utter.onend = () => {
      status = "idle";
      if (callbacks.onEnd) callbacks.onEnd();
    };
    utter.onerror = (ev) => {
      status = "idle";
      if (ev.error === "canceled" || ev.error === "interrupted") {
        if (callbacks.onEnd) callbacks.onEnd();
        return;
      }
      if (callbacks.onError) callbacks.onError(`Gagal memutar suara (${ev.error || "unknown"})`);
    };

    status = "playing";
    synth.speak(utter);
  }

  return { isSupported, getState, speak, pause, resume, stop };
})();
