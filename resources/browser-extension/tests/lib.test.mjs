import test from "node:test"
import assert from "node:assert/strict"

import {
	bytesToBase64,
	hasPngSignature,
	normalizeTabs,
	originForUrl,
	representativePages,
} from "../lib.js"

test("normalizeTabs keeps only web tabs and supplies a display title", () => {
	const tabs = normalizeTabs([
		{ id: 1, windowId: 2, url: "https://example.com/a", title: "", active: true },
		{ id: 2, windowId: 2, url: "chrome://settings", title: "设置" },
		{ id: 3, windowId: -1, url: "https://example.org", title: "无效窗口" },
	])
	assert.deepEqual(tabs, [
		{
			id: 1,
			windowId: 2,
			title: "https://example.com/a",
			url: "https://example.com/a",
			active: true,
			pinned: false,
		},
	])
})

test("representativePages deduplicates by origin", () => {
	const tabs = [
		{ url: "https://example.com/one" },
		{ url: "https://example.com/two" },
		{ url: "https://other.example/path" },
	]
	assert.deepEqual(
		[...representativePages(tabs)],
		[
			["https://example.com", "https://example.com/one"],
			["https://other.example", "https://other.example/path"],
		],
	)
})

test("originForUrl rejects non-web schemes", () => {
	assert.equal(originForUrl("chrome://extensions"), "")
	assert.equal(originForUrl("https://example.com/a"), "https://example.com")
})

test("bytesToBase64 handles larger arrays", () => {
	const bytes = new Uint8Array(40000)
	for (let index = 0; index < bytes.length; index++) bytes[index] = index % 251
	const encoded = bytesToBase64(bytes)
	assert.equal(Buffer.from(encoded, "base64").length, bytes.length)
})

test("hasPngSignature recognizes PNG data without trusting its MIME type", () => {
	const png = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00])
	assert.equal(hasPngSignature(png), true)
	assert.equal(hasPngSignature(png.subarray(0, 7)), false)
	assert.equal(hasPngSignature(new TextEncoder().encode("not png")), false)
})
