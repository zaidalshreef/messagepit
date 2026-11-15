// Run only in the disposable SMS UI verifier; the settings API is synthetic.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { parse, compileScript } = require("@vue/compiler-sfc");
const { transformSync } = require("esbuild");

if (process.env.DEVLAB_SMS_SCHEDULE_UI_FIXTURE !== "1") throw new Error("Use the disposable UI verifier.");
const listeners = new Map();
let confirmation = false;
global.window = {
	addEventListener: (name, fn) => listeners.set(name, fn),
	removeEventListener: (name) => listeners.delete(name),
	confirm: () => confirmation,
};
global.Document = class {};
global.ShadowRoot = class {};
const vue = require("vue");
const axios = require("axios");
const { createRenderer, h, nextTick, ref } = vue;
const temporary = fs.mkdtempSync(path.join(os.tmpdir(), "devlab-sms-settings-"));
const stub = (name, contents) => {
	const file = path.join(temporary, name + ".cjs");
	fs.writeFileSync(file, contents);
	return file;
};
const common = stub("common", "exports.useCommon = () => ({ resolve: (path) => path });");
const router = stub("router", "exports.onBeforeRouteLeave = (guard) => { global.__queueRouteGuard = guard; };");
const locale = stub("locale", "exports.t = (text) => text;");
const session = stub(
	"session",
	`const { ref } = require(${JSON.stringify(require.resolve("vue"))});
exports.signedOut = ref(false); exports.signOutPending = ref(false); exports.signOutUnknown = ref(false);
exports.suppressSignOutUnload = () => false;`,
);
const source = path.resolve("server/ui-src/components/EnvironmentSMSQueueSettings.vue");
const parsed = parse(fs.readFileSync(source, "utf8"), { filename: source });
assert.equal(parsed.errors.length, 0);
const compiled = compileScript(parsed.descriptor, { id: "sms-queue-settings", inlineTemplate: true })
	.content.replaceAll('"vue"', JSON.stringify(require.resolve("vue")))
	.replaceAll('"axios"', JSON.stringify(require.resolve("axios")))
	.replaceAll('"vue-router"', JSON.stringify(router))
	.replaceAll('"../composables/useCommon"', JSON.stringify(common))
	.replaceAll('"../stores/locale"', JSON.stringify(locale))
	.replaceAll('"../stores/session"', JSON.stringify(session));
const moduleFile = stub("component", transformSync(compiled, { format: "cjs", loader: "js" }).code);
const component = require(moduleFile).default;

function element(type, text = "") {
	return {
		type,
		text,
		props: {},
		children: [],
		parent: null,
		value: "",
		handlers: {},
		addEventListener(name, handler) {
			this.handlers[name] = handler;
		},
		removeEventListener(name) {
			delete this.handlers[name];
		},
		setAttribute(name, value) {
			this.props[name] = value;
		},
		removeAttribute(name) {
			delete this.props[name];
		},
		closest() {
			return null;
		},
		getRootNode() {
			return {};
		},
	};
}
const renderer = createRenderer({
	createElement: (type) => element(type),
	createText: (text) => element("#text", text),
	createComment: (text) => element("#comment", text),
	setText: (node, text) => {
		node.text = text;
	},
	setElementText: (node, text) => {
		node.text = text;
		node.children = [];
	},
	parentNode: (node) => node.parent,
	nextSibling: (node) => node.parent?.children[node.parent.children.indexOf(node) + 1] || null,
	insert(node, parent, anchor) {
		if (node.parent) {
			const old = node.parent.children.indexOf(node);
			if (old >= 0) node.parent.children.splice(old, 1);
		}
		node.parent = parent;
		const position = anchor ? parent.children.indexOf(anchor) : -1;
		parent.children.splice(position < 0 ? parent.children.length : position, 0, node);
	},
	remove(node) {
		if (!node.parent) return;
		const position = node.parent.children.indexOf(node);
		if (position >= 0) node.parent.children.splice(position, 1);
		node.parent = null;
	},
	patchProp: (node, name, _old, value) => {
		node.props[name] = value;
	},
});
function all(node) {
	return [node, ...node.children.flatMap(all)];
}
function text(node) {
	return node.text + node.children.map(text).join("");
}
function find(node, predicate) {
	const match = all(node).find(predicate);
	assert.ok(match, "Expected rendered element was not found");
	return match;
}
const flush = async () => {
	await new Promise(setImmediate);
	await nextTick();
};
function type(input, value) {
	input.value = value;
	input.handlers.input({ target: input });
}
function submit(root) {
	find(root, (node) => node.type === "form").props.onSubmit({ preventDefault() {} });
}

