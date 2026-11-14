// Run only in the isolated disposable workspace created by the verifier.
const assert = require("node:assert/strict");
const path = require("node:path");

if (process.env.DEVLAB_EMAIL_TRACKING_FIXTURE !== "1") throw new Error("Use a disposable, network-isolated workspace.");
const sdk = path.join("/sdk", "node_modules", "@sendgrid", "mail");
assert.equal(require(path.join(sdk, "package.json")).version, "8.1.6");
const mail = require(sdk);
const { Client } = require("/sdk/node_modules/@sendgrid/client");
const origin = "http://127.0.0.1:8025";
const captureOrigin = "http://127.0.0.1:8100";
const client = new Client();
client.setApiKey("SG.synthetic-email-footer-key");
client.setDefaultRequest("baseUrl", captureOrigin + "/");
const request = client.request.bind(client);
client.request = (options, ...args) => {
  const target = new URL(options.url, client.defaultRequest.baseUrl);
  assert.equal(target.origin, captureOrigin);
  assert.equal(target.pathname, "/v3/mail/send");
  assert.equal(options.method, "POST");
  return request(options, ...args);
};
mail.setClient(client);

async function main() {
  for (let attempt = 0; ; attempt++) {
    try { if ((await fetch(origin + "/readyz")).ok) break; } catch {}
    if (attempt >= 120) throw new Error("Disposable workspace did not become ready");
    await new Promise((resolve) => setTimeout(resolve, 250));
  }
  const message = {
    from: "sender@example.test", to: "recipient@example.test", subject: "Synthetic SDK tracking",
    html: '<a href="https://example.test/path">Link</a>',
    trackingSettings: { openTracking: { enable: true }, clickTracking: { enable: false, enableText: true } },
  };
  assert.equal((await mail.send(message))[0].statusCode, 202);
  let list = await (await fetch(origin + "/api/v1/messages")).json();
  assert.equal(list.messages.length, 1);
  const capture = await (await fetch(origin + "/api/v1/message/" + list.messages[0].ID)).json();
  assert.deepEqual(capture.Tracking, { opens: true, clicks: false, text_clicks: true });
  assert.equal(capture.HTML.trim(), message.html);
  message.trackingSettings = { clickTracking: { enableText: false } };
  assert.equal((await mail.send(message))[0].statusCode, 202);
  list = await (await fetch(origin + "/api/v1/messages")).json();
  assert.equal(list.messages.length, 2);
  const latest = await Promise.all(list.messages.map(async (item) => (await fetch(origin + "/api/v1/message/" + item.ID)).json()));
  assert(latest.some((item) => JSON.stringify(item.Tracking) === JSON.stringify({ text_clicks: false })));
  console.log("PASS: local SDK explicit and partial tracking settings and unchanged HTML");
}

main().catch((error) => { console.error(error.message); process.exitCode = 1; });
