<script setup>
import { computed } from "vue";
import About from "./AppAbout.vue";
import AjaxLoader from "./AjaxLoader.vue";
import DevLabBrand from "./DevLabBrand.vue";
import { mailbox } from "../stores/mailbox";
import { smsStore } from "../stores/sms";
import { webhooksStore } from "../stores/webhooks";
import { locale, t } from "../stores/locale";
import { workspaceSelection } from "../stores/workspace";

const sharedAuthEnabled = document.getElementById("app")?.dataset.sharedAuth === "true";
const mailboxAccess = document.getElementById("app")?.dataset.mailboxAccess !== "false";

const props = defineProps({
	activeTab: { type: String, default: "" },
	offcanvasId: { type: String, required: true },
	offcanvasTitle: { type: String, default: "MIM DevLab" },
	brandTo: { type: String, default: "/" },
	showSidebar: { type: Boolean, default: true },
	loading: { type: Number, default: 0 },
});

defineEmits(["brand-click"]);

const currentPage = computed(() =>
	t(
		{
			overview: "Projects",
			projects: "Inbox",
			settings: "Settings",
			email: "Email",
			sms: "SMS",
			webhooks: "Webhooks",
		}[props.activeTab] || "Developer workspace",
	),
);
const inboxLink = computed(() => {
	const query = {};
	if (workspaceSelection.groupID) query.group = workspaceSelection.groupID;
	if (workspaceSelection.projectID) query.project = workspaceSelection.projectID;
	if (workspaceSelection.environmentID) query.environment = workspaceSelection.environmentID;
	return { path: "/projects", query };
});

function formatNumber(nr) {
	return new Intl.NumberFormat(locale.value === "ar" ? "ar-SA" : undefined).format(nr);
}
</script>

