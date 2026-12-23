// The chosen colors, for every page of the extension. Load this in the head, so
// that a page never shows the wrong ones first.
const PALETTES = ['marigold', 'ocean', 'forest', 'berry', 'sunset', 'violet'];

function applyTheme() {
  document.documentElement.style.colorScheme = localStorage.theme ?? '';
  document.documentElement.dataset.palette = localStorage.palette ?? PALETTES[0];
  document.documentElement.dataset.panel = localStorage.panel ?? 'dark';
}

applyTheme();
// Another open page changed them.
window.addEventListener('storage', applyTheme);
