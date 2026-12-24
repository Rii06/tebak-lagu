// Robot TTS wrapper around the browser's Web Speech API (window.speechSynthesis).
window.RobotTTS = (() => {
  const synth = "speechSynthesis" in window ? window.speechSynthesis : null;
  let voices = [];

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

  function pickVoice(targetLang) {
    if (!voices.length) loadVoices();
    const prefix = targetLang.toLowerCase().slice(0, 2);

    // Prefer Google / Microsoft flat TTS voices when available
    const matching = voices.filter((v) =>
      (v.lang || "").toLowerCase().startsWith(prefix)
    );
    if (matching.length > 0) {
      const preferred = matching.find((v) =>
        /google|microsoft|damayanti|gadiz/i.test(v.name)
      );
      return preferred || matching[0];
    }
    return null;
  }

  function isSupported() {
    return Boolean(synth);
  }

  function stop() {
    if (synth) synth.cancel();
  }

  function speak({ text, lang, forceIndo, rate = 1.0, pitch = 1.0, onStart, onEnd, onError }) {
    if (!synth) {
      if (onError) onError("Browser ini tidak mendukung Web Speech API.");
      return;
    }

    synth.cancel();

    const targetLang = forceIndo ? "id-ID" : langToBCP47(lang);
    const voice = pickVoice(targetLang);

    // Join lines with commas so the robot reads smoothly with tiny flat pauses
    const spokenText = (text || "").replace(/\n+/g, ", ");
    const utter = new SpeechSynthesisUtterance(spokenText);
    utter.lang = voice ? voice.lang : targetLang;
    if (voice) utter.voice = voice;
    utter.rate = Number(rate) || 1.0;
    utter.pitch = Number(pitch) || 1.0;

    utter.onstart = () => {
      if (onStart) {
        onStart(voice ? `${voice.name} (${voice.lang})` : targetLang);
      }
    };
    utter.onend = () => {
      if (onEnd) onEnd();
    };
    utter.onerror = (ev) => {
      if (ev.error === "canceled" || ev.error === "interrupted") {
        if (onEnd) onEnd();
        return;
      }
      if (onError) onError(`Gagal memutar suara (${ev.error || "unknown"})`);
    };

    synth.speak(utter);
  }

  return { isSupported, speak, stop };
})();
