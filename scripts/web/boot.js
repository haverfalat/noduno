async function fetchWebVersion() {
  try {
    const res = await fetch("/web/version.json?t=" + Date.now(), { cache: "no-store" });
    if (!res.ok) return null;
    return await res.json();
  } catch {
    return null;
  }
}

async function startNoduno() {
  const status = document.getElementById("status");
  try {
    const probe = document.createElement("canvas");
    if (!probe.getContext("webgl")) throw new Error("WebGL is unavailable.");

    const initialMeta = await fetchWebVersion();
    const wasmQuery = initialMeta && initialMeta.wasm_sha256 ? "?v=" + encodeURIComponent(initialMeta.wasm_sha256) : "?t=" + Date.now();

    if (initialMeta && initialMeta.wasm_sha256) {
      setInterval(async () => {
        const latest = await fetchWebVersion();
        if (latest && latest.wasm_sha256 && latest.wasm_sha256 !== initialMeta.wasm_sha256) {
          const banner = document.getElementById("updateBanner");
          const btn = document.getElementById("updateReloadBtn");
          if (banner && btn) {
            banner.style.display = "flex";
            btn.onclick = () => window.location.reload();
          }
        }
      }, 60000);
    }

    document.addEventListener("gesturestart", (e) => e.preventDefault(), { passive: false });

    const go = new Go();
    const response = await fetch("/web/noduno.wasm" + wasmQuery, { cache: "no-store" });
    if (!response.ok) throw new Error(`WebAssembly download failed (${response.status}).`);
    const { instance } = await WebAssembly.instantiateStreaming(response, go.importObject);
    const observer = new MutationObserver(() => {
      if (document.querySelector("canvas")) {
        observer.disconnect();
        status.hidden = true;
        window.scrollTo(0, 0);
        window.dispatchEvent(new Event("resize"));
      }
    });
    if (window.visualViewport) {
      const syncVP = () => {
        window.scrollTo(0, 0);
        window.dispatchEvent(new Event("resize"));
      };
      window.visualViewport.addEventListener("resize", syncVP);
      window.visualViewport.addEventListener("scroll", () => window.scrollTo(0, 0));
    }
    observer.observe(document.body, { childList: true, subtree: true });
    try {
      await go.run(instance);
    } finally {
      observer.disconnect();
    }
    throw new Error("The console stopped. Reload this page to reopen it.");
  } catch (error) {
    status.textContent = error.message;
    status.hidden = false;
  }
}
startNoduno();
