// Focused Vue lifecycle checks with a synthetic API and no browser or network.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { parse, compileScript } = require("@vue/compiler-sfc");
const { transformSync } = require("esbuild");
const vue = require("vue");
const axios = require("axios");

global.document = { getElementById: () => null };
global.window = { matchMedia: () => ({ matches: false }), localStorage: { getItem: () => "en" } };
global.__route = vue.reactive({ params: { id: "a" }, fullPath: "/sms/view/a" });
global.__router = { resolve: (value) => ({ href: value }), push: () => {} };
global.__smsStore = vue.reactive({
	total: 2,
	unread: 0,
	messages: [
		{ ID: "a", MediaCount: 2 },
		{ ID: "b", MediaCount: 1 },
	],
});
global.__pagination = vue.reactive({ start: 0, limit: 20 });
const opened = [];
const heldLists = [];
let holdLists = false;
global.__common = {
	resolve: (value) => value,
	loading: vue.ref(0),
	get(url, _values, success, failure) {
		if (url.startsWith("/api/v1/sms/message/")) opened.push({ url, success, failure });
		else if (holdLists) heldLists.push({ success, failure });
		else success({ data: { total: 2, unread: 0, start: 0, messages: [...global.__smsStore.messages] } });
	},
	put: (_url, _data, success) => success?.(),
	del: () => {},
	formatNumber: String,
	getFileSize: String,
	getPaginationParams: () => null,
	handleError: () => {},
};
const sockets = [];
global.WebSocket = class {
	constructor(url) {
		this.url = url;
		sockets.push(this);
	}
	close() {}
};
global.window.location = { href: "http://127.0.0.1/" };

const temporary = fs.mkdtempSync(path.join(os.tmpdir(), "devlab-sms-live-"));
function stub(name, contents) {
	const file = path.join(temporary, `${name}.cjs`);
	fs.writeFileSync(file, contents);
	return file;
}
const files = {
	vue: require.resolve("vue"),
	axios: require.resolve("axios"),
	dayjs: require.resolve("dayjs"),
	"vue-router": stub("router", "exports.useRoute=()=>global.__route; exports.useRouter=()=>global.__router;"),
	"../composables/useCommon": stub("common", "exports.useCommon=()=>global.__common;"),
	"../composables/webhookText": stub("webhook", "exports.canDisplayWebhookText=()=>false;"),
	"../stores/sms": stub("sms", "exports.smsStore=global.__smsStore;"),
	"../stores/pagination": stub("pagination", "exports.pagination=global.__pagination;"),
	"../stores/locale": stub(
		"locale",
		`exports.t=(s)=>s; exports.locale=require(${JSON.stringify(require.resolve("vue"))}).ref('en');`,
	),
};
files["../composables/coalescedRefresh"] = stub(
	"refresh",
	transformSync(fs.readFileSync("server/ui-src/composables/coalescedRefresh.js", "utf8"), { format: "cjs" }).code,
);
const componentStub = stub("component", "module.exports={};");
function component(source) {
	const parsed = parse(fs.readFileSync(source, "utf8"), { filename: source });
	assert.equal(parsed.errors.length, 0);
	const script = compileScript(parsed.descriptor, { id: path.basename(source) }).content.replace(
		/from ["']([^"']+)["']/g,
		(_match, name) => `from ${JSON.stringify(files[name] || (name.endsWith(".vue") ? componentStub : name))}`,
	);
	const file = stub(path.basename(source), transformSync(script, { format: "cjs", loader: "js" }).code);
	const result = require(file).default;
	result.render = () => null;
	return result;
}

function node() {
	return { children: [], parent: null };
}
const renderer = vue.createRenderer({
	createElement: node,
	createText: node,
	createComment: node,
	setText() {},
	setElementText() {},
	patchProp() {},
	parentNode: (item) => item.parent,
	nextSibling: () => null,
	insert(item, parent) {
		item.parent = parent;
		parent.children.push(item);
	},
	remove(item) {
		if (item.parent) item.parent.children = item.parent.children.filter((value) => value !== item);
	},
});
function bus() {
	const listeners = new Map();
	return {
		on(name, listener) {
			listeners.set(name, listener);
		},
		off(name) {
			listeners.delete(name);
		},
		emit(name, data) {
			listeners.get(name)?.(data);
		},
	};
}
const flush = async () => {
	await new Promise(setImmediate);
	await vue.nextTick();
};
const ok = (config, data) => ({ config, data, status: 200, statusText: "OK", headers: {} });

