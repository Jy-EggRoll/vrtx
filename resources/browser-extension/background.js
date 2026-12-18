import {
	PROTOCOL_VERSION,
	bytesToBase64,
	hasPngSignature,
	normalizeTabs,
	representativePages,
} from "./lib.js"

const HOST_NAME = "com.vrtx.tabs"
const SNAPSHOT_DELAY_MS = 150
const ICON_WORKERS = 4

let nativePort = null
let connecting = null
let reconnectTimer = null
let reconnectDelay = 1000
let snapshotTimer = null
let iconWorkers = 0
let iconQueue = []
let queuedIcons = new Set()
let sentIcons = new Set()

const instanceIdPromise = (async () => {
	const stored = await chrome.storage.local.get("instanceId")
	if (typeof stored.instanceId === "string" && stored.instanceId) return stored.instanceId
	const instanceId = crypto.randomUUID()
	await chrome.storage.local.set({ instanceId })
	return instanceId
})()

function scheduleReconnect() {
	if (reconnectTimer) return
	reconnectTimer = setTimeout(() => {
		reconnectTimer = null
		void ensureConnection()
	}, reconnectDelay)
	reconnectDelay = Math.min(reconnectDelay * 2, 30000)
}

function discardConnection(port) {
	if (nativePort === port) {
		nativePort = null
		sentIcons = new Set()
		scheduleReconnect()
	}
	try {
		port.disconnect()
	} catch {
		// 连接可能已由 Chrome 关闭。
	}
}

function ensureConnection() {
	if (nativePort) return Promise.resolve(nativePort)
	if (connecting) return connecting

	connecting = (async () => {
		const port = chrome.runtime.connectNative(HOST_NAME)
		let disconnected = false
		port.onMessage.addListener((message) => {
			void handleHostMessage(message)
		})
		port.onDisconnect.addListener(() => {
			disconnected = true
			const error = chrome.runtime.lastError
			if (error) {
				console.error("VRTX 浏览器桥接不可用:", error.message)
			}
			if (nativePort === port) {
				nativePort = null
				sentIcons = new Set()
				scheduleReconnect()
			}
		})

		const instanceId = await instanceIdPromise
		if (disconnected) throw new Error("Native Messaging Host 已断开")
		port.postMessage({
			type: "hello",
			version: PROTOCOL_VERSION,
			instanceId,
		})
		nativePort = port
		reconnectDelay = 1000
		sentIcons = new Set()
		try {
			await sendSnapshotTo(port)
		} catch (error) {
			discardConnection(port)
			throw error
		}
		return port
	})().catch((error) => {
		console.error("VRTX 无法连接浏览器桥接:", error)
		scheduleReconnect()
		return null
	}).finally(() => {
		connecting = null
	})
	return connecting
}

async function postNative(message) {
	const port = await ensureConnection()
	if (!port) return false
	try {
		port.postMessage(message)
		return true
	} catch {
		discardConnection(port)
		return false
	}
}

async function sendSnapshotTo(port) {
	const tabs = normalizeTabs(await chrome.tabs.query({}))
	if (nativePort !== port) return
	try {
		port.postMessage({ type: "snapshot", tabs })
	} catch (error) {
		discardConnection(port)
		throw error
	}
	queueMissingIcons(tabs)
}

async function sendSnapshot() {
	const port = await ensureConnection()
	if (port) await sendSnapshotTo(port)
}

function scheduleSnapshot() {
	if (snapshotTimer) clearTimeout(snapshotTimer)
	snapshotTimer = setTimeout(() => {
		snapshotTimer = null
		void sendSnapshot()
	}, SNAPSHOT_DELAY_MS)
}

function queueMissingIcons(tabs) {
	for (const [origin, pageUrl] of representativePages(tabs)) {
		if (sentIcons.has(origin) || queuedIcons.has(origin)) continue
		queuedIcons.add(origin)
		iconQueue.push({ origin, pageUrl })
	}
	for (let index = 0; index < ICON_WORKERS && iconWorkers < ICON_WORKERS; index++) {
		void runIconWorker()
	}
}

