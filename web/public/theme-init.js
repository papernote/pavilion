// Applies the stored appearance before the first paint, as the CSP forbids doing it inline.
;(function () {
  var mode
  try {
    mode = localStorage.getItem('pavilion-theme') || 'system'
    if (localStorage.getItem('pavilion-animations') === 'false') {
      document.documentElement.setAttribute('data-no-animations', '')
    }
  } catch {
    mode = 'system'
  }
  var systemDark = window.matchMedia('(prefers-color-scheme: dark)').matches
  var scheme = mode === 'dark' || (mode !== 'light' && systemDark) ? 'dark' : 'light'
  document.documentElement.setAttribute('data-color-scheme', scheme)
  document.querySelector('meta[name="theme-color"]').setAttribute('content', scheme === 'dark' ? '#0c0c0c' : '#f7f7f7')

  // Without constructed style sheets the CSP blocks all component styles, so the application stays closed.
  if (!('adoptedStyleSheets' in document)) {
    document.documentElement.setAttribute('data-unsupported', '')
    document.addEventListener('DOMContentLoaded', function () {
      document.getElementById('root').textContent =
        'This browser is too old for Pavilion. Update it, or use a current version of Chrome, Edge, Firefox or Safari.'
    })
  }
})()