async function listLoadRace() {
	global.__route.fullPath = "/sms";
	global.__pagination.start = 0;
	global.__smsStore.messages = [];
	holdLists = true;
	const events = bus();
	axios.defaults.adapter = async (config) => ok(config, { messages: [{ ID: "a", MediaCount: 1 }] });
	const app = renderer.createApp(component("server/ui-src/views/SMSMailboxView.vue"));
	app.provide("eventBus", events);
	app.mount(node());
	try {
		assert.equal(heldLists.length, 1);
		events.emit("sms_update", { ID: "a", MediaChanged: true });
		await flush();
		heldLists.shift().success({ data: { total: 1, unread: 0, start: 0, messages: [{ ID: "a", MediaCount: 2 }] } });
		await flush();
		assert.equal(
			global.__smsStore.messages[0].MediaCount,
			1,
			"a delayed list response restored the old media count",
		);
		const state = app._instance.setupState;
		state.loadSMS();
		state.loadSMS();
		const older = heldLists.shift();
		const newer = heldLists.shift();
		newer.success({ data: { total: 1, unread: 0, start: 0, messages: [{ ID: "a", MediaCount: 1 }] } });
		older.success({ data: { total: 1, unread: 0, start: 0, messages: [{ ID: "a", MediaCount: 9 }] } });
		assert.equal(global.__smsStore.messages[0].MediaCount, 1, "an older page load overwrote the current page");
	} finally {
		app.unmount();
		holdLists = false;
		heldLists.length = 0;
	}
}

async function sidebarLoadRace() {
	global.__route.params.id = "a";
	global.__route.fullPath = "/sms/view/a";
	global.__smsStore.messages = [];
	holdLists = true;
	const events = bus();
	axios.defaults.adapter = async (config) =>
		config.url.endsWith("/sms/messages")
			? ok(config, {
					messages: [
						{ ID: "a", MediaCount: 0 },
						{ ID: "b", MediaCount: 0 },
					],
				})
			: ok(config, { ID: "b", MediaURLs: [] });
	const app = renderer.createApp(component("server/ui-src/views/SMSMessageView.vue"));
	app.provide("eventBus", events);
	app.mount(node());
	try {
		assert.equal(heldLists.length, 1);
		opened.shift().success({ data: { ID: "a", Read: true, MediaURLs: [] } });
		events.emit("sms_update", { ID: "b", MediaChanged: true });
		await flush();
		heldLists.shift().success({
			data: {
				total: 2,
				unread: 0,
				start: 0,
				messages: [
					{ ID: "a", MediaCount: 0 },
					{ ID: "b", MediaCount: 1 },
				],
			},
		});
		await flush();
		assert.equal(
			app._instance.setupState.messagesList.find((item) => item.ID === "b").MediaCount,
			0,
			"an update for an unopened sidebar item was lost",
		);
		const state = app._instance.setupState;
		state.loadMessagesList();
		state.loadMessagesList();
		const older = heldLists.shift();
		const newer = heldLists.shift();
		newer.success({ data: { total: 1, unread: 0, messages: [{ ID: "b", MediaCount: 0 }] } });
		older.success({ data: { total: 1, unread: 0, messages: [{ ID: "b", MediaCount: 9 }] } });
		assert.equal(state.messagesList[0].MediaCount, 0, "an older sidebar load overwrote the latest one");
	} finally {
		app.unmount();
		holdLists = false;
		heldLists.length = 0;
		opened.length = 0;
	}
}