async function runIconWorker() {
	if (iconWorkers >= ICON_WORKERS) return
	iconWorkers++
	try {
		while (iconQueue.length > 0) {
			const item = iconQueue.shift()
			try {
				await fetchAndSendIcon(item)
			} catch (error) {
				// 图标失败时由 WindowJump 回退到 Chrome 图标，不阻断其他网页。
				console.warn(
					"VRTX 网页图标处理失败:",
					item.origin,
					error instanceof Error ? error.message : String(error),
				)
			} finally {
				queuedIcons.delete(item.origin)
			}
		}
	} finally {
		iconWorkers--
		if (iconQueue.length > 0) void runIconWorker()
	}
}

async function pngBytesFromBlob(blob) {
	const bytes = new Uint8Array(await blob.arrayBuffer())
	if (hasPngSignature(bytes)) return bytes
	if (typeof createImageBitmap !== "function" || typeof OffscreenCanvas !== "function") {
		return null
	}

	const bitmap = await createImageBitmap(blob)
	try {
		const canvas = new OffscreenCanvas(bitmap.width, bitmap.height)
		const context = canvas.getContext("2d")
		if (!context) return null
		context.drawImage(bitmap, 0, 0)
		const pngBlob = await canvas.convertToBlob({ type: "image/png" })
		if (pngBlob.size === 0 || pngBlob.size > 256 * 1024) return null
		const pngBytes = new Uint8Array(await pngBlob.arrayBuffer())
		return hasPngSignature(pngBytes) ? pngBytes : null
	} finally {
		bitmap.close()
	}
}

async function fetchAndSendIcon({ origin, pageUrl }) {
	const iconUrl = new URL(chrome.runtime.getURL("/_favicon/"))
	iconUrl.searchParams.set("pageUrl", pageUrl)
	iconUrl.searchParams.set("size", "32")
	const response = await fetch(iconUrl)
	if (!response.ok) {
		console.warn("VRTX 无法读取网页图标:", origin, response.status)
		return
	}
	const blob = await response.blob()
	if (blob.size === 0 || blob.size > 256 * 1024) {
		console.warn("VRTX 网页图标大小无效:", origin, blob.size)
		return
	}
	const bytes = await pngBytesFromBlob(blob)
	if (!bytes || bytes.length === 0 || bytes.length > 256 * 1024) {
		console.warn("VRTX 网页图标无法转换为 PNG:", origin, blob.type || "未知类型")
		return
	}
	const data = bytesToBase64(bytes)
	const sent = await postNative({ type: "icon", key: origin, data })
	if (sent) {
		sentIcons.add(origin)
	} else {
		console.warn("VRTX 网页图标未发送:", origin)
	}
}

async function handleHostMessage(message) {
	if (message?.type === "error") {
		console.error("VRTX 桥接程序错误:", message.message)
		return
	}
	if (!message || (message.type !== "activate" && message.type !== "close")) return
	const requestId =
		typeof message.requestId === "string" && message.requestId.length <= 64
			? message.requestId
			: ""
	const tabId = message.tabId
	let result = { ok: false, error: "标签页编号无效" }

	if (requestId && Number.isInteger(tabId) && tabId >= 0) {
		try {
			if (message.type === "close") {
				await chrome.tabs.remove(tabId)
			} else {
				const tab = await chrome.tabs.get(tabId)
				const win = await chrome.windows.get(tab.windowId)
				await chrome.tabs.update(tabId, { active: true })
				if (win.state === "minimized") {
					await chrome.windows.update(tab.windowId, { state: "normal" })
				}
				await chrome.windows.update(tab.windowId, { focused: true })
			}
			result = { ok: true }
		} catch (error) {
			result = { ok: false, error: error instanceof Error ? error.message : String(error) }
		}
	}

	if (requestId) {
		const type = message.type === "activate" ? "activateResult" : "tabResult"
		await postNative({ type, requestId, ...result })
	}
}

function start() {
	void ensureConnection()
}

for (const event of [
	chrome.tabs.onCreated,
	chrome.tabs.onUpdated,
	chrome.tabs.onRemoved,
	chrome.tabs.onMoved,
	chrome.tabs.onActivated,
	chrome.tabs.onDetached,
	chrome.tabs.onAttached,
	chrome.tabs.onReplaced,
	chrome.windows.onCreated,
	chrome.windows.onRemoved,
]) {
	event.addListener(scheduleSnapshot)
}

chrome.runtime.onStartup.addListener(start)
chrome.runtime.onInstalled.addListener(start)

start()
