export async function copyTextToHostClipboard(text: string): Promise<boolean> {
  if (
    typeof window !== "undefined" &&
    window.isSecureContext &&
    typeof navigator !== "undefined" &&
    navigator.clipboard &&
    typeof navigator.clipboard.writeText === "function"
  ) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // Fall through to execCommand("copy") fallback
    }
  }

  if (typeof document === "undefined" || !document.body) {
    return false;
  }

  const prevActive =
    document.activeElement instanceof HTMLElement ? document.activeElement : null;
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

export const copyTextToClipboard = copyTextToHostClipboard;