async function sidebarNavigationRace(queued = false) {
	global.__route.params.id = "a";
	global.__route.fullPath = "/sms/view/a";
	global.__smsStore.messages = [
		{ ID: "a", MediaCount: 0 },
		{ ID: "b", MediaCount: 1 },
	];
	const events = bus();
	let held;
	axios.defaults.adapter = async (config) => {
		if (config.url.endsWith("/sms/messages")) {
			return ok(config, {
				messages: [
					{ ID: "a", MediaCount: 0 },
					{ ID: "b", MediaCount: 0 },
				],
			});
		}
		if (held) return ok(config, { ID: decodeURIComponent(config.url.split("/").pop()), MediaURLs: [] });
		return await new Promise((resolve) => {
			held = { signal: config.signal, resolve: () => resolve(ok(config, { ID: "b", MediaURLs: [] })) };
		});
	};
	const app = renderer.createApp(component("server/ui-src/views/SMSMessageView.vue"));
	app.provide("eventBus", events);
	app.mount(node());
	try {
		opened.shift().success({ data: { ID: "a", Read: true, MediaURLs: [] } });
		if (queued) {
			events.emit("sms_update", { ID: "a", MediaChanged: true });
			await flush();
			assert.ok(held, "the first media refresh did not start");
		}
		events.emit("sms_update", { ID: "b", MediaChanged: true });
		await flush();
		assert.ok(held, "the sidebar refresh did not start");
		global.__route.params.id = "b";
		global.__route.fullPath = "/sms/view/b";
		await flush();
		assert.equal(held.signal.aborted, true);
		opened.shift().success({ data: { ID: "b", Read: true, MediaURLs: [] } });
		held.resolve();
		await flush();
		assert.equal(
			app._instance.setupState.messagesList.find((item) => item.ID === "b").MediaCount,
			0,
			"navigation discarded the outstanding sidebar media refresh",
		);
	} finally {
		app.unmount();
		opened.length = 0;
	}
}

async function laterPageNavigationRace(queued = false) {
	global.__route.params.id = "later-a";
	global.__route.fullPath = "/sms/view/later-a";
	global.__smsStore.messages = [
		{ ID: "later-a", MediaCount: 0 },
		{ ID: "later-b", MediaCount: 1 },
	];
	const events = bus();
	let held;
	axios.defaults.adapter = async (config) => {
		if (config.url.endsWith("/sms/messages"))
			return ok(config, { messages: [{ ID: "first-page", MediaCount: 0 }] });
		const id = decodeURIComponent(config.url.split("/").pop());
		if (held) return ok(config, { ID: id, MediaURLs: [] });
		return await new Promise((resolve) => {
			held = { signal: config.signal, resolve: () => resolve(ok(config, { ID: id, MediaURLs: [] })) };
		});
	};
	const app = renderer.createApp(component("server/ui-src/views/SMSMessageView.vue"));
	app.provide("eventBus", events);
	app.mount(node());
	try {
		opened.shift().success({ data: { ID: "later-a", Read: true, MediaURLs: [] } });
		if (queued) {
			events.emit("sms_update", { ID: "later-a", MediaChanged: true });
			await flush();
		}
		events.emit("sms_update", { ID: "later-b", MediaChanged: true });
		await flush();
		assert.ok(held, "the later-page refresh did not start");
		global.__route.params.id = "later-b";
		global.__route.fullPath = "/sms/view/later-b";
		await flush();
		assert.equal(held.signal.aborted, true);
		opened.shift().success({ data: { ID: "later-b", Read: true, MediaURLs: [] } });
		held.resolve();
		await flush();
		assert.equal(
			app._instance.setupState.messagesList.find((item) => item.ID === "later-b").MediaCount,
			0,
			"navigation lost the refresh for an item on a later sidebar page",
		);
	} finally {
		app.unmount();
		opened.length = 0;
	}
}

async function laterPageFailedRefreshNavigation() {
	global.__route.params.id = "later-a";
	global.__route.fullPath = "/sms/view/later-a";
	global.__smsStore.messages = [
		{ ID: "later-a", MediaCount: 0 },
		{ ID: "later-b", MediaCount: 1 },
	];
	const events = bus();
	let fail = true;
	axios.defaults.adapter = async (config) => {
		if (fail) {
			fail = false;
			throw new Error("synthetic refresh failure");
		}
		return ok(config, { ID: decodeURIComponent(config.url.split("/").pop()), MediaURLs: [] });
	};
	const app = renderer.createApp(component("server/ui-src/views/SMSMessageView.vue"));
	app.provide("eventBus", events);
	app.mount(node());
	try {
		opened.shift().success({ data: { ID: "later-a", Read: true, MediaURLs: [] } });
		events.emit("sms_update", { ID: "later-b", MediaChanged: true });
		await flush();
		assert.equal(app._instance.setupState.mediaRefreshFailed, true);
		global.__route.params.id = "later-b";
		global.__route.fullPath = "/sms/view/later-b";
		await flush();
		opened.shift().success({ data: { ID: "later-b", Read: true, MediaURLs: [] } });
		await flush();
		assert.equal(app._instance.setupState.messagesList.find((item) => item.ID === "later-b").MediaCount, 0);
		assert.equal(app._instance.setupState.mediaRefreshFailed, false);
	} finally {
		app.unmount();
		opened.length = 0;
	}
}

