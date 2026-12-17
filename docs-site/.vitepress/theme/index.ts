import DefaultTheme from "vitepress/theme";
import type { Theme } from "vitepress";
import "./custom.css";

function initImageLightbox() {
  if (typeof window === "undefined") return;
  const win = window as Window & { __atLightboxReady?: boolean };
  if (win.__atLightboxReady) return;
  win.__atLightboxReady = true;

  let overlay: HTMLDivElement | null = null;
  let prevOverflow = "";

  const closeLightbox = () => {
    if (!overlay) return;
    const current = overlay;
    overlay = null;
    current.classList.remove("is-open");
    document.body.style.overflow = prevOverflow;
    window.setTimeout(() => {
      current.remove();
    }, 180);
  };

  const openLightbox = (img: HTMLImageElement) => {
    if (overlay) closeLightbox();

    const src = img.currentSrc || img.src;
    if (!src) return;

    const el = document.createElement("div");
    el.className = "at-lightbox";
    el.setAttribute("role", "dialog");
    el.setAttribute("aria-modal", "true");
    el.setAttribute("aria-label", img.alt || "Image preview");

    const closeBtn = document.createElement("button");
    closeBtn.type = "button";
    closeBtn.className = "at-lightbox-close";
    closeBtn.setAttribute("aria-label", "Close preview");
    closeBtn.innerHTML =
      '<svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><line x1="18" y1="6" x2="6" y2="18"></line><line x1="6" y1="6" x2="18" y2="18"></line></svg>';

    const figure = document.createElement("figure");
    figure.className = "at-lightbox-figure";

    const fullImg = document.createElement("img");
    fullImg.src = src;
    fullImg.alt = img.alt || "";
    fullImg.className = "at-lightbox-img";

    figure.appendChild(fullImg);

    if (img.alt) {
      const caption = document.createElement("figcaption");
      caption.className = "at-lightbox-caption";
      caption.textContent = img.alt;
      figure.appendChild(caption);
    }

    el.appendChild(closeBtn);
    el.appendChild(figure);

    el.addEventListener("click", (ev) => {
      if (ev.target === el || ev.target === fullImg || closeBtn.contains(ev.target as Node)) {
        closeLightbox();
      }
    });

    prevOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    document.body.appendChild(el);
    overlay = el;

    requestAnimationFrame(() => {
      el.classList.add("is-open");
    });
  };

  document.addEventListener("click", (ev) => {
    const target = ev.target as HTMLElement | null;
    if (!target || target.tagName !== "IMG") return;
    if (target.closest(".at-lightbox")) return;
    if (!target.matches(".at-home img, .vp-doc img")) return;
    const img = target as HTMLImageElement;
    if (img.naturalWidth > 0 && img.naturalWidth <= 160 && img.naturalHeight <= 48) return;
    ev.preventDefault();
    openLightbox(img);
  });

  document.addEventListener("keydown", (ev) => {
    if (ev.key === "Escape" && overlay) {
      closeLightbox();
    }
  });
}

export default {
  extends: DefaultTheme,
  enhanceApp() {
    initImageLightbox();
  },
} satisfies Theme;
