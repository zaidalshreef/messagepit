import { createRouter, createWebHistory } from "vue-router";
import MailboxView from "../views/MailboxView.vue";
import MessageView from "../views/MessageView.vue";
import NotFoundView from "../views/NotFoundView.vue";
import SearchView from "../views/SearchView.vue";
import SMSMailboxView from "../views/SMSMailboxView.vue";
import SMSMessageView from "../views/SMSMessageView.vue";
import SMSSearchView from "../views/SMSSearchView.vue";
import WebhooksView from "../views/WebhooksView.vue";
import WebhookView from "../views/WebhookView.vue";
import WebhooksSearchView from "../views/WebhooksSearchView.vue";
import GroupsView from "../views/GroupsView.vue";
import ProjectsView from "../views/ProjectsView.vue";
import ProjectSettingsView from "../views/ProjectSettingsView.vue";
import WorkspaceView from "../views/WorkspaceView.vue";
import WorkspaceSettingsView from "../views/WorkspaceSettingsView.vue";
import AccountsView from "../views/AccountsView.vue";
import AIProvidersView from "../views/AIProvidersView.vue";

const d = document.getElementById("app");
const sharedWorkspace = d?.dataset.sharedAuth === "true";
let webroot = "/";
if (d) {
	webroot = d.dataset.webroot;
}

function projectChannel(channel) {
	return () => ({ path: "/projects", query: { channel } });
}

// paths are relative to webroot
const router = createRouter({
	history: createWebHistory(webroot),
	routes: [
		{
			path: "/",
			...(sharedWorkspace ? { redirect: projectChannel("email") } : { component: MailboxView }),
		},
		{
			path: "/mailbox",
			...(sharedWorkspace ? { redirect: projectChannel("email") } : { component: MailboxView }),
		},
		{
			path: "/search",
			...(sharedWorkspace ? { redirect: projectChannel("email") } : { component: SearchView }),
		},
		{
			path: "/view/:id",
			...(sharedWorkspace ? { redirect: projectChannel("email") } : { component: MessageView }),
		},
		{
			path: "/sms",
			...(sharedWorkspace ? { redirect: projectChannel("sms") } : { component: SMSMailboxView }),
		},
		{
			path: "/sms/search",
			...(sharedWorkspace ? { redirect: projectChannel("sms") } : { component: SMSSearchView }),
		},
		{
			path: "/sms/view/:id",
			...(sharedWorkspace ? { redirect: projectChannel("sms") } : { component: SMSMessageView }),
		},
		{
			path: "/webhooks",
			...(sharedWorkspace ? { redirect: projectChannel("webhooks") } : { component: WebhooksView }),
		},
		{
			path: "/webhooks/search",
			...(sharedWorkspace ? { redirect: projectChannel("webhooks") } : { component: WebhooksSearchView }),
		},
		{
			path: "/webhooks/view/:id",
			...(sharedWorkspace ? { redirect: projectChannel("webhooks") } : { component: WebhookView }),
		},
		{
			path: "/groups",
			component: GroupsView,
		},
		{
			path: "/projects",
			component: ProjectsView,
		},
		{
			path: "/workspace",
			component: WorkspaceView,
		},
		{
			path: "/settings",
			component: WorkspaceSettingsView,
		},
		{
			path: "/settings/projects",
			component: ProjectSettingsView,
		},
		{
			path: "/settings/accounts",
			component: AccountsView,
		},
		{
			path: "/settings/ai",
			component: AIProvidersView,
		},
		{
			path: "/:pathMatch(.*)*",
			name: "NotFound",
			component: NotFoundView,
		},
	],
});

export default router;
