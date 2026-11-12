import assert from "node:assert/strict";
import test from "node:test";
import { canDisplayWebhookText } from "../../server/ui-src/composables/webhookText.js";

test("webhook previews preserve ordinary Unicode and whitespace", () => {
	assert.equal(canDisplayWebhookText("مرحبا\tline\r\nnext", true), true);
	assert.equal(canDisplayWebhookText("legitimate � character", true), true);
	assert.equal(canDisplayWebhookText("", true), true);
});

test("webhook previews reject invalid UTF-8 and non-text control characters", () => {
	assert.equal(canDisplayWebhookText("replacement", false), false);
	for (const character of ["\u0000", "\u0001", "\u000b", "\u001b", "\u007f", "\u0085"]) {
		assert.equal(canDisplayWebhookText(`before${character}after`, true), false);
	}
});
