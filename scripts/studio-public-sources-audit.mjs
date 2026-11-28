/**
 * MIM API Studio verify-gate audit: public sources only, no proprietary RE.
 *
 *   1. Every feature-catalog row is `done` or `waived`.
 *   2. Every relative link in a catalog row resolves to a file.
 *   3. Every vendor-sourced row (postman | apidog | hoppscotch | both) reaches at
 *      least one public URL on that vendor's docs/product domain, through the row
 *      itself, a linked evidence doc, or a scrape-ledger row naming its ID.
 *   4. No line pairs reverse-engineering wording with a vendor name unless it is
 *      a prohibition ("no", "do not", "never", …).
 *
 * Usage: node scripts/studio-public-sources-audit.mjs [--json]
 * Exit code 1 when any check fails.
 */
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const self = fileURLToPath(import.meta.url);
const root = path.resolve(path.dirname(self), "..");
const sprints = path.join(root, "docs/sprints");
const catalogPath = path.join(sprints, "mim-api-studio-feature-catalog.md");
const planPath = path.join(sprints, "mim-api-studio-continuous-plan.md");

const VENDOR_URL = {
	postman: [/^([\w-]+\.)*postman\.com\//, /^github\.com\/postmanlabs\//],
	apidog: [/^([\w-]+\.)*apidog\.com\//],
	hoppscotch: [/^([\w-]+\.)*hoppscotch\.(io|com)\//, /^github\.com\/hoppscotch\//],
};
const VENDORS = Object.keys(VENDOR_URL);
const STATUSES = new Set(["done", "waived"]);
const ID_RE = /\bC-[A-Z]+(?:-[A-Z]+)*-\d+\b/g;
const URL_RE = /https?:\/\/[^\s)>\]"'`|]+/g;
const MD_LINK_RE = /\]\(([^)\s]+)\)/g;

const RE_TERM =
	/\b(decompil\w*|disassembl\w*|reverse[- ]engineer\w*|ghidra|jadx|frida|mitm(?:proxy)?|asar\s+extract)\b/i;
const VENDOR_NAME = /\b(postman|apidog|hoppscotch)\b/i;
const PROHIBITION = /\b(no|not|never|without|forbid\w*|prohibit\w*|waived?)\b|do\s+not|don['’]t/i;
const SCAN_DIRS = ["docs", "internal", "server", "cmd", "scripts", "examples", "companions"];
const SCAN_EXT = new Set([".md", ".go", ".mjs", ".js", ".ts", ".vue", ".sh", ".py", ".yml", ".yaml", ".html"]);
const SKIP_DIRS = new Set(["node_modules", "dist", ".git", "vendor", "testdata"]);

function cells(line) {
	return line
		.replaceAll("\\|", "\u0000")
		.split("|")
		.slice(1, -1)
		.map((c) => c.trim().replaceAll("\u0000", "|"));
}

function urls(text) {
	return (text.match(URL_RE) ?? []).map((u) => u.replace(/[.,;:]+$/, ""));
}

function hostPath(u) {
	try {
		const parsed = new URL(u);
		return parsed.host.toLowerCase() + parsed.pathname;
	} catch {
		return "";
	}
}

function vendorOf(u) {
	const hp = hostPath(u);
	return VENDORS.find((v) => VENDOR_URL[v].some((re) => re.test(hp))) ?? null;
}

function requiredVendors(source) {
	const tokens = source
		.toLowerCase()
		.split(/[^a-z-]+/)
		.filter(Boolean);
	if (tokens.includes("mim-only")) return { need: [], known: true };
	if (tokens.includes("both")) return { need: VENDORS, known: true, any: true };
	const need = tokens.filter((t) => VENDORS.includes(t));
	return { need, known: need.length > 0, any: true };
}

function ledgerUrlsById(planText) {
	const byId = new Map();
	for (const line of planText.split("\n")) {
		if (!line.startsWith("| ")) continue;
		const ids = line.match(ID_RE);
		if (!ids) continue;
		const found = urls(line);
		for (const id of ids) {
			const list = byId.get(id) ?? [];
			list.push(...found);
			byId.set(id, list);
		}
	}
	return byId;
}

function auditCatalog() {
	const catalog = fs.readFileSync(catalogPath, "utf8");
	const ledger = ledgerUrlsById(fs.readFileSync(planPath, "utf8"));
	const rows = [];
	const failures = [];
	catalog.split("\n").forEach((line, i) => {
		if (!line.startsWith("| C-")) return;
		const [id, , capability, source, status, notes = ""] = cells(line);
		const row = { id, line: i + 1, capability, source, status, channels: { row: 0, docs: 0, ledger: 0 } };
		rows.push(row);
		if (!STATUSES.has(status)) failures.push({ id, line: row.line, check: "status", detail: `status "${status}"` });

		const docUrls = [];
		for (const [, target] of notes.matchAll(MD_LINK_RE)) {
			if (/^https?:/.test(target) || target.startsWith("#")) continue;
			const file = path.resolve(sprints, target.split("#")[0]);
			if (!fs.existsSync(file)) {
				failures.push({ id, line: row.line, check: "link", detail: `missing ${target}` });
				continue;
			}
			if (file.endsWith(".md")) docUrls.push(...urls(fs.readFileSync(file, "utf8")));
		}

		const { need, known } = requiredVendors(source);
		if (!known) {
			failures.push({ id, line: row.line, check: "source", detail: `unknown source "${source}"` });
			return;
		}
		if (need.length === 0) return;
		const hits = (list) => list.filter((u) => need.includes(vendorOf(u)));
		row.channels = {
			row: hits(urls(notes)).length,
			docs: hits(docUrls).length,
			ledger: hits(ledger.get(id) ?? []).length,
		};
		if (row.channels.row + row.channels.docs + row.channels.ledger === 0) {
			failures.push({
				id,
				line: row.line,
				check: "citation",
				detail: `no public ${need.join("|")} URL for "${capability}"`,
			});
		}
	});
	return { rows, failures };
}

function* walk(dir) {
	for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
		if (SKIP_DIRS.has(entry.name)) continue;
		const full = path.join(dir, entry.name);
		if (entry.isDirectory()) yield* walk(full);
		else if (SCAN_EXT.has(path.extname(entry.name))) yield full;
	}
}

