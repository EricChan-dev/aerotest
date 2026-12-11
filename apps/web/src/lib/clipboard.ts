/**
 * Cross-context clipboard copy helper.
 * Attempts `navigator.clipboard.writeText` first, and gracefully falls back to an offscreen
 * `<textarea>` + `document.execCommand("copy")` when running over non-HTTPS LAN IPs
 * (e.g. `http://192.168.x.x:8080`) or restricted embedded WebViews.
 */
export async function safeCopyText(text: string): Promise<boolean> {
  if (
    typeof navigator !== "undefined" &&
    navigator.clipboard &&
    typeof navigator.clipboard.writeText === "function"
  ) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // Fall through to offscreen textarea + execCommand("copy") fallback
    }
  }

  if (typeof document === "undefined" || !document.body) {
    return false;
  }

  const prevActive =
    document.activeElement instanceof HTMLElement
      ? document.activeElement
      : null;
  const textarea = document.createElement("textarea");
  textarea.value = text;
  textarea.setAttribute("readonly", "true");
  textarea.style.position = "fixed";
  textarea.style.top = "-9999px";
  textarea.style.left = "-9999px";
  textarea.style.opacity = "0";
  textarea.style.pointerEvents = "none";

  document.body.appendChild(textarea);
  try {
    textarea.focus();
    textarea.select();
    textarea.setSelectionRange(0, text.length);
    if (typeof document.execCommand === "function") {
      return Boolean(document.execCommand("copy"));
    }
    return false;
  } catch {
    return false;
  } finally {
    textarea.remove();
    try {
      prevActive?.focus();
    } catch {
      // Ignore focus restoration errors
    }
  }
}

export const copyTextToHostClipboard = safeCopyText;
export const copyTextToClipboard = safeCopyText;
