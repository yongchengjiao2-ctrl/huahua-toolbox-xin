(() => {
  const section = document.getElementById('sectionEpisode');
  const main = document.querySelector('main');
  const sync = () => {
    const compact = section.style.display !== 'none' && !main.classList.contains('panel-collapsed');
    document.body.classList.toggle('episode-compact', compact);
    if (compact) window.scrollTo(0, 0);
  };
  new MutationObserver(sync).observe(section, { attributes: true, attributeFilter: ['style'] });
  new MutationObserver(sync).observe(main, { attributes: true, attributeFilter: ['class'] });
  sync();
})();
