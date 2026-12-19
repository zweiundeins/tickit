// The offline page (FR-160.5) loads the page it stands for again once the
// server answers: when the browser is online again, and every 5 seconds,
// since a server that stops leaves the browser online.
let asking = false
const back = async () => {
	if (asking) return
	asking = true
	try {
		const res = await fetch('/manifest.webmanifest', { method: 'HEAD', cache: 'no-store' })
		if (res.ok) location.reload()
	} catch (e) {
		// still offline
	} finally {
		asking = false
	}
}
addEventListener('online', back)
setInterval(back, 5000)
