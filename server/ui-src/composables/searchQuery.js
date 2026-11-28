// Pure helpers for the capture search query language (no Vue imports). Channels are
// "messages" (email), "sms" and "webhooks"; email is the default.
// The grammar mirrors the Go parser: space separated tokens, double quotes group
// a value that contains spaces, quotes are stripped and cannot be escaped, and a
// leading "-" excludes a token.

// Sunday first, matching the Saudi work week.
export const DAY_NAMES = ["sun", "mon", "tue", "wed", "thu", "fri", "sat"];
// Presets select explicit days; the query never carries region-dependent names.
export const DAY_PRESETS = [
	{ id: "workweek", label: "Sun\u2013Thu", days: ["sun", "mon", "tue", "wed", "thu"] },
	{ id: "weekend", label: "Fri\u2013Sat", days: ["fri", "sat"] },
];
const DAY_ALIASES = {
	monday: "mon",
	tuesday: "tue",
	tues: "tue",
	wednesday: "wed",
	thursday: "thu",
	thur: "thu",
	thurs: "thu",
	friday: "fri",
	saturday: "sat",
	sunday: "sun",
};

export const QUICK_RANGES = [
	{ id: "15m", label: "Last 15 minutes", token: "newer_than:15m" },
	{ id: "1h", label: "Last hour", token: "newer_than:1h" },
	{ id: "6h", label: "Last 6 hours", token: "newer_than:6h" },
	{ id: "24h", label: "Last 24 hours", token: "newer_than:24h" },
	{ id: "7d", label: "Last 7 days", token: "newer_than:7d" },
	{ id: "30d", label: "Last 30 days", token: "newer_than:30d" },
	{ id: "today", label: "Today", token: "on:today" },
	{ id: "yesterday", label: "Yesterday", token: "on:yesterday" },
];

const DATE_RE = /^\d{4}-\d{2}-\d{2}(?:[T ]\d{2}:\d{2}(?::\d{2})?)?$/;
const DAY_ONLY_RE = /^\d{4}-\d{2}-\d{2}$/;
const AGE_RE = /^\d+[mhdw]$/i;
const SIZE_RE = /^\d+(?:\.\d+)?(?:b|kb|mb|gb)?$/i;
const KEY_RE = /^([A-Za-z_]+):([\s\S]*)$/;
const ANY_KEY_RE = /^[A-Za-z][\w-]*:/;

// Text operators per channel, in chip order: [query key, filter field, chip label].
const TEXT_FIELDS = {
	messages: [
		["from", "from", "From"],
		["to", "to", "To"],
		["cc", "cc", "Cc"],
		["addressed", "addressed", "Any address"],
		["subject", "subject", "Subject"],
	],
	sms: [
		["from", "from", "From"],
		["to", "to", "To"],
		["body", "body", "Message text"],
	],
	webhooks: [
		["path", "path", "Path"],
		["query", "urlQuery", "Query string"],
		["type", "type", "Content type"],
		["host", "host", "Host"],
		["ip", "ip", "Source IP"],
		["header", "header", "Header"],
		["body", "body", "Body"],
	],
};
const IS_VALUES = {
	messages: ["read", "unread", "tagged"],
	sms: ["read", "unread", "inbound", "outbound", "scheduled"],
	webhooks: ["read", "unread"],
};
const HAS_VALUES = { messages: ["attachment"], sms: ["media"], webhooks: [] };
export const HTTP_METHODS = ["GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"];

function channelOf(channel) {
	return TEXT_FIELDS[channel] ? channel : "messages";
}

// Common methods first, in the usual order, then any others alphabetically.
export function normalizeMethods(list) {
	const seen = new Set(
		(Array.isArray(list) ? list : [])
			.map((method) => String(method).trim().toUpperCase())
			.filter((method) => /^[A-Z]+$/.test(method)),
	);
	const known = HTTP_METHODS.filter((method) => seen.has(method));
	const other = [...seen].filter((method) => !HTTP_METHODS.includes(method)).sort();
	return [...known, ...other];
}

