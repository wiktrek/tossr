// Applies the saved theme before first paint. Mode: "system" | "light" | "dark".
(function () {
  var KEY = 'tossr-theme';
  var mq = window.matchMedia('(prefers-color-scheme: dark)');
  function mode() {
    try { return localStorage.getItem(KEY) || 'system'; } catch (e) { return 'system'; }
  }
  function apply() {
    var m = mode();
    document.documentElement.dataset.theme = m === 'system' ? (mq.matches ? 'dark' : 'light') : m;
  }
  apply();
  mq.addEventListener('change', apply);
  window.tossrTheme = {
    get: mode,
    set: function (m) {
      try { localStorage.setItem(KEY, m); } catch (e) { /* private mode */ }
      apply();
    },
  };
})();
