(() => {
  const nav = document.querySelector('.doc-nav');
  if (!nav) return;

  const key = 'unsuite.docs.navigation.v1';
  const groups = [...nav.querySelectorAll('details[data-section]')];
  const menu = document.querySelector('.doc-menu');
  const desktop = matchMedia('(min-width: 1024px)');
  let mode = desktop.matches ? 'desktop' : 'compact';
  let saved;
  try { saved = JSON.parse(sessionStorage.getItem(key)); } catch {}

  for (const group of groups) {
    const open = saved?.groups?.[group.dataset.section];
    if (typeof open === 'boolean') group.open = open;
  }
  const current = nav.querySelector('[aria-current="page"]');
  if (current) current.closest('details').open = true;

  function revealCurrent() {
    if (!current || !current.closest('details').open) return;
    const item = current.getBoundingClientRect();
    const rail = nav.getBoundingClientRect();
    const label = nav.querySelector('.doc-nav-label');
    const top = rail.top + (label ? label.getBoundingClientRect().height : 0);
    if (item.top < top) nav.scrollTop += item.top - top;
    else if (item.bottom > rail.bottom) nav.scrollTop += item.bottom - rail.bottom;
  }

  function restoreScroll() {
    const scroll = saved?.scroll?.[mode];
    if (Number.isFinite(scroll) && scroll >= 0) nav.scrollTop = scroll;
    revealCurrent();
  }
  if (menu) menu.open = desktop.matches;
  if (!menu || menu.open) restoreScroll();

  function save() {
    const scroll = {...saved?.scroll};
    if (!menu || menu.open) scroll[mode] = nav.scrollTop;
    saved = {
      scroll,
      groups: Object.fromEntries(groups.map(group => [group.dataset.section, group.open])),
    };
    try { sessionStorage.setItem(key, JSON.stringify(saved)); } catch {}
  }

  nav.addEventListener('click', save, true);
  for (const group of groups) group.addEventListener('toggle', save);
  menu?.addEventListener('toggle', () => { if (menu.open) restoreScroll(); });
  desktop.addEventListener('change', () => {
    save();
    mode = desktop.matches ? 'desktop' : 'compact';
    if (menu) menu.open = desktop.matches;
    if (!menu || menu.open) restoreScroll();
  });
  window.addEventListener('pagehide', save);

  document.addEventListener('DOMContentLoaded', () => {
    const links = [...document.querySelectorAll('.doc-outline a')];
    const headings = links.map(link => document.getElementById(decodeURIComponent(link.hash.slice(1))));
    if (!headings.length || !('IntersectionObserver' in window)) return;
    function highlight() {
      let current = headings[0];
      for (const heading of headings) if (heading.getBoundingClientRect().top <= 120) current = heading;
      links.forEach((link, index) => {
        if (headings[index] === current) link.setAttribute('aria-current', 'location');
        else link.removeAttribute('aria-current');
      });
    }
    const observer = new IntersectionObserver(highlight, {rootMargin: '-120px 0px 0px'});
    headings.forEach(heading => observer.observe(heading));
    highlight();
  });
})();