export function emptyFilters() {
	return {
		from: "",
		to: "",
		cc: "",
		addressed: "",
		subject: "",
		body: "",
		path: "",
		urlQuery: "",
		type: "",
		host: "",
		ip: "",
		header: "",
		method: [],
		contains: "",
		exclude: "",
		tag: "",
		status: "",
		tagged: false,
		hasAttachment: false,
		direction: "",
		hasMedia: false,
		scheduled: false,
		larger: "",
		smaller: "",
		longer: "",
		shorter: "",
		after: "",
		before: "",
		newerThan: "",
		olderThan: "",
		on: "",
		hourFrom: "",
		hourTo: "",
		days: [],
	};
}

// Split on spaces outside double quotes, strip the quotes, drop empty tokens.
export function tokenizeSearch(query) {
	const tokens = [];
	let current = "";
	let inQuote = false;
	for (const ch of String(query ?? "")) {
		if (ch === '"') {
			inQuote = !inQuote;
		} else if (ch === " " && !inQuote) {
			if (current) tokens.push(current);
			current = "";
		} else {
			current += ch;
		}
	}
	if (current) tokens.push(current);
	return tokens;
}

function cleanValue(value) {
	return String(value ?? "")
		.replace(/"/g, "")
		.replace(/[\r\n\t]+/g, " ")
		.trim();
}

// Quote a token for output. "key:value with spaces" -> key:"value with spaces".
function quoteToken(token) {
	const clean = String(token).replace(/"/g, "");
	if (!/\s/.test(clean)) return clean;
	const keyed = clean.match(/^(-?[A-Za-z][\w-]*:)([\s\S]*)$/);
	if (keyed) return `${keyed[1]}"${keyed[2]}"`;
	if (clean.startsWith("-")) return `-"${clean.slice(1)}"`;
	return `"${clean}"`;
}

function quoteValue(value) {
	return /\s/.test(value) ? `"${value}"` : value;
}

// Re-tokenize free text typed by a user and quote phrases consistently.
function normalizeWords(text) {
	return tokenizeSearch(String(text ?? "").replace(/[\r\n\t]+/g, " ")).map(quoteToken);
}

function toHour(value, max) {
	if (value === "" || value === null || value === undefined) return "";
	const n = Number(value);
	return Number.isInteger(n) && n >= 0 && n <= max ? n : "";
}

function normalizeDays(list) {
	const seen = new Set();
	for (const item of list) {
		const key = String(item).trim().toLowerCase();
		const day = DAY_ALIASES[key] || key;
		if (DAY_NAMES.includes(day)) seen.add(day);
	}
	return DAY_NAMES.filter((d) => seen.has(d));
}

function setScalar(filters, key, value) {
	if (filters[key] === "") {
		filters[key] = value;
		return true;
	}
	return filters[key] === value;
}

// Returns true when the token is fully modelled by `filters`.
function consume(token, filters, channel) {
	const m = token.match(KEY_RE);
	if (!m) return false;
	const key = m[1].toLowerCase();
	const value = m[2];
	if (value === "") return false;
	const text = TEXT_FIELDS[channel].find(([name]) => name === key);
	if (text) return setScalar(filters, text[1], value);
	switch (key) {
		case "tag":
			return channel === "messages" && setScalar(filters, "tag", value);
		case "is": {
			const v = value.toLowerCase();
			if (!IS_VALUES[channel].includes(v)) return false;
			if (v === "unread" || v === "read") return setScalar(filters, "status", v);
			if (v === "inbound" || v === "outbound") return setScalar(filters, "direction", v);
			filters[v === "tagged" ? "tagged" : "scheduled"] = true;
			return true;
		}
		case "has": {
			const v = value.toLowerCase();
			if (!HAS_VALUES[channel].includes(v)) return false;
			filters[v === "attachment" ? "hasAttachment" : "hasMedia"] = true;
			return true;
		}
		case "method": {
			const methods = value.split(",").filter(Boolean);
			if (channel !== "webhooks" || filters.method.length || !methods.length) return false;
			const normalized = normalizeMethods(methods);
			if (normalized.length !== new Set(methods.map((m) => m.trim().toUpperCase())).size) return false;
			filters.method = normalized;
			return true;
		}
		case "longer":
		case "shorter":
			return channel === "sms" && /^\d{1,6}$/.test(value) && setScalar(filters, key, String(Number(value)));
		case "larger":
		case "smaller":
			return channel !== "sms" && SIZE_RE.test(value) && setScalar(filters, key, value);
		case "after":
		case "before":
			return DATE_RE.test(value) && setScalar(filters, key, value);
		case "newer_than":
			return AGE_RE.test(value) && setScalar(filters, "newerThan", value.toLowerCase());
		case "older_than":
			return AGE_RE.test(value) && setScalar(filters, "olderThan", value.toLowerCase());
		case "on": {
			const v = value.toLowerCase();
			if (v !== "today" && v !== "yesterday" && !DAY_ONLY_RE.test(v)) return false;
			return setScalar(filters, "on", v);
		}
		case "hour": {
			const hm = value.match(/^(\d{1,2})(?:-(\d{1,2}))?$/);
			if (!hm || filters.hourFrom !== "") return false;
			const from = toHour(hm[1], 23);
			const to = hm[2] === undefined ? "" : toHour(hm[2], 24);
			if (from === "" || (hm[2] !== undefined && (to === "" || to % 24 === from))) return false;
			filters.hourFrom = from;
			filters.hourTo = to;
			return true;
		}
		case "day": {
			if (filters.days.length) return false;
			const parts = value.split(",").filter(Boolean);
			const days = normalizeDays(parts);
			if (!parts.length || days.length !== new Set(parts.map((p) => p.trim().toLowerCase())).size) return false;
			filters.days = days;
			return true;
		}
		default:
			return false;
	}
}

export function parseSearchQuery(query, channel = "messages") {
	const scope = channelOf(channel);
	const filters = emptyFilters();
	const rest = [];
	const plain = [];
	const exclude = [];
	for (const token of tokenizeSearch(query)) {
		if (consume(token, filters, scope)) continue;
		if (token.startsWith("-") && token.length > 1 && !ANY_KEY_RE.test(token.slice(1))) {
			exclude.push(quoteToken(token.slice(1)));
		} else if (!token.startsWith("-") && !ANY_KEY_RE.test(token)) {
			plain.push(quoteToken(token));
		} else {
			rest.push(token);
		}
	}
	filters.contains = plain.join(" ");
	filters.exclude = exclude.join(" ");
	return { filters, rest };
}

function hourLabel(h) {
	return `${String(h % 24).padStart(2, "0")}:00`;
}

export function quickRangeById(id) {
	return QUICK_RANGES.find((r) => r.id === id) || null;
}

// Which quick range (if any) the filters currently express.
export function quickRangeFor(filters) {
	if (filters.newerThan) return QUICK_RANGES.find((r) => r.token === `newer_than:${filters.newerThan}`)?.id || "";
	if (filters.on === "today" || filters.on === "yesterday") return filters.on;
	return "";
}

// Returns new filters with the quick range applied (id "" clears it).
export function applyQuickRange(filters, id) {
	const next = { ...filters, newerThan: "", on: "" };
	const range = quickRangeById(id);
	if (!range) return next;
	const [key, value] = range.token.split(":");
	if (key === "newer_than") next.newerThan = value;
	else next.on = value;
	return next;
}

// "500KB" -> { amount: "500", unit: "KB" }; unit defaults to KB for bare numbers.
export function splitSize(size) {
	const m = String(size ?? "").match(/^(\d+(?:\.\d+)?)(b|kb|mb|gb)?$/i);
	if (!m) return { amount: "", unit: "KB" };
	return { amount: m[1], unit: (m[2] || "B").toUpperCase() };
}

export function joinSize(amount, unit) {
	const n = String(amount ?? "").trim();
	if (!/^\d+(?:\.\d+)?$/.test(n)) return "";
	return `${n}${unit || "KB"}`;
}

function textChip(id, label, key, value) {
	return { id, label, value, tokens: [`${key}:${quoteValue(value)}`] };
}

// Canonical, ordered chips for the modelled filters (no rest tokens).
function filterChips(input, channel) {
	const f = { ...emptyFilters(), ...input };
	const chips = [];
	const scalar = (id, label, key) => {
		const v = cleanValue(f[id]);
		if (v) chips.push(textChip(id, label, key, v));
	};
	if (channel === "webhooks") {
		const methods = normalizeMethods(f.method);
		if (methods.length) {
			chips.push({
				id: "method",
				label: "Method",
				value: methods.join(", "),
				tokens: [`method:${methods.join(",")}`],
			});
		}
	}
	for (const [key, field, label] of TEXT_FIELDS[channel]) scalar(field, label, key);
	// A "-word" typed into Contains is an exclusion; move it so it round-trips.
	const typed = normalizeWords(f.contains);
	const words = typed.filter((w) => !(w.startsWith("-") && w.length > 1));
	const moved = typed.filter((w) => w.startsWith("-") && w.length > 1);
	if (words.length) chips.push({ id: "contains", label: "Contains", value: words.join(" "), tokens: words });
	const excluded = [...normalizeWords(f.exclude).map((w) => w.replace(/^-+/, "")), ...moved.map((w) => w.slice(1))]
		.map((w) => w.replace(/^-+/, ""))
		.filter(Boolean);
	if (excluded.length) {
		chips.push({
			id: "exclude",
			label: "Excludes",
			value: excluded.join(" "),
			tokens: excluded.map((w) => `-${w}`),
		});
	}
	if (channel === "messages") scalar("tag", "Tag", "tag");
	if (f.status === "unread" || f.status === "read") {
		chips.push({
			id: "status",
			label: f.status === "unread" ? "Unread" : "Read",
			value: "",
			tokens: [`is:${f.status}`],
		});
	}
	if (channel === "messages") {
		if (f.tagged) chips.push({ id: "tagged", label: "Tagged", value: "", tokens: ["is:tagged"] });
		if (f.hasAttachment) {
			chips.push({ id: "hasAttachment", label: "Has attachment", value: "", tokens: ["has:attachment"] });
		}
	}
	if (channel === "sms") {
		if (f.direction === "inbound" || f.direction === "outbound") {
			chips.push({
				id: "direction",
				label: f.direction === "inbound" ? "Incoming" : "Outgoing",
				value: "",
				tokens: [`is:${f.direction}`],
			});
		}
		if (f.hasMedia) chips.push({ id: "hasMedia", label: "Has media", value: "", tokens: ["has:media"] });
		if (f.scheduled) chips.push({ id: "scheduled", label: "Scheduled", value: "", tokens: ["is:scheduled"] });
		for (const [id, label] of [
			["longer", "Longer than"],
			["shorter", "Shorter than"],
		]) {
			const n = String(f[id] ?? "").trim();
			if (/^\d{1,6}$/.test(n)) {
				const count = Number(n);
				chips.push({
					id,
					label,
					value: `${count}`,
					valueTemplate: "{count} characters",
					valueParams: { count },
					tokens: [`${id}:${count}`],
				});
			}
		}
	} else {
		scalar("larger", "Larger than", "larger");
		scalar("smaller", "Smaller than", "smaller");
	}
	scalar("after", "After", "after");
	scalar("before", "Before", "before");
	const age = cleanValue(f.newerThan).toLowerCase();
	if (age) {
		const range = QUICK_RANGES.find((r) => r.token === `newer_than:${age}`);
		chips.push(
			range
				? { id: "newerThan", label: range.label, value: "", tokens: [range.token] }
				: textChip("newerThan", "Newer than", "newer_than", age),
		);
	}
	const older = cleanValue(f.olderThan).toLowerCase();
	if (older) chips.push(textChip("olderThan", "Older than", "older_than", older));
	const on = cleanValue(f.on).toLowerCase();
	if (on) {
		const range = QUICK_RANGES.find((r) => r.token === `on:${on}`);
		chips.push(
			range ? { id: "on", label: range.label, value: "", tokens: [range.token] } : textChip("on", "On", "on", on),
		);
	}
	const from = toHour(f.hourFrom, 23);
	let to = toHour(f.hourTo, 24);
	// An empty range ("from 9 until 9") selects nothing, so it adds no filter.
	if ((from !== "" || to !== "") && to % 24 !== (from === "" ? 0 : from)) {
		const start = from === "" ? 0 : from;
		const token = to === "" ? `hour:${start}` : `hour:${start}-${to}`;
		if (to === "") to = start + 1;
		chips.push({
			id: "hour",
			label: "Time of day",
			value: `${hourLabel(start)}\u2013${hourLabel(to)}`,
			tokens: [token],
		});
	}
	const days = normalizeDays(Array.isArray(f.days) ? f.days : []);
	if (days.length) {
		chips.push({
			id: "days",
			label: "Days",
			value: days.join(", "),
			valueKeys: days.map(dayLabelKey),
			tokens: [`day:${days.join(",")}`],
		});
	}
	return chips;
}

export function dayLabelKey(day) {
	return (
		{
			mon: "Mon",
			tue: "Tue",
			wed: "Wed",
			thu: "Thu",
			fri: "Fri",
			sat: "Sat",
			sun: "Sun",
		}[day] || day
	);
}

function restTokens(rest) {
	const list = Array.isArray(rest) ? rest : tokenizeSearch(rest);
	return list.map((token) => String(token).replace(/"/g, "")).filter(Boolean);
}

export function buildSearchQuery(filters = {}, rest = [], channel = "messages") {
	const tokens = filterChips(filters, channelOf(channel)).flatMap((c) => c.tokens);
	for (const token of restTokens(rest)) tokens.push(quoteToken(token));
	return tokens.join(" ");
}

function restChip(token, index) {
	const excluded = token.startsWith("-") ? token.slice(1) : "";
	return {
		id: `rest:${index}`,
		label: excluded ? "Excludes" : "Filter",
		value: excluded || token,
		tokens: [quoteToken(token)],
	};
}

export function describeFilters(query, channel = "messages") {
	const scope = channelOf(channel);
	const { filters, rest } = parseSearchQuery(query, scope);
	return [...filterChips(filters, scope), ...restTokens(rest).map(restChip)];
}

export function removeFilter(query, id, channel = "messages") {
	const { filters, rest } = parseSearchQuery(query, channel);
	if (typeof id === "string" && id.startsWith("rest:")) {
		const index = Number(id.slice(5));
		return buildSearchQuery(
			filters,
			restTokens(rest).filter((_, i) => i !== index),
			channel,
		);
	}
	const blank = emptyFilters();
	if (id === "hour") {
		filters.hourFrom = "";
		filters.hourTo = "";
	} else if (id in blank) {
		filters[id] = blank[id];
	}
	return buildSearchQuery(filters, rest, channel);
}

export function countFilters(query, channel = "messages") {
	return describeFilters(query, channel).length;
}

// Filters that mean the same thing on every channel. Others, including same-named
// ones such as from: (an address for email, a number for SMS), do not carry over.
const SHARED_FIELDS = [
	"contains",
	"exclude",
	"status",
	"after",
	"before",
	"newerThan",
	"olderThan",
	"on",
	"hourFrom",
	"hourTo",
	"days",
];

export function adaptSearchQuery(query, from, to) {
	const { filters } = parseSearchQuery(query, from);
	const kept = emptyFilters();
	for (const field of SHARED_FIELDS) kept[field] = filters[field];
	return buildSearchQuery(kept, [], to);
}

// Visible chip text: translated label plus (translated) value.
export function chipText(chip, translate = (s) => s) {
	const label = translate(chip.label);
	const value = chip.valueTemplate
		? translate(chip.valueTemplate, chip.valueParams)
		: chip.valueKeys
			? chip.valueKeys.map((k) => translate(k)).join(", ")
			: chip.value;
	return value ? `${label}: ${value}` : label;
}
