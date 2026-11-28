import assert from "node:assert/strict";
import test from "node:test";
import {
	DAY_PRESETS,
	QUICK_RANGES,
	adaptSearchQuery,
	applyQuickRange,
	buildSearchQuery,
	chipText,
	countFilters,
	describeFilters,
	emptyFilters,
	joinSize,
	parseSearchQuery,
	quickRangeFor,
	removeFilter,
	splitSize,
	tokenizeSearch,
} from "../server/ui-src/composables/searchQuery.js";

const roundTrip = (q) => {
	const { filters, rest } = parseSearchQuery(q);
	return buildSearchQuery(filters, rest);
};

function assertStable(q, expected = q) {
	const once = roundTrip(q);
	assert.equal(once, expected);
	assert.equal(roundTrip(once), once, `not idempotent: ${q}`);
}

test("tokenizeSearch splits on spaces and strips quotes", () => {
	assert.deepEqual(tokenizeSearch(""), []);
	assert.deepEqual(tokenizeSearch("   "), []);
	assert.deepEqual(tokenizeSearch("a  b   c"), ["a", "b", "c"]);
	assert.deepEqual(tokenizeSearch('subject:"hello world" foo'), ["subject:hello world", "foo"]);
	assert.deepEqual(tokenizeSearch('"two words" -"not this"'), ["two words", "-not this"]);
	assert.deepEqual(tokenizeSearch('""'), []);
	assert.deepEqual(tokenizeSearch('from:"unterminated value'), ["from:unterminated value"]);
});

test("empty query parses to empty filters", () => {
	const { filters, rest } = parseSearchQuery("");
	assert.deepEqual(filters, emptyFilters());
	assert.deepEqual(rest, []);
	assert.equal(buildSearchQuery(filters, rest), "");
});

test("address and text operators round-trip", () => {
	const { filters } = parseSearchQuery('from:a@x.com to:b@x.com cc:c@x.com addressed:d@x.com subject:"hello world"');
	assert.equal(filters.from, "a@x.com");
	assert.equal(filters.to, "b@x.com");
	assert.equal(filters.cc, "c@x.com");
	assert.equal(filters.addressed, "d@x.com");
	assert.equal(filters.subject, "hello world");
	assertStable('from:a@x.com to:b@x.com cc:c@x.com addressed:d@x.com subject:"hello world"');
});

test("canonical ordering is independent of input order", () => {
	assertStable("tag:otp is:unread from:a@x.com", "from:a@x.com tag:otp is:unread");
});

test("plain words and exclusions", () => {
	const { filters, rest } = parseSearchQuery('invoice "late fee" -spam -"auto reply"');
	assert.equal(filters.contains, 'invoice "late fee"');
	assert.equal(filters.exclude, 'spam "auto reply"');
	assert.deepEqual(rest, []);
	assertStable('invoice "late fee" -spam -"auto reply"');
});

test("excluded field tokens and unknown tokens stay in rest verbatim", () => {
	const { filters, rest } = parseSearchQuery(
		'-from:bad@x.com message-id:abc reply-to:"a b" bcc:z@x.com from:ok@x.com',
	);
	assert.equal(filters.from, "ok@x.com");
	assert.deepEqual(rest, ["-from:bad@x.com", "message-id:abc", "reply-to:a b", "bcc:z@x.com"]);
	assertStable(
		'-from:bad@x.com message-id:abc reply-to:"a b" bcc:z@x.com from:ok@x.com',
		'from:ok@x.com -from:bad@x.com message-id:abc reply-to:"a b" bcc:z@x.com',
	);
});

test("duplicate scalar operators keep the extras in rest", () => {
	const { filters, rest } = parseSearchQuery("from:a@x.com from:b@x.com from:a@x.com");
	assert.equal(filters.from, "a@x.com");
	assert.deepEqual(rest, ["from:b@x.com"]);
	assertStable("from:a@x.com from:b@x.com");
});

test("status, tagged, attachment and tag", () => {
	const { filters } = parseSearchQuery("is:unread is:tagged has:attachment tag:otp");
	assert.equal(filters.status, "unread");
	assert.equal(filters.tagged, true);
	assert.equal(filters.hasAttachment, true);
	assert.equal(filters.tag, "otp");
	assertStable("tag:otp is:unread is:tagged has:attachment");
	assert.equal(parseSearchQuery("is:read").filters.status, "read");
	assertStable("is:read");
	assertStable('tag:"two words"');
	// conflicting status keeps the second token untouched
	assert.deepEqual(parseSearchQuery("is:read is:unread").rest, ["is:unread"]);
	// unsupported values are not modelled
	assert.deepEqual(parseSearchQuery("is:starred has:inline").rest, ["is:starred", "has:inline"]);
});

