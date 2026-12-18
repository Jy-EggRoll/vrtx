import test from "node:test"
import assert from "node:assert/strict"
import { createHash } from "node:crypto"
import { readFileSync } from "node:fs"
import { PROTOCOL_VERSION } from "../lib.js"

const manifest = JSON.parse(
	readFileSync(new URL("../manifest.json", import.meta.url), "utf8"),
)

test("manifest has the stable extension ID allowed by the native host", () => {
	const digest = createHash("sha256")
		.update(Buffer.from(manifest.key, "base64"))
		.digest("hex")
		.slice(0, 32)
	const id = [...digest]
		.map((character) => "abcdefghijklmnop"[Number.parseInt(character, 16)])
		.join("")
	assert.equal(id, "jglipgbkeebjnhbngdckjffmfmcpaggd")
})

test("manifest keeps browser access limited to Chrome tab metadata", () => {
	assert.equal(manifest.manifest_version, 3)
	assert.deepEqual(new Set(manifest.permissions), new Set(["tabs", "favicon", "nativeMessaging", "storage"]))
	assert.equal(manifest.host_permissions, undefined)
	assert.equal(manifest.content_scripts, undefined)
	assert.equal(manifest.action, undefined)
})

test("extension and bridge protocol versions match", () => {
	const source = readFileSync(
		new URL("../../../cmd/vrtx-bridge/protocol.go", import.meta.url),
		"utf8",
	)
	const match = source.match(/protocolVersion\s*=\s*(\d+)/)
	assert.ok(match)
	assert.equal(PROTOCOL_VERSION, Number(match[1]))
})