async function standalone() {
	const events = bus();
	const calls = [];
	let fail = false;
	let delay = null;
	let urls = ["https://example.test/remaining"];
	axios.defaults.adapter = async (config) => {
		calls.push(config);
		if (fail) {
			fail = false;
			throw new Error("synthetic fetch failure");
		}
		if (delay)
			return await new Promise((resolve) => {
				delay.resolve = () => resolve(ok(config, { ID: "a", MediaURLs: ["old"] }));
			});
		const id = decodeURIComponent(config.url.split("/").pop());
		return ok(config, { ID: id, MediaURLs: id === "a" ? [...urls] : [] });
	};
	const app = renderer.createApp(component("server/ui-src/views/SMSMessageView.vue"));
	app.provide("eventBus", events);
	app.mount(node());
	assert.equal(opened.length, 1);
	// An update arriving while the first, potentially stale detail is loading must be refreshed afterwards.
	events.emit("sms_update", { ID: "a", MediaChanged: true });
	opened.shift().success({ data: { ID: "a", Read: true, Body: "keep", MediaURLs: ["old", "other"] } });
	await flush();
	let state = app._instance.setupState;
	assert.deepEqual(state.message.MediaURLs, urls);
	assert.equal(state.message.Body, "keep");
	assert.equal(state.messagesList.find((item) => item.ID === "a").MediaCount, 1);
	// A different visible item also receives a refreshed count.
	events.emit("sms_update", { ID: "b", MediaChanged: true });
	await flush();
	assert.equal(state.messagesList.find((item) => item.ID === "b").MediaCount, 0);
	assert.equal(global.__smsStore.messages.find((item) => item.ID === "b").MediaCount, 0);
	// A failed refresh is visible and retryable.
	fail = true;
	events.emit("sms_update", { ID: "a", MediaChanged: true });
	await flush();
	assert.equal(state.mediaRefreshFailed, true);
	urls = [];
	state.retryMediaRefresh();
	await flush();
	assert.equal(state.mediaRefreshFailed, false);
	assert.deepEqual(state.message.MediaURLs, []);
	// Route changes abort old work and a delayed response cannot overwrite the new detail.
	delay = {};
	events.emit("sms_update", { ID: "a", MediaChanged: true });
	await flush();
	const oldSignal = calls.at(-1).signal;
	global.__route.params.id = "b";
	global.__route.fullPath = "/sms/view/b";
	await flush();
	assert.equal(oldSignal.aborted, true);
	opened.shift().success({ data: { ID: "b", Read: true, MediaURLs: ["new"] } });
	delay.resolve();
	delay = null;
	await flush();
	state = app._instance.setupState;
	assert.equal(state.message.ID, "b");
	assert.deepEqual(state.message.MediaURLs, ["new"]);
	app.unmount();
}

async function standaloneList() {
	global.__route.fullPath = "/sms";
	global.__pagination.start = 0;
	global.__smsStore.messages = [{ ID: "a", MediaCount: 2 }];
	const events = bus();
	let fail = false;
	let delay = null;
	const calls = [];
	axios.defaults.adapter = async (config) => {
		calls.push(config);
		if (fail) {
			fail = false;
			throw new Error("synthetic list failure");
		}
		if (delay)
			return await new Promise((resolve) => {
				delay.resolve = () => resolve(ok(config, { messages: [{ ID: "a", MediaCount: 2 }] }));
			});
		return ok(config, { messages: [{ ID: "a", MediaCount: 1 }] });
	};
	const app = renderer.createApp(component("server/ui-src/views/SMSMailboxView.vue"));
	app.provide("eventBus", events);
	app.mount(node());
	await flush();
	const state = app._instance.setupState;
	events.emit("sms_update", { ID: "a", MediaChanged: true });
	await flush();
	assert.equal(global.__smsStore.messages[0].MediaCount, 1);
	fail = true;
	events.emit("sms_update", { ID: "a", MediaChanged: true });
	await flush();
	assert.equal(state.mediaRefreshFailed, true);
	state.mediaRefresh.request();
	await flush();
	assert.equal(state.mediaRefreshFailed, false);
	delay = {};
	events.emit("sms_update", { ID: "a", MediaChanged: true });
	await flush();
	const oldSignal = calls.at(-1).signal;
	global.__route.fullPath = "/sms?start=20";
	await flush();
	assert.equal(oldSignal.aborted, true);
	delay.resolve();
	delay = null;
	await flush();
	assert.equal(global.__smsStore.messages[0].MediaCount, 1);
	app.unmount();
}