test("size operators", () => {
	const { filters } = parseSearchQuery("larger:500KB smaller:2MB");
	assert.equal(filters.larger, "500KB");
	assert.equal(filters.smaller, "2MB");
	assertStable("larger:500KB smaller:2MB");
	assert.deepEqual(parseSearchQuery("larger:big").rest, ["larger:big"]);
	assert.deepEqual(splitSize("500KB"), { amount: "500", unit: "KB" });
	assert.deepEqual(splitSize("2mb"), { amount: "2", unit: "MB" });
	assert.deepEqual(splitSize(""), { amount: "", unit: "KB" });
	assert.equal(joinSize("1.5", "MB"), "1.5MB");
	assert.equal(joinSize("", "MB"), "");
	assert.equal(joinSize("abc", "MB"), "");
});

test("date and relative operators", () => {
	const { filters } = parseSearchQuery(
		"after:2026-11-28 before:2026-11-28T09:30 newer_than:2h older_than:1W on:2026-11-01",
	);
	assert.equal(filters.after, "2026-11-28");
	assert.equal(filters.before, "2026-11-28T09:30");
	assert.equal(filters.newerThan, "2h");
	assert.equal(filters.olderThan, "1w");
	assert.equal(filters.on, "2026-11-01");
	assertStable(
		"after:2026-11-28 before:2026-11-28T09:30 newer_than:2h older_than:1W on:2026-11-01",
		"after:2026-11-28 before:2026-11-28T09:30 newer_than:2h older_than:1w on:2026-11-01",
	);
	assertStable("on:Today", "on:today");
	assertStable("on:yesterday");
	assert.deepEqual(parseSearchQuery("after:soon newer_than:5y on:friday").rest, [
		"after:soon",
		"newer_than:5y",
		"on:friday",
	]);
	assertStable('after:"2026-11-28 09:30"');
});

test("quick ranges", () => {
	assert.deepEqual(
		QUICK_RANGES.map((r) => r.id),
		["15m", "1h", "6h", "24h", "7d", "30d", "today", "yesterday"],
	);
	assert.deepEqual(QUICK_RANGES[0], { id: "15m", label: "Last 15 minutes", token: "newer_than:15m" });
	assert.equal(QUICK_RANGES.find((r) => r.id === "today").token, "on:today");
	assert.equal(QUICK_RANGES.find((r) => r.id === "yesterday").token, "on:yesterday");
	for (const range of QUICK_RANGES) {
		const filters = applyQuickRange(emptyFilters(), range.id);
		assert.equal(buildSearchQuery(filters), range.token);
		assert.equal(quickRangeFor(parseSearchQuery(range.token).filters), range.id);
	}
	const switched = applyQuickRange(applyQuickRange(emptyFilters(), "today"), "1h");
	assert.equal(buildSearchQuery(switched), "newer_than:1h");
	assert.equal(buildSearchQuery(applyQuickRange(switched, "")), "");
	assert.equal(quickRangeFor(parseSearchQuery("newer_than:3h").filters), "");
	assert.equal(quickRangeFor(parseSearchQuery("on:2026-11-01").filters), "");
});

test("hour operator including wrap", () => {
	let { filters } = parseSearchQuery("hour:9-17");
	assert.equal(filters.hourFrom, 9);
	assert.equal(filters.hourTo, 17);
	assertStable("hour:9-17");
	({ filters } = parseSearchQuery("hour:22-6"));
	assert.equal(filters.hourFrom, 22);
	assert.equal(filters.hourTo, 6);
	assertStable("hour:22-6");
	({ filters } = parseSearchQuery("hour:7"));
	assert.equal(filters.hourFrom, 7);
	assert.equal(filters.hourTo, "");
	assertStable("hour:7");
	assertStable("hour:09-17", "hour:9-17");
	assert.deepEqual(parseSearchQuery("hour:25 hour:a-b hour:9-9").rest, ["hour:25", "hour:a-b", "hour:9-9"]);
	assert.equal(buildSearchQuery({ hourFrom: 9, hourTo: 9 }), "");
	assert.equal(buildSearchQuery({ hourFrom: "", hourTo: 0 }), "");
	assert.equal(buildSearchQuery({ hourFrom: 22, hourTo: 0 }), "hour:22-0");
	assert.equal(buildSearchQuery({ hourFrom: "9", hourTo: "17" }), "hour:9-17");
	assert.equal(buildSearchQuery({ hourFrom: "", hourTo: 5 }), "hour:0-5");
	const chip = describeFilters("hour:22-6")[0];
	assert.equal(chip.value, "22:00\u201306:00");
});

