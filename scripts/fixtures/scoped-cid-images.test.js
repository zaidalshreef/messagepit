import assert from "node:assert/strict";
import test from "node:test";
import { contentIDForSource, loadCIDImages } from "../../server/ui-src/composables/cidImages.js";

const gif = Uint8Array.from(Buffer.from("R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==", "base64"));
const prefix = "/api/v1/environments/project-env/messages/message/part/";
const part = (id, partID, size = gif.length) => ({ ContentID: id, PartID: partID, Size: size });

test("CID references decode percent escapes without changing identifier case", () => {
	assert.equal(contentIDForSource(" CiD:Folder%2FLogo%40example.test "), "Folder/Logo@example.test");
	assert.equal(contentIDForSource("cid:invalid%ZZ"), "");
	assert.equal(contentIDForSource("https://example.test/image"), null);
});

test("only unique, referenced, valid raster parts are loaded from the scoped URL", async () => {
	const calls = [];
	const fetcher = async (url, options) => {
		calls.push({ url, options });
		if (url === prefix + "2/preview")
			return new Response("<svg onload='bad()'></svg>", { headers: { "Content-Type": "image/png" } });
		return new Response(gif, { headers: { "Content-Type": "application/octet-stream" } });
	};
	const result = await loadCIDImages(
		["logo@example.test", "logo@example.test", "duplicate", "unknown", "unsafe", "not-image"],
		[
			part("logo@example.test", "1.2"),
			part("duplicate", "3"),
			part("duplicate", "4"),
			part("unsafe", ".."),
			part("not-image", "2"),
			part("unused", "5"),
		],
		prefix,
		new AbortController().signal,
		fetcher,
	);
	assert.equal(result.images.size, 1);
	assert.equal(
		result.images.get("logo@example.test"),
		`data:image/gif;base64,${Buffer.from(gif).toString("base64")}`,
	);
	assert.equal(result.unavailable, 4);
	assert.deepEqual(
		calls.map((call) => call.url),
		[prefix + "1.2/preview", prefix + "2/preview"],
	);
	assert.ok(
		calls.every(
			(call) =>
				call.options.credentials === "same-origin" &&
				call.options.redirect === "error" &&
				call.options.cache === "no-store",
		),
	);
});

test("the same MIME part in both attachment lists loads once", async () => {
	const calls = [];
	const result = await loadCIDImages(
		["logo", "logo"],
		[part("logo", "1.2"), part("logo", "1.2")],
		prefix,
		new AbortController().signal,
		async (url) => {
			calls.push(url);
			return new Response(gif);
		},
	);
	assert.equal(result.images.size, 1);
	assert.equal(result.unavailable, 0);
	assert.deepEqual(calls, [prefix + "1.2/preview"]);
});

test("distinct or inconsistent parts sharing a content ID remain unavailable", async () => {
	const calls = [];
	const result = await loadCIDImages(
		["ambiguous", "size-mismatch", "invalid"],
		[
			part("ambiguous", "1"),
			part("ambiguous", "2"),
			part("ambiguous", "1"),
			part("size-mismatch", "3", gif.length),
			part("size-mismatch", "3", gif.length + 1),
			part("invalid", ""),
			part("invalid", ""),
		],
		prefix,
		new AbortController().signal,
		async (url) => {
			calls.push(url);
			return new Response(gif);
		},
	);
	assert.equal(result.images.size, 0);
	assert.equal(result.unavailable, 3);
	assert.deepEqual(calls, []);
});

test("a denied part and an oversized declared part are not embedded", async () => {
	const calls = [];
	const result = await loadCIDImages(
		["denied", "large"],
		[part("denied", "1"), part("large", "2", 2 * 1024 * 1024 + 1)],
		prefix,
		new AbortController().signal,
		async (url) => {
			calls.push(url);
			return new Response("denied", { status: 403 });
		},
	);
	assert.equal(result.images.size, 0);
	assert.equal(result.unavailable, 2);
	assert.deepEqual(calls, [prefix + "1/preview"]);
});

test("a nonlocal or malformed part prefix is never fetched", async () => {
	for (const bad of ["//example.test/part/", "/\\example.test/part/", "/\t/example.test/part/", "/part/?next="]) {
		let count = 0;
		const result = await loadCIDImages(
			["logo"],
			[part("logo", "1")],
			bad,
			new AbortController().signal,
			async () => {
				count++;
				return new Response(gif);
			},
		);
		assert.equal(count, 0);
		assert.equal(result.unavailable, 1);
	}
});

test("the reader stops an unexpectedly oversized response", async () => {
	let cancelled = false;
	const stream = new ReadableStream({
		start(controller) {
			controller.enqueue(new Uint8Array(2 * 1024 * 1024 + 1));
		},
		cancel() {
			cancelled = true;
		},
	});
	const result = await loadCIDImages(
		["large"],
		[part("large", "1", 1)],
		prefix,
		new AbortController().signal,
		async () => new Response(stream),
	);
	assert.equal(result.images.size, 0);
	assert.equal(result.unavailable, 1);
	assert.equal(cancelled, true);
});

test("the number and combined size of loaded parts are bounded", async () => {
	let count = 0;
	const ids = Array.from({ length: 17 }, (_, i) => `asset-${i}`);
	const result = await loadCIDImages(
		ids,
		ids.map((id, i) => part(id, String(i))),
		prefix,
		new AbortController().signal,
		async () => {
			count++;
			return new Response(gif);
		},
	);
	assert.equal(count, 16);
	assert.equal(result.images.size, 16);
	assert.equal(result.unavailable, 1);

	const image = new Uint8Array(2 * 1024 * 1024);
	image.set(gif.subarray(0, 6));
	count = 0;
	const bytes = await loadCIDImages(
		["a", "b", "c"],
		[part("a", "1", image.length), part("b", "2", image.length), part("c", "3", image.length)],
		prefix,
		new AbortController().signal,
		async () => {
			count++;
			return new Response(image);
		},
	);
	assert.equal(count, 2);
	assert.equal(bytes.images.size, 2);
	assert.equal(bytes.unavailable, 1);
});

test("bytes read before a stream failure count toward the total limit", async () => {
	const chunk = new Uint8Array(2 * 1024 * 1024);
	let calls = 0;
	const result = await loadCIDImages(
		["a", "b", "c"],
		[part("a", "1", chunk.length), part("b", "2", chunk.length), part("c", "3", chunk.length)],
		prefix,
		new AbortController().signal,
		async () => {
			calls++;
			let sent = false;
			return new Response(
				new ReadableStream({
					pull(controller) {
						if (sent) controller.error(new Error("synthetic stream failure"));
						else {
							sent = true;
							controller.enqueue(chunk);
						}
					},
				}),
			);
		},
	);
	assert.equal(calls, 2);
	assert.equal(result.images.size, 0);
	assert.equal(result.unavailable, 3);
});

test("cancelling the preview aborts an in-flight part read", async () => {
	const controller = new AbortController();
	const pending = loadCIDImages(
		["logo"],
		[part("logo", "1")],
		prefix,
		controller.signal,
		(_url, options) =>
			new Promise((_resolve, reject) =>
				options.signal.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")), {
					once: true,
				}),
			),
	);
	controller.abort();
	await assert.rejects(pending, { name: "AbortError" });
});
