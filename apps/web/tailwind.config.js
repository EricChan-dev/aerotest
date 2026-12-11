/** @type {import('tailwindcss').Config} */
export default {
  darkMode: "class",
  content: ["./index.html", "./src/**/*.{ts,tsx}"],
  theme: {
    extend: {
      fontFamily: {
        sans: [
          "Inter",
          "-apple-system",
          "BlinkMacSystemFont",
          '"PingFang SC"',
          "sans-serif",
        ],
        mono: ['"JetBrains Mono"', "ui-monospace", "monospace"],
      },
      colors: {
        canvas: "var(--bg-canvas)",
        surface: "var(--bg-surface)",
        elevated: "var(--bg-elevated)",
        stage: "var(--bg-stage)",
        chrome: "var(--bg-chrome)",
        subtle: "var(--border-subtle)",
        strong: "var(--border-strong)",
        ink: "var(--action-ink)",
        brand: "var(--brand-primary)",
      },
    },
  },
  plugins: [],
};