test("day lists are explicit and Sunday first", () => {
	let { filters } = parseSearchQuery("day:tue,mon");
	assert.deepEqual(filters.days, ["mon", "tue"]);
	assertStable("day:tue,mon", "day:mon,tue");
	assertStable("day:sat,sun", "day:sun,sat");
	({ filters } = parseSearchQuery("day:Monday,fri"));
	assert.deepEqual(filters.days, ["mon", "fri"]);
	assert.deepEqual(parseSearchQuery("day:mon,xyz").rest, ["day:mon,xyz"]);
	// Region-dependent groups are not part of the language.
	assert.deepEqual(parseSearchQuery("day:weekday day:weekend").rest, ["day:weekday", "day:weekend"]);
	assert.deepEqual(
		DAY_PRESETS.map((preset) => buildSearchQuery({ days: preset.days })),
		["day:sun,mon,tue,wed,thu", "day:fri,sat"],
	);
});

test("build strips double quotes from user values", () => {
	assert.equal(buildSearchQuery({ from: 'a"b@x.com' }), "from:ab@x.com");
	assert.equal(buildSearchQuery({ subject: ' "hi there" ' }), 'subject:"hi there"');
	assert.equal(buildSearchQuery({ contains: "  " }), "");
	assert.equal(buildSearchQuery({ exclude: "--spam" }), "-spam");
	assert.equal(buildSearchQuery({ contains: "-spam ok" }), "ok -spam");
});

test("buildSearchQuery accepts partial filters and string rest", () => {
	assert.equal(
		buildSearchQuery({ from: "a@x.com" }, 'bcc:b@x.com reply-to:"a b"'),
		'from:a@x.com bcc:b@x.com reply-to:"a b"',
	);
});

test("full query is idempotent", () => {
	const q =
		'from:a@x.com to:"b c@x.com" cc:c@x.com addressed:d@x.com subject:"x y" invoice -spam tag:otp is:unread is:tagged has:attachment larger:1MB smaller:5MB after:2026-11-01 before:2026-11-30T10:00 newer_than:1d older_than:1w on:today hour:22-6 day:fri,sat bcc:z@x.com';
	assertStable(q);
});

test("describeFilters returns chips with labels, values and tokens", () => {
	const chips = describeFilters(
		'from:a@x.com subject:"hello world" is:unread newer_than:15m larger:1MB day:mon,tue bcc:z@x.com',
	);
	assert.deepEqual(
		chips.map((c) => c.id),
		["from", "subject", "status", "larger", "newerThan", "days", "rest:0"],
	);
	const from = chips[0];
	assert.equal(from.label, "From");
	assert.equal(from.value, "a@x.com");
	assert.deepEqual(from.tokens, ["from:a@x.com"]);
	assert.deepEqual(chips[1].tokens, ['subject:"hello world"']);
	assert.equal(chips[2].label, "Unread");
	assert.equal(chips[4].label, "Last 15 minutes");
	assert.equal(chips[4].value, "");
	assert.deepEqual(chips[5].valueKeys, ["Mon", "Tue"]);
	assert.equal(chips[6].value, "bcc:z@x.com");
	assert.equal(chipText(chips[0]), "From: a@x.com");
	assert.equal(chipText(chips[2]), "Unread");
	assert.equal(
		chipText(chips[5], (s) => `<${s}>`),
		"<Days>: <Mon>, <Tue>",
	);
	assert.deepEqual(describeFilters(""), []);
});

test("removeFilter removes one chip and rebuilds the query", () => {
	const q =
		'from:a@x.com subject:"hello world" is:unread hour:9-17 day:mon,tue -from:bad@x.com message-id:abc invoice -spam';
	assert.equal(
		removeFilter(q, "from"),
		'subject:"hello world" invoice -spam is:unread hour:9-17 day:mon,tue -from:bad@x.com message-id:abc',
	);
	assert.equal(
		removeFilter(q, "hour"),
		'from:a@x.com subject:"hello world" invoice -spam is:unread day:mon,tue -from:bad@x.com message-id:abc',
	);
	assert.equal(
		removeFilter(q, "days"),
		'from:a@x.com subject:"hello world" invoice -spam is:unread hour:9-17 -from:bad@x.com message-id:abc',
	);
	assert.equal(
		removeFilter(q, "rest:0"),
		'from:a@x.com subject:"hello world" invoice -spam is:unread hour:9-17 day:mon,tue message-id:abc',
	);
	assert.equal(removeFilter(q, "contains").includes("invoice"), false);
	assert.equal(removeFilter(q, "exclude").includes("-spam"), false);
	assert.equal(removeFilter("is:unread", "status"), "");
	assert.equal(removeFilter("has:attachment is:tagged", "tagged"), "has:attachment");
	assert.equal(removeFilter("from:a@x.com", "nope"), "from:a@x.com");
	// removing every chip one at a time empties the query
	let cur = q;
	for (let chips = describeFilters(cur); chips.length; chips = describeFilters(cur)) {
		cur = removeFilter(cur, chips[0].id);
	}
	assert.equal(cur, "");
});

