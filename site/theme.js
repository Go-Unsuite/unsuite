(() => {
  const key = 'unsuite.appearance.v1';
  const root = document.documentElement;
  const system = matchMedia('(prefers-color-scheme: dark)');
  let mode = 'system';
  let safe = false;
  let select;
  let checkbox;

  function read() {
    try {
      const saved = JSON.parse(localStorage.getItem(key));
      mode = ['light', 'dark'].includes(saved?.mode) ? saved.mode : 'system';
      safe = saved?.safe === true;
    } catch {}
  }
  function apply() {
    root.dataset.theme = mode === 'system' ? (system.matches ? 'dark' : 'light') : mode;
    root.dataset.colorSafe = String(safe);
    document.querySelector('meta[name="theme-color"]')?.setAttribute('content', root.dataset.theme === 'dark' ? '#181b19' : '#f6f3eb');
    if (select) select.value = mode;
    if (checkbox) checkbox.checked = safe;
  }
  read();
  apply();
  system.addEventListener('change', apply);
  window.addEventListener('storage', event => {
    if (event.key !== key && event.key !== null) return;
    mode = 'system';
    safe = false;
    read();
    apply();
  });
  document.addEventListener('DOMContentLoaded', () => {
    select = document.getElementById('theme-mode');
    checkbox = document.getElementById('color-safe');
    const menu = document.querySelector('.appearance');
    if (!select || !checkbox || !menu) return;
    apply();
    menu.hidden = false;
    function save() {
      mode = select.value;
      safe = checkbox.checked;
      try { localStorage.setItem(key, JSON.stringify({mode, safe})); } catch {}
      apply();
    }
    select.addEventListener('change', save);
    checkbox.addEventListener('change', save);
    document.addEventListener('keydown', event => {
      if (event.key === 'Escape' && menu.open) {
        menu.open = false;
        menu.querySelector('summary').focus();
      }
    });
    document.addEventListener('click', event => {
      if (!menu.contains(event.target)) menu.open = false;
    });
  });
})();
