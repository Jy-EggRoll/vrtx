export const PROTOCOL_VERSION = 1

export function isWebTab(tab) {
	if (!tab || !Number.isInteger(tab.id) || tab.id < 0) return false
	if (!Number.isInteger(tab.windowId) || tab.windowId < 0) return false
	if (typeof tab.url !== "string") return false
	try {
		const url = new URL(tab.url)
		return url.protocol === "http:" || url.protocol === "https:"
	} catch {
		return false
	}
}

export function normalizeTabs(rawTabs) {
	return rawTabs.filter(isWebTab).map((tab) => ({
		id: tab.id,
		windowId: tab.windowId,
		title: (tab.title || tab.url).trim() || tab.url,
		url: tab.url,
		active: Boolean(tab.active),
		pinned: Boolean(tab.pinned),
	}))
}

export function originForUrl(value) {
	try {
		const url = new URL(value)
		if (url.protocol !== "http:" && url.protocol !== "https:") return ""
		return url.origin
	} catch {
		return ""
	}
}

export function representativePages(tabs) {
	const pages = new Map()
	for (const tab of tabs) {
		const origin = originForUrl(tab.url)
		if (origin && !pages.has(origin)) pages.set(origin, tab.url)
	}
	return pages
}

export function bytesToBase64(value) {
	const bytes = value instanceof Uint8Array ? value : new Uint8Array(value)
	const chunks = []
	for (let offset = 0; offset < bytes.length; offset += 0x8000) {
		chunks.push(String.fromCharCode(...bytes.subarray(offset, offset + 0x8000)))
	}
	return btoa(chunks.join(""))
}

export function hasPngSignature(value) {
	const bytes = value instanceof Uint8Array ? value : new Uint8Array(value)
	if (bytes.length < 8) return false
	return (
		bytes[0] === 0x89 &&
		bytes[1] === 0x50 &&
		bytes[2] === 0x4e &&
		bytes[3] === 0x47 &&
		bytes[4] === 0x0d &&
		bytes[5] === 0x0a &&
		bytes[6] === 0x1a &&
		bytes[7] === 0x0a
	)
}