async function scoped() {
	const environment = vue.reactive({ id: "env-a" });
	const calls = [];
	let detail = { ID: "a", MediaURLs: ["after"] };
	let fail = false;
	let delay = null;
	axios.defaults.adapter = async (config) => {
		calls.push(config);
		if (config.url.endsWith("/ai")) return ok(config, { enabled: false, providers: [] });
		if (config.url.endsWith("/messages")) return ok(config, { messages: [], total: 0 });
		if (fail) {
			fail = false;
			throw new Error("synthetic fetch failure");
		}
		if (delay)
			return await new Promise((resolve) => {
				delay.resolve = () => resolve(ok(config, { ID: "a", MediaURLs: ["old"] }));
			});
		return ok(config, { ...detail });
	};
	const app = renderer.createApp(component("server/ui-src/components/ProjectInbox.vue"), {
		environment,
		canDelete: true,
		canManageAi: false,
		integrationRoute: {},
	});
	app.mount(node());
	await flush();
	const state = app._instance.setupState;
	state.detailKind = "sms";
	state.kind = "sms";
	state.detail = { ID: "a", Body: "keep", MediaURLs: ["before"] };
	state.items = [{ ID: "a", MediaCount: 2 }];
	state.refreshFromLive();
	await flush();
	assert.deepEqual(state.detail.MediaURLs, ["after"]);
	assert.equal(state.detail.Body, "keep");
	assert.equal(state.items[0].MediaCount, 1);
	assert.equal(state.newActivity, true);
	// Repeated signals coalesce while one fetch is in flight.
	delay = {};
	state.refreshFromLive();
	await flush();
	const first = calls.at(-1);
	state.refreshFromLive();
	state.refreshFromLive();
	detail = { ID: "a", MediaURLs: [] };
	const release = delay.resolve;
	delay = null;
	release();
	await flush();
	assert.deepEqual(state.detail.MediaURLs, []);
	assert.equal(calls.filter((call) => call.url.endsWith("/sms/a")).length, 3);
	// A failed fetch retains the manual activity fallback and offers retry.
	fail = true;
	state.refreshFromLive();
	await flush();
	assert.equal(state.smsMediaRefreshFailed, true);
	state.smsMediaRefresh.request();
	await flush();
	assert.equal(state.smsMediaRefreshFailed, false);
	// If a signal arrives while opening an SMS, refetch after the old response is applied.
	delay = {};
	const opening = state.show({ ID: "a", _kind: "sms" });
	await flush();
	state.refreshFromLive();
	detail = { ID: "a", MediaURLs: ["fresh"] };
	const openRelease = delay.resolve;
	delay = null;
	openRelease();
	await opening;
	await flush();
	assert.deepEqual(state.detail.MediaURLs, ["fresh"]);
	// Environment changes cancel the old response, without applying it to the new scope.
	delay = {};
	state.refreshFromLive();
	await flush();
	const oldSignal = calls.at(-1).signal;
	environment.id = "env-b";
	await flush();
	assert.equal(oldSignal.aborted, true);
	delay.resolve();
	delay = null;
	await flush();
	assert.equal(state.detail, null);
	app.unmount();
	assert.equal(first.signal.aborted, false);
}

(async () => {
	try {
		if (process.argv[2] === "list-race") return await listLoadRace();
		if (process.argv[2] === "sidebar-race") return await sidebarLoadRace();
		if (process.argv[2] === "sidebar-navigation-race") return await sidebarNavigationRace();
		if (process.argv[2] === "later-page-race") return await laterPageNavigationRace();
		await standalone();
		await standaloneList();
		await scoped();
		await listLoadRace();
		await sidebarLoadRace();
		await sidebarNavigationRace();
		await sidebarNavigationRace(true);
		await laterPageNavigationRace();
		await laterPageNavigationRace(true);
		await laterPageFailedRefreshNavigation();
		console.log("PASS: synthetic SMS media live updates, coalescing, stale-route guards and retry");
	} finally {
		fs.rmSync(temporary, { recursive: true, force: true });
	}
})().catch((error) => {
	console.error(error);
	process.exitCode = 1;
});