async function main() {
	const records = {
		"fixture-a": { revision: "0", hold_seconds: 0, default_validity_seconds: 0 },
		"fixture-b": { revision: "0", hold_seconds: 0, default_validity_seconds: 0 },
	};
	const calls = [];
	let conflict = false;
	let delaySave = false;
	let delayed;
	axios.defaults.adapter = async (config) => {
		const id = decodeURIComponent(config.url.split("/")[4]);
		const method = config.method.toUpperCase();
		const body = config.data ? JSON.parse(config.data) : null;
		calls.push({ id, method, body, timeout: config.timeout });
		if (method === "GET") return { data: { ...records[id] }, status: 200, headers: {}, config };
		if (conflict) {
			conflict = false;
			throw Object.assign(new Error("conflict"), { response: { status: 409 } });
		}
		assert.equal(body.revision, records[id].revision);
		const result = { ...body, revision: `r${calls.length}` };
		if (delaySave) {
			delaySave = false;
			return await new Promise((resolve) => {
				delayed = () => {
					records[id] = result; // The server can commit after client cancellation.
					resolve({ data: result, status: 200, headers: {}, config });
				};
			});
		}
		records[id] = result;
		return { data: result, status: 200, headers: {}, config };
	};
	const environment = ref({ id: "fixture-a" });
	const allowed = ref(false);
	const root = element("root");
	const app = renderer.createApp({
		render: () => h(component, { environment: environment.value, canManage: allowed.value }),
	});
	app.mount(root);
	await flush();
	assert.match(text(root), /Ask a workspace administrator/);
	assert.equal(calls.length, 0, "A project-only administrator requested managed settings");
	allowed.value = true;
	await flush();
	const input = (id) => find(root, (node) => node.props.id === id);
	assert.equal(input("sms-queue-hold").value, 0);
	type(input("sms-queue-hold"), "5");
	type(input("sms-queue-validity"), "2");
	await flush();
	assert.equal(global.__queueRouteGuard(), false, "A canceled draft confirmation left the page");
	confirmation = true;
	assert.equal(global.__queueRouteGuard(), true, "A confirmed draft could not leave");
	submit(root);
	await flush();
	const saved = calls.find((call) => call.method === "PUT");
	assert.deepEqual(saved.body, { revision: "0", hold_seconds: 5, default_validity_seconds: 2 });
	assert.equal(saved.timeout, 10000);
	assert.match(text(root), /SMS queue settings saved for new messages/);
	conflict = true;
	type(input("sms-queue-hold"), "6");
	await flush();
	submit(root);
	await flush();
	assert.match(text(root), /changed elsewhere/);
	assert.equal(input("sms-queue-hold").props.disabled, true);
	find(root, (node) => node.type === "button" && text(node).includes("Reload saved settings")).props.onClick();
	await flush();
	assert.equal(input("sms-queue-hold").value, 5);
	delaySave = true;
	type(input("sms-queue-hold"), "9");
	await flush();
	submit(root);
	await flush();
	assert.equal(global.__queueRouteGuard(), false, "An in-flight save did not block navigation");
	environment.value = { id: "fixture-b" }; // A forced scope change can still abort an accepted request.
	await flush();
	assert.equal(input("sms-queue-hold").value, 0);
	delayed();
	await flush();
	assert.equal(input("sms-queue-hold").value, 0, "A stale save changed the new environment");
	environment.value = { id: "fixture-a" };
	await flush();
	assert.match(text(root), /An interrupted SMS queue save may have been applied/);
	assert.equal(input("sms-queue-hold").props.disabled, true);
	find(root, (node) => node.type === "button" && text(node).includes("Reload saved settings")).props.onClick();
	await flush();
	assert.equal(input("sms-queue-hold").value, 9);
	assert.match(text(root), /An earlier save may still finish/);
	app.unmount();
	console.log("PASS: SMS settings permissions, revisions, draft guard, interrupted save and recovery");
}
main()
	.catch((error) => {
		console.error(error.stack || error.message);
		process.exitCode = 1;
	})
	.finally(() => fs.rmSync(temporary, { recursive: true }));