function auditReverseEngineering() {
	const violations = [];
	let policyLines = 0;
	for (const dir of SCAN_DIRS) {
		const base = path.join(root, dir);
		if (!fs.existsSync(base)) continue;
		for (const file of walk(base)) {
			if (file === self) continue;
			fs.readFileSync(file, "utf8")
				.split("\n")
				.forEach((text, i) => {
					if (!RE_TERM.test(text) || !VENDOR_NAME.test(text)) return;
					if (PROHIBITION.test(text)) {
						policyLines++;
						return;
					}
					violations.push({ file: path.relative(root, file), line: i + 1, text: text.trim().slice(0, 200) });
				});
		}
	}
	return { violations, policyLines };
}

const catalog = auditCatalog();
const re = auditReverseEngineering();
const vendorRows = catalog.rows.filter((r) => requiredVendors(r.source).need.length > 0);
const summary = {
	rows: catalog.rows.length,
	vendorRows: vendorRows.length,
	citedViaRow: vendorRows.filter((r) => r.channels.row > 0).length,
	citedViaDocs: vendorRows.filter((r) => r.channels.docs > 0).length,
	citedViaLedger: vendorRows.filter((r) => r.channels.ledger > 0).length,
	catalogFailures: catalog.failures.length,
	rePolicyLines: re.policyLines,
	reViolations: re.violations.length,
};

if (process.argv.includes("--json")) {
	console.log(JSON.stringify({ summary, failures: catalog.failures, reViolations: re.violations }, null, 2));
} else {
	console.log(`catalog rows: ${summary.rows} (vendor-sourced: ${summary.vendorRows})`);
	console.log(
		`vendor rows citing public URLs — row: ${summary.citedViaRow}, linked docs: ${summary.citedViaDocs}, scrape ledger: ${summary.citedViaLedger}`,
	);
	for (const f of catalog.failures) console.log(`FAIL ${f.check} ${f.id} (catalog line ${f.line}): ${f.detail}`);
	console.log(
		`reverse-engineering wording with a vendor name: ${summary.rePolicyLines} prohibition line(s), ${summary.reViolations} violation(s)`,
	);
	for (const v of re.violations) console.log(`FAIL re ${v.file}:${v.line}: ${v.text}`);
	console.log(
		summary.catalogFailures + summary.reViolations === 0
			? "PASS studio-public-sources-audit"
			: "FAIL studio-public-sources-audit",
	);
}
process.exit(summary.catalogFailures + summary.reViolations === 0 ? 0 : 1);
