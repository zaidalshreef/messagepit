// A valid UTF-8 string can still contain binary control characters.
export function canDisplayWebhookText(value, isUTF8) {
	if (isUTF8 === false) return false;
	for (const character of typeof value === "string" ? value : "") {
		const code = character.codePointAt(0);
		if ((code < 0x20 && code !== 0x09 && code !== 0x0a && code !== 0x0d) || (code >= 0x7f && code <= 0x9f)) {
			return false;
		}
	}
	return true;
}
