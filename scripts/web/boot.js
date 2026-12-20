async function fetchWebVersion() {
  try {
    const res = await fetch("/web/version.json?t=" + Date.now(), { cache: "no-store" });
    if (!res.ok) return null;
    return await res.json();
  } catch {
    return null;
  }
}

function pinViewportForCanvas() {
  const vv = window.visualViewport;
  const w = vv ? Math.round(vv.width) : window.innerWidth;
  const h = vv ? Math.round(vv.height) : window.innerHeight;
  const top = vv ? Math.round(vv.offsetTop) : 0;
  const left = vv ? Math.round(vv.offsetLeft) : 0;

  // Keep body aligned with the actual visual viewport so Fyne's pointer/touch
  // coordinates match rendered pixels on mobile keyboards and dynamic toolbars.
  document.documentElement.style.width = w + "px";
  document.documentElement.style.height = h + "px";
  document.body.style.width = w + "px";
  document.body.style.height = h + "px";
  document.body.style.top = top + "px";
  document.body.style.left = left + "px";

  const canvas = document.querySelector("canvas");
  if (canvas) {
    canvas.style.top = top + "px";
    canvas.style.left = left + "px";
    canvas.style.width = w + "px";
    canvas.style.height = h + "px";
  }
  if (window.scrollX !== 0 || window.scrollY !== 0) {
    window.scrollTo(0, 0);
  }
  window.dispatchEvent(new Event("resize"));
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

    // Prevent iOS Safari pinch/rubber-band scrolling from offsetting canvas hitboxes.
    document.addEventListener("gesturestart", (e) => e.preventDefault(), { passive: false });
    document.addEventListener("touchmove", (e) => {
      if (e.target && e.target.tagName !== "INPUT" && e.target.tagName !== "TEXTAREA") {
        e.preventDefault();
      }
    }, { passive: false });

    const go = new Go();
    const response = await fetch("/web/noduno.wasm" + wasmQuery, { cache: "no-store" });
    if (!response.ok) throw new Error(`WebAssembly download failed (${response.status}).`);
    const { instance } = await WebAssembly.instantiateStreaming(response, go.importObject);

    let rafPin = 0;
    const schedulePin = () => {
      if (rafPin) return;
      rafPin = requestAnimationFrame(() => {
        rafPin = 0;
        pinViewportForCanvas();
      });
    };

    const observer = new MutationObserver(() => {
      if (document.querySelector("canvas")) {
        observer.disconnect();
        status.hidden = true;
        schedulePin();
      }
    });
    if (window.visualViewport) {
      window.visualViewport.addEventListener("resize", schedulePin);
      window.visualViewport.addEventListener("scroll", schedulePin);
    }
    window.addEventListener("orientationchange", () => setTimeout(schedulePin, 120));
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