<template>
	<div class="devlab-shell">
		<a class="devlab-skip-link" href="#devlab-content">{{ t("Skip to content") }}</a>
		<aside class="devlab-rail d-print-none">
			<DevLabBrand
				:to="sharedAuthEnabled ? '/workspace' : mailboxAccess ? brandTo : '/projects'"
				@click="$emit('brand-click')"
			/>
			<nav v-if="activeTab" class="devlab-nav" :aria-label="t('Main navigation')">
				<span v-if="sharedAuthEnabled" class="devlab-nav-section">{{ t("Workspace") }}</span>
				<RouterLink
					v-if="sharedAuthEnabled"
					to="/workspace"
					class="devlab-nav-link"
					:class="{ active: activeTab === 'overview' }"
					:aria-current="activeTab === 'overview' ? 'page' : undefined"
				>
					<i class="bi bi-grid-1x2" aria-hidden="true"></i><span>{{ t("Projects") }}</span>
				</RouterLink>
				<RouterLink
					v-if="sharedAuthEnabled"
					:to="inboxLink"
					class="devlab-nav-link"
					:class="{ active: activeTab === 'projects' }"
					:aria-current="activeTab === 'projects' ? 'page' : undefined"
				>
					<i class="bi bi-inbox" aria-hidden="true"></i><span>{{ t("Inbox") }}</span>
				</RouterLink>
				<RouterLink
					v-if="sharedAuthEnabled"
					to="/settings"
					class="devlab-nav-link"
					:class="{ active: ['settings', 'email', 'sms', 'webhooks'].includes(activeTab) }"
					:aria-current="activeTab === 'settings' ? 'page' : undefined"
				>
					<i class="bi bi-sliders" aria-hidden="true"></i><span>{{ t("Settings") }}</span>
				</RouterLink>
				<span v-if="mailboxAccess && !sharedAuthEnabled" class="devlab-nav-section">{{ t("Capture") }}</span>
				<RouterLink
					v-if="mailboxAccess && !sharedAuthEnabled"
					to="/"
					class="devlab-nav-link"
					:class="{ active: activeTab === 'email' }"
					:aria-current="activeTab === 'email' ? 'page' : undefined"
				>
					<i class="bi bi-envelope" aria-hidden="true"></i><span>{{ t("Email") }}</span>
					<span v-if="mailbox.unread" class="devlab-count">{{ formatNumber(mailbox.unread) }}</span>
				</RouterLink>
				<RouterLink
					v-if="mailboxAccess && !sharedAuthEnabled"
					to="/sms"
					class="devlab-nav-link"
					:class="{ active: activeTab === 'sms' }"
					:aria-current="activeTab === 'sms' ? 'page' : undefined"
				>
					<i class="bi bi-chat-left-text" aria-hidden="true"></i><span>{{ t("SMS") }}</span>
					<span v-if="smsStore.unread" class="devlab-count">{{ formatNumber(smsStore.unread) }}</span>
				</RouterLink>
				<RouterLink
					v-if="mailboxAccess && !sharedAuthEnabled"
					to="/webhooks"
					class="devlab-nav-link"
					:class="{ active: activeTab === 'webhooks' }"
					:aria-current="activeTab === 'webhooks' ? 'page' : undefined"
				>
					<i class="bi bi-arrow-left-right" aria-hidden="true"></i><span>{{ t("Webhooks") }}</span>
					<span v-if="webhooksStore.unread" class="devlab-count">{{
						formatNumber(webhooksStore.unread)
					}}</span>
				</RouterLink>
			</nav>
			<div class="devlab-rail-footer"><span aria-hidden="true"></span>{{ t("Developer workspace") }}</div>
		</aside>

		<div class="devlab-main">
			<header class="devlab-topbar d-print-none">
				<div class="devlab-topbar-context">
					<button
						v-if="showSidebar"
						class="btn devlab-sidebar-toggle d-md-none"
						type="button"
						data-bs-toggle="offcanvas"
						:data-bs-target="'#' + offcanvasId"
						:aria-controls="offcanvasId"
						:aria-label="t('Open mailbox menu')"
					>
						<i class="bi bi-list" aria-hidden="true"></i>
					</button>
					<span class="devlab-breadcrumb"
						><span>MIM DevLab</span><i class="bi bi-chevron-right" aria-hidden="true"></i
						><strong>{{ currentPage }}</strong></span
					>
				</div>
				<div
					v-if="$slots.search"
					class="devlab-header-search"
					:lang="locale === 'ar' ? 'en' : undefined"
					:dir="locale === 'ar' ? 'ltr' : undefined"
				>
					<slot name="search" />
				</div>
				<div class="devlab-header-actions"><About navbar /></div>
			</header>

			<div
				v-if="showSidebar"
				:id="offcanvasId"
				class="offcanvas-md offcanvas-start d-md-none"
				:lang="locale === 'ar' ? 'en' : undefined"
				:dir="locale === 'ar' ? 'ltr' : undefined"
				data-bs-scroll="true"
				tabindex="-1"
				:aria-labelledby="offcanvasId + 'Label'"
			>
				<div class="offcanvas-header">
					<h5 :id="offcanvasId + 'Label'" class="offcanvas-title">{{ offcanvasTitle }}</h5>
					<button
						type="button"
						class="btn-close"
						data-bs-dismiss="offcanvas"
						:data-bs-target="'#' + offcanvasId"
						:aria-label="t('Close')"
					></button>
				</div>
				<div class="offcanvas-body pb-0">
					<div class="d-flex flex-column h-100">
						<div class="flex-grow-1 overflow-y-auto me-n3 pe-3"><slot name="sidebar" /></div>
					</div>
				</div>
			</div>

			<div
				id="devlab-content"
				class="row flex-fill"
				style="min-height: 0"
				tabindex="-1"
				:lang="locale === 'ar' && ['email', 'sms', 'webhooks'].includes(activeTab) ? 'en' : undefined"
				:dir="locale === 'ar' && ['email', 'sms', 'webhooks'].includes(activeTab) ? 'ltr' : undefined"
			>
				<div
					v-if="showSidebar"
					class="devlab-mail-sidebar d-none d-md-flex h-100 col-xl-2 col-md-3 flex-column"
				>
					<div class="flex-grow-1 overflow-y-auto me-n3 pe-3"><slot name="sidebar" /></div>
				</div>
				<div
					class="d-flex flex-column mh-100 ps-0 ps-md-2 pe-0"
					:class="showSidebar ? 'col-xl-10 col-md-9' : 'col-12'"
				>
					<slot />
				</div>
			</div>
		</div>
	</div>
	<div :lang="locale === 'ar' ? 'en' : undefined" :dir="locale === 'ar' ? 'ltr' : undefined">
		<slot name="modals" /><About modals />
	</div>
	<AjaxLoader :loading="loading" />
</template>
