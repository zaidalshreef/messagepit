const fs = require("fs");
const twilio = require(process.argv[2]);
const events = JSON.parse(fs.readFileSync(process.argv[3], "utf8"));
const key = "synthetic-inbound-signing-key";
if (events.length !== 2) throw new Error("Expected two synthetic incoming events");
for (const event of events) {
	if (!twilio.validateRequest(key, event.signature, event.url, event.params)) {
		throw new Error("The official SDK rejected a synthetic event signature");
	}
	if (twilio.validateRequest(key, event.signature, event.url, { ...event.params, Body: "tampered" })) {
		throw new Error("The official SDK accepted a modified event");
	}
}
console.log(
	`PASS: ${events.length} incoming signatures verified with Twilio Node SDK ${require(`${process.argv[2]}/package.json`).version}`,
);
