const maxImageBytes = 2 * 1024 * 1024;
const maxTotalBytes = 5 * 1024 * 1024;
const maxImages = 16;

// Null means a non-CID URL; an empty string means an invalid CID reference.
export function contentIDForSource(source) {
	const value = (source || "").trim();
	if (!/^cid:/i.test(value)) return null;
	try {
		return decodeURIComponent(value.slice(4));
	} catch {
		return "";
	}
}

function rasterType(bytes) {
	const starts = (...signature) => signature.every((byte, index) => bytes[index] === byte);
	if (starts(0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a)) return "image/png";
	if (starts(0xff, 0xd8, 0xff)) return "image/jpeg";
	if (starts(0x47, 0x49, 0x46, 0x38, 0x37, 0x61) || starts(0x47, 0x49, 0x46, 0x38, 0x39, 0x61)) {
		return "image/gif";
	}
	if (starts(0x42, 0x4d)) return "image/bmp";
	if (
		bytes.length >= 12 &&
		starts(0x52, 0x49, 0x46, 0x46) &&
		bytes[8] === 0x57 &&
		bytes[9] === 0x45 &&
		bytes[10] === 0x42 &&
		bytes[11] === 0x50
	)
		return "image/webp";
	return "";
}

async function readLimited(response, limit) {
	if (!response.body) return { bytes: null, consumed: 0 };
	const length = response.headers.get("Content-Length");
	if (!response.ok || (length !== null && /^\d+$/.test(length) && Number(length) > limit)) {
		await response.body.cancel();
		return { bytes: null, consumed: 0 };
	}
	const reader = response.body.getReader();
	const chunks = [];
	let size = 0;
	try {
		while (true) {
			const { value, done } = await reader.read();
			if (done) break;
			size += value.byteLength;
			if (size > limit) {
				await reader.cancel();
				return { bytes: null, consumed: limit };
			}
			chunks.push(value);
		}
	} catch {
		return { bytes: null, consumed: Math.min(size, limit) };
	} finally {
		reader.releaseLock();
	}
	const bytes = new Uint8Array(size);
	let offset = 0;
	for (const chunk of chunks) {
		bytes.set(chunk, offset);
		offset += chunk.byteLength;
	}
	return { bytes, consumed: size };
}

function dataURL(bytes, type) {
	let binary = "";
	for (let start = 0; start < bytes.length; start += 8192) {
		binary += String.fromCharCode(...bytes.subarray(start, start + 8192));
	}
	return `data:${type};base64,${btoa(binary)}`;
}

function validPartID(value) {
	return typeof value === "string" && /^\d+(?:\.\d+)*$/.test(value);
}

// Only existing scoped part URLs are fetched; distinct parts with the same ID are ambiguous.
export async function loadCIDImages(references, parts, partPrefix, signal, fetcher = fetch) {
	const safePrefix =
		typeof partPrefix === "string" &&
		/^\/(?!\/)[^?#\\]*\/$/.test(partPrefix) &&
		[...partPrefix].every((character) => character.charCodeAt(0) > 32 && character.charCodeAt(0) !== 127);
	const candidates = new Map();
	for (const part of parts) {
		if (typeof part.ContentID !== "string" || !part.ContentID) continue;
		if (!candidates.has(part.ContentID)) {
			candidates.set(part.ContentID, part);
			continue;
		}
		const previous = candidates.get(part.ContentID);
		if (!previous || !validPartID(part.PartID) || previous.PartID !== part.PartID || previous.Size !== part.Size) {
			candidates.set(part.ContentID, null);
		}
	}
	const images = new Map();
	let unavailable = 0;
	let attempts = 0;
	let remaining = maxTotalBytes;
	for (const id of new Set(references)) {
		if (signal.aborted) throw new DOMException("Aborted", "AbortError");
		const part = candidates.get(id);
		if (
			!part ||
			!validPartID(part.PartID) ||
			!safePrefix ||
			!Number.isSafeInteger(part.Size) ||
			part.Size <= 0 ||
			part.Size > maxImageBytes ||
			part.Size > remaining ||
			attempts >= maxImages
		) {
			unavailable++;
			continue;
		}
		attempts++;
		try {
			const response = await fetcher(partPrefix + encodeURIComponent(part.PartID) + "/preview", {
				credentials: "same-origin",
				redirect: "error",
				cache: "no-store",
				signal,
			});
			const result = await readLimited(response, Math.min(maxImageBytes, remaining));
			remaining -= result.consumed;
			if (signal.aborted) throw new DOMException("Aborted", "AbortError");
			const type = result.bytes && rasterType(result.bytes);
			if (type) images.set(id, dataURL(result.bytes, type));
			else unavailable++;
		} catch {
			if (signal.aborted) throw new DOMException("Aborted", "AbortError");
			unavailable++;
		}
	}
	if (signal.aborted) throw new DOMException("Aborted", "AbortError");
	return { images, unavailable };
}
