// The installed app (FR-160): registers the service worker where the
// browser has one (a secure context only), and in the app's own window
// opens links to other sites in the browser instead.
if ('serviceWorker' in navigator) {
	addEventListener('load', () => navigator.serviceWorker.register('/sw.js', { scope: '/', updateViaCache: 'none' }).catch(() => {}))
}

document.addEventListener('click', (e) => {
	if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
	if (matchMedia('(display-mode: browser)').matches) return
	const a = e.composedPath().find((n) => n instanceof HTMLAnchorElement && n.href)
	if (!a || (a.target && a.target !== '_self')) return
	const url = new URL(a.href, location.href)
	if (url.origin === location.origin || !/^https?:$/.test(url.protocol)) return
	e.preventDefault()
	window.open(url.href, '_blank', 'noopener')
})