const roundTripIn = (channel, q) => {
	const { filters, rest } = parseSearchQuery(q, channel);
	return buildSearchQuery(filters, rest, channel);
};

function assertStableIn(channel, q, expected = q) {
	const once = roundTripIn(channel, q);
	assert.equal(once, expected);
	assert.equal(roundTripIn(channel, once), once, `not idempotent in ${channel}: ${q}`);
}

test("SMS operators round-trip in canonical order", () => {
	const q =
		'day:fri,sat hour:9-17 newer_than:1h shorter:160 longer:70 is:scheduled has:media is:inbound is:unread body:"your code" to:+9665 from:+966500000001';
	const { filters, rest } = parseSearchQuery(q, "sms");
	assert.deepEqual(rest, []);
	assert.equal(filters.from, "+966500000001");
	assert.equal(filters.body, "your code");
	assert.equal(filters.direction, "inbound");
	assert.equal(filters.hasMedia, true);
	assert.equal(filters.scheduled, true);
	assert.equal(filters.longer, "70");
	assertStableIn(
		"sms",
		q,
		'from:+966500000001 to:+9665 body:"your code" is:unread is:inbound has:media is:scheduled longer:70 shorter:160 newer_than:1h hour:9-17 day:fri,sat',
	);
	assertStableIn("sms", "longer:007", "longer:7");
});

test("operators of another channel stay verbatim", () => {
	assert.deepEqual(parseSearchQuery("subject:x is:tagged has:attachment larger:1MB tag:otp cc:a", "sms").rest, [
		"subject:x",
		"is:tagged",
		"has:attachment",
		"larger:1MB",
		"tag:otp",
		"cc:a",
	]);
	assert.deepEqual(parseSearchQuery("is:inbound has:media longer:5 method:post body:x", "messages").rest, [
		"is:inbound",
		"has:media",
		"longer:5",
		"method:post",
		"body:x",
	]);
	assert.deepEqual(parseSearchQuery("is:inbound has:media longer:5 from:a", "webhooks").rest, [
		"is:inbound",
		"has:media",
		"longer:5",
		"from:a",
	]);
	assert.equal(parseSearchQuery("subject:x", "unknown-channel").filters.subject, "x");
});

test("SMS chips describe direction, media and length", () => {
	const chips = describeFilters("longer:70 is:outbound has:media", "sms");
	assert.deepEqual(
		chips.map((chip) => chip.id),
		["direction", "hasMedia", "longer"],
	);
	assert.equal(chips[0].label, "Outgoing");
	const translate = (text, params) => (params ? text.replace("{count}", params.count) : text);
	assert.equal(chipText(chips[2], translate), "Longer than: 70 characters");
	assert.equal(removeFilter("is:inbound has:media", "direction", "sms"), "has:media");
	assert.equal(countFilters("is:inbound has:media", "sms"), 2);
});

test("webhook operators round-trip with normalized methods", () => {
	const q =
		"larger:1KB is:unread body:order header:x-signature ip:10.0.0.1 host:api.test type:json query:status=ok path:/api/orders method:post,GET";
	const { filters, rest } = parseSearchQuery(q, "webhooks");
	assert.deepEqual(rest, []);
	assert.deepEqual(filters.method, ["GET", "POST"]);
	assert.equal(filters.urlQuery, "status=ok");
	assertStableIn(
		"webhooks",
		q,
		"method:GET,POST path:/api/orders query:status=ok type:json host:api.test ip:10.0.0.1 header:x-signature body:order is:unread larger:1KB",
	);
	assert.equal(buildSearchQuery({ method: ["put", "post", "PURGE"] }, [], "webhooks"), "method:POST,PUT,PURGE");
	assert.deepEqual(parseSearchQuery("method:g3t", "webhooks").rest, ["method:g3t"]);
	assertStableIn("webhooks", "method:get,get", "method:GET");
	assert.equal(removeFilter("method:post path:/x", "method", "webhooks"), "path:/x");
	assert.equal(countFilters("method:post path:/x", "webhooks"), 2);
});

test("switching channels keeps only the shared filters", () => {
	assert.equal(
		adaptSearchQuery(
			"from:a@x.com subject:hi is:unread has:attachment bcc:z invoice -spam newer_than:1h day:fri",
			"messages",
			"sms",
		),
		"invoice -spam is:unread newer_than:1h day:fri",
	);
	assert.equal(adaptSearchQuery('body:"SMS 1" is:outbound hour:9-17 code', "sms", "webhooks"), "code hour:9-17");
	assert.equal(adaptSearchQuery("method:post path:/x is:read", "webhooks", "messages"), "is:read");
	assert.equal(adaptSearchQuery("", "sms", "messages"), "");
});
