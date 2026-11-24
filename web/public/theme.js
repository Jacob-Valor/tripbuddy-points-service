// Applies the saved colour theme before the first paint (src/lib/theme.ts keeps it in sync).
// A file, not an inline script: the dashboard's CSP is script-src 'self'.
try {
  const theme = localStorage.getItem("theme");
  if (theme === "light" || theme === "dark") document.documentElement.dataset.theme = theme;
} catch {
  // Storage blocked: follow the system theme.
}
