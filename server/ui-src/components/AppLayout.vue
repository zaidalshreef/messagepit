<script setup>
import About from "./AppAbout.vue";
import AjaxLoader from "./AjaxLoader.vue";
import DevLabBrand from "./DevLabBrand.vue";
import { mailbox } from "../stores/mailbox";
import { smsStore } from "../stores/sms";
import { webhooksStore } from "../stores/webhooks";
import { locale, t } from "../stores/locale";

const sharedAuthEnabled = document.getElementById("app")?.dataset.sharedAuth === "true";
const mailboxAccess = document.getElementById("app")?.dataset.mailboxAccess !== "false";

defineProps({
	activeTab: { type: String, default: "" },
	offcanvasId: { type: String, required: true },
	offcanvasTitle: { type: String, default: "MIM DevLab" },
	brandTo: { type: String, default: "/" },
	showSidebar: { type: Boolean, default: true },
	loading: { type: Number, default: 0 },
});

defineEmits(["brand-click"]);

function formatNumber(nr) {
	return new Intl.NumberFormat(locale.value === "ar" ? "ar-SA" : undefined).format(nr);
}
</script>

<template>
	<header class="devlab-header flex-shrink-0 d-print-none">
		<a class="devlab-skip-link" href="#devlab-content">{{ t("Skip to content") }}</a>
		<div class="devlab-header-main">
			<DevLabBrand :to="mailboxAccess ? brandTo : '/projects'" @click="$emit('brand-click')" />
			<div class="devlab-header-actions">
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
				<About navbar />
			</div>
		</div>
		<div class="devlab-nav-row">
			<nav v-if="activeTab" class="devlab-nav" :aria-label="t('Main navigation')">
				<RouterLink
					v-if="sharedAuthEnabled"
					to="/projects"
					class="devlab-nav-link"
					:class="{ active: activeTab === 'projects' }"
				>
					<i class="bi bi-grid" aria-hidden="true"></i><span>{{ t("Projects") }}</span>
				</RouterLink>
				<RouterLink
					v-if="sharedAuthEnabled"
					to="/groups"
					class="devlab-nav-link"
					:class="{ active: activeTab === 'groups' }"
				>
					<i class="bi bi-people" aria-hidden="true"></i><span>{{ t("Groups") }}</span>
				</RouterLink>
				<span v-if="sharedAuthEnabled && mailboxAccess" class="devlab-nav-divider" aria-hidden="true"></span>
				<RouterLink
					v-if="mailboxAccess"
					to="/"
					class="devlab-nav-link"
					:class="{ active: activeTab === 'email' }"
				>
					<i class="bi bi-envelope" aria-hidden="true"></i><span>{{ t("Email") }}</span>
					<span v-if="mailbox.unread" class="devlab-count">{{ formatNumber(mailbox.unread) }}</span>
				</RouterLink>
				<RouterLink
					v-if="mailboxAccess"
					to="/sms"
					class="devlab-nav-link"
					:class="{ active: activeTab === 'sms' }"
				>
					<i class="bi bi-chat-left-text" aria-hidden="true"></i><span>{{ t("SMS") }}</span>
					<span v-if="smsStore.unread" class="devlab-count">{{ formatNumber(smsStore.unread) }}</span>
				</RouterLink>
				<RouterLink
					v-if="mailboxAccess"
					to="/webhooks"
					class="devlab-nav-link"
					:class="{ active: activeTab === 'webhooks' }"
				>
					<i class="bi bi-arrow-left-right" aria-hidden="true"></i><span>{{ t("Webhooks") }}</span>
					<span v-if="webhooksStore.unread" class="devlab-count">{{
						formatNumber(webhooksStore.unread)
					}}</span>
				</RouterLink>
			</nav>
			<div
				v-if="$slots.search"
				class="devlab-header-search"
				:lang="locale === 'ar' ? 'en' : undefined"
				:dir="locale === 'ar' ? 'ltr' : undefined"
			>
				<slot name="search" />
			</div>
		</div>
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
				aria-label="Close"
			></button>
		</div>
		<div class="offcanvas-body pb-0">
			<div class="d-flex flex-column h-100">
				<div class="flex-grow-1 overflow-y-auto me-n3 pe-3">
					<slot name="sidebar" />
				</div>
			</div>
		</div>
	</div>

	<div
		id="devlab-content"
		class="row flex-fill"
		style="min-height: 0"
		tabindex="-1"
		:lang="locale === 'ar' && !['projects', 'groups'].includes(activeTab) ? 'en' : undefined"
		:dir="locale === 'ar' && !['projects', 'groups'].includes(activeTab) ? 'ltr' : undefined"
	>
		<div v-if="showSidebar" class="d-none d-md-flex h-100 col-xl-2 col-md-3 flex-column">
			<div class="flex-grow-1 overflow-y-auto me-n3 pe-3">
				<slot name="sidebar" />
			</div>
		</div>
		<div class="d-flex flex-column mh-100 ps-0 ps-md-2 pe-0" :class="showSidebar ? 'col-xl-10 col-md-9' : 'col-12'">
			<slot />
		</div>
	</div>

	<div :lang="locale === 'ar' ? 'en' : undefined" :dir="locale === 'ar' ? 'ltr' : undefined">
		<slot name="modals" />
	</div>
	<div :lang="locale === 'ar' ? 'en' : undefined" :dir="locale === 'ar' ? 'ltr' : undefined"><About modals /></div>
	<AjaxLoader :loading="loading" />
</template>
