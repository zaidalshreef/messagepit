<script setup>
import { computed, onMounted, ref, watch } from "vue";
import {
	ArrowLeft,
	ArrowLeftRight,
	ChevronRight,
	GitBranch,
	Mail,
	Menu,
	MessageSquareText,
	PanelLeft,
	PanelLeftClose,
	SlidersHorizontal,
} from "lucide-vue-next";
import About from "./AppAbout.vue";
import AjaxLoader from "./AjaxLoader.vue";
import DevLabBrand from "./DevLabBrand.vue";
import WorkspaceContextSwitcher from "./WorkspaceContextSwitcher.vue";
import { Button } from "@/components/ui/button";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { mailbox } from "../stores/mailbox";
import { smsStore } from "../stores/sms";
import { webhooksStore } from "../stores/webhooks";
import { locale, t } from "../stores/locale";
import { workspaceSelection } from "../stores/workspace";

const sharedAuthEnabled = document.getElementById("app")?.dataset.sharedAuth === "true";
const mailboxAccess = document.getElementById("app")?.dataset.mailboxAccess !== "false";
const RAIL_COLLAPSED_KEY = "devlab-rail-collapsed";

const props = defineProps({
	activeTab: { type: String, default: "" },
	offcanvasId: { type: String, required: true },
	offcanvasTitle: { type: String, default: "MIM DevLab" },
	brandTo: { type: String, default: "/" },
	showSidebar: { type: Boolean, default: true },
	/** Legacy instance-wide mailbox/SMS/webhook routes only — never Project Inbox. */
	secondaryRoute: { type: Boolean, default: false },
	loading: { type: Number, default: 0 },
});

defineEmits(["brand-click"]);

const shellMode = computed(() => (sharedAuthEnabled ? "shared" : "standalone"));
const showSharedNav = computed(() => sharedAuthEnabled);
const showCaptureNav = computed(() => mailboxAccess && !sharedAuthEnabled);
const legacyChannelTab = computed(() => ["email", "sms", "webhooks"].includes(props.activeTab));
const secondaryMailboxRoute = computed(() => props.secondaryRoute && legacyChannelTab.value);
const railCollapsed = ref(false);

onMounted(() => {
	try {
		railCollapsed.value = localStorage.getItem(RAIL_COLLAPSED_KEY) === "1";
	} catch {
		railCollapsed.value = false;
	}
});

watch(railCollapsed, (collapsed) => {
	try {
		localStorage.setItem(RAIL_COLLAPSED_KEY, collapsed ? "1" : "0");
	} catch {
		/* ignore quota / private mode */
	}
});

function toggleRail() {
	railCollapsed.value = !railCollapsed.value;
}
/** Legacy list/search chrome follows document locale; message detail uses the same body-localized marker on its own view. */
const legacyBodyLocale = computed(() => (legacyChannelTab.value ? "body-localized" : undefined));
const settingsNavActive = computed(() => props.activeTab === "settings");
const currentPage = computed(() => {
	if (secondaryMailboxRoute.value) {
		return t(
			{
				email: "Instance-wide email",
				sms: "Instance-wide SMS",
				webhooks: "Instance-wide webhooks",
			}[props.activeTab] || "Instance-wide captures",
		);
	}
	return t(
		{
			overview: "Projects",
			projects: "Email",
			settings: "Settings",
			email: "Email",
			sms: "SMS",
			webhooks: "Webhooks",
			runs: "Test run",
		}[props.activeTab] || "Developer workspace",
	);
});
const secondaryChannelLabel = computed(() =>
	t(
		{
			email: "Email",
			sms: "SMS",
			webhooks: "Webhooks",
		}[props.activeTab] || "Captures",
	),
);
function captureLink(channel) {
	const query = { channel };
	if (workspaceSelection.groupID) query.group = workspaceSelection.groupID;
	if (workspaceSelection.projectID) query.project = workspaceSelection.projectID;
	if (workspaceSelection.environmentID) query.environment = workspaceSelection.environmentID;
	// Rail channel pages are inbox-only; drop tool views (scheduled/mocks/…).
	return { path: "/projects", query };
}
const emailLink = computed(() => captureLink("email"));
const smsLink = computed(() => captureLink("sms"));
const webhooksLink = computed(() => captureLink("webhooks"));
const runsLink = computed(() => captureLink("runs"));
const captureNavActive = computed(() => ["email", "sms", "webhooks", "runs", "projects"].includes(props.activeTab));

function formatNumber(nr) {
	return new Intl.NumberFormat(locale.value === "ar" ? "ar-SA" : undefined).format(nr);
}
</script>

<template>
	<div
		class="devlab-shell"
		:class="{'is-rail-collapsed': railCollapsed }"
		:data-shell-mode="shellMode"
		:data-shell-route-role="secondaryMailboxRoute ? 'secondary' : undefined"
		:data-rail-collapsed="railCollapsed ? 'true' : 'false'"
	>
		<a class="devlab-skip-link" href="#devlab-content">{{ t("Skip to content") }}</a>
		<aside
			id="devlab-rail-nav"
			class="devlab-rail print:hidden"
			:aria-label="t('Developer workspace')"
			:aria-hidden="railCollapsed ? 'true' : undefined"
			:inert="railCollapsed || undefined"
		>
			<div class="devlab-rail-brand" data-shell-brand-surface="rail">
				<DevLabBrand
					:to="sharedAuthEnabled ? emailLink : mailboxAccess ? brandTo : '/projects'"
					@click="$emit('brand-click')"
				/>
			</div>
			<nav v-if="activeTab" class="devlab-nav" :aria-label="t('Main navigation')">
				<p v-if="showSharedNav || showCaptureNav" class="devlab-nav-section">
					{{ showSharedNav ? t("Workspace") : t("Capture") }}
				</p>
				<ul v-if="showSharedNav" class="devlab-nav-list">
					<li>
						<RouterLink
							:to="emailLink"
							class="devlab-nav-link"
							:class="{active: activeTab === 'email' || activeTab === 'projects' || activeTab === 'overview',
							}"
							:aria-current="
								activeTab === 'email' || activeTab === 'projects' || activeTab === 'overview'
									? 'page'
									: undefined
							"
						>
							<Mail class="size-4 shrink-0" aria-hidden="true" /><span>{{ t("Email") }}</span>
						</RouterLink>
					</li>
					<li>
						<RouterLink
							:to="smsLink"
							class="devlab-nav-link"
							:class="{active: activeTab === 'sms' }"
							:aria-current="activeTab === 'sms' ? 'page' : undefined"
						>
							<MessageSquareText class="size-4 shrink-0" aria-hidden="true" /><span>{{ t("SMS") }}</span>
						</RouterLink>
					</li>
					<li>
						<RouterLink
							:to="webhooksLink"
							class="devlab-nav-link"
							:class="{active: activeTab === 'webhooks' }"
							:aria-current="activeTab === 'webhooks' ? 'page' : undefined"
						>
							<ArrowLeftRight class="size-4 shrink-0" aria-hidden="true" /><span>{{
								t("Webhooks")
							}}</span>
						</RouterLink>
					</li>
					<li>
						<RouterLink
							:to="runsLink"
							class="devlab-nav-link"
							:class="{active: activeTab === 'runs' }"
							:aria-current="activeTab === 'runs' ? 'page' : undefined"
						>
							<GitBranch class="size-4 shrink-0" aria-hidden="true" /><span>{{ t("Test run") }}</span>
						</RouterLink>
					</li>
					<li>
						<RouterLink
							to="/settings"
							class="devlab-nav-link"
							:class="{active: settingsNavActive && !captureNavActive }"
							:aria-current="settingsNavActive && !captureNavActive ? 'page' : undefined"
						>
							<SlidersHorizontal class="size-4 shrink-0" aria-hidden="true" /><span>{{
								t("Settings")
							}}</span>
						</RouterLink>
					</li>
				</ul>
				<ul v-else-if="showCaptureNav" class="devlab-nav-list">
					<li>
						<RouterLink
							to="/"
							class="devlab-nav-link"
							:class="{active: activeTab === 'email' }"
							:aria-current="activeTab === 'email' ? 'page' : undefined"
						>
							<Mail class="size-4 shrink-0" aria-hidden="true" /><span>{{ t("Email") }}</span>
							<span v-if="mailbox.unread" class="devlab-count tabular-nums">{{
								formatNumber(mailbox.unread)
							}}</span>
						</RouterLink>
					</li>
					<li>
						<RouterLink
							to="/sms"
							class="devlab-nav-link"
							:class="{active: activeTab === 'sms' }"
							:aria-current="activeTab === 'sms' ? 'page' : undefined"
						>
							<MessageSquareText class="size-4 shrink-0" aria-hidden="true" /><span>{{ t("SMS") }}</span>
							<span v-if="smsStore.unread" class="devlab-count tabular-nums">{{
								formatNumber(smsStore.unread)
							}}</span>
						</RouterLink>
					</li>
					<li>
						<RouterLink
							to="/webhooks"
							class="devlab-nav-link"
							:class="{active: activeTab === 'webhooks' }"
							:aria-current="activeTab === 'webhooks' ? 'page' : undefined"
						>
							<ArrowLeftRight class="size-4 shrink-0" aria-hidden="true" /><span>{{
								t("Webhooks")
							}}</span>
							<span v-if="webhooksStore.unread" class="devlab-count tabular-nums">{{
								formatNumber(webhooksStore.unread)
							}}</span>
						</RouterLink>
					</li>
				</ul>
			</nav>
			<div class="devlab-rail-footer">
				<span class="devlab-rail-status" aria-hidden="true"></span>
				<span class="devlab-rail-footer-label">{{ t("Developer workspace") }}</span>
			</div>
		</aside>

		<div class="devlab-main min-w-0">
			<header class="devlab-topbar mp-glass print:hidden">
				<div class="devlab-topbar-context">
					<Button
						variant="ghost"
						size="icon"
						class="devlab-sidebar-toggle"
						data-rail-toggle
						:aria-expanded="(!railCollapsed).toString()"
						:aria-controls="railCollapsed ? undefined : 'devlab-rail-nav'"
						:aria-label="t(railCollapsed ? 'Open navigation' : 'Close navigation')"
						@click="toggleRail"
					>
						<PanelLeftClose v-if="!railCollapsed" class="size-4 rtl:-scale-x-100" aria-hidden="true" />
						<PanelLeft v-else class="size-4 rtl:-scale-x-100" aria-hidden="true" />
					</Button>
					<Button
						v-if="showSidebar"
						variant="ghost"
						size="icon"
						class="devlab-sidebar-toggle md:hidden"
						type="button"
						:aria-controls="offcanvasId"
						:aria-expanded="mailbox.mobileNavOpen ? 'true' : 'false'"
						:aria-label="t('Open mailbox menu')"
						@click="mailbox.mobileNavOpen = true"
					>
						<Menu class="size-4" aria-hidden="true" />
					</Button>
					<span class="devlab-breadcrumb" data-shell-brand-surface="breadcrumb"
						><span><bdi dir="ltr">MIM DevLab</bdi></span
						><ChevronRight
							class="size-3.5 shrink-0 opacity-60 rtl:-scale-x-100"
							aria-hidden="true"
						/><strong>{{ currentPage }}</strong></span
					>
					<WorkspaceContextSwitcher v-if="showSharedNav" />
				</div>
				<div v-if="$slots.search" class="devlab-header-search">
					<slot name="search" />
				</div>
				<div class="devlab-header-actions">
					<slot name="topbar-actions" />
					<About navbar />
				</div>
			</header>

			<Sheet v-if="showSidebar" v-model:open="mailbox.mobileNavOpen">
				<SheetContent
					:id="offcanvasId"
					side="start"
					class="flex w-full flex-col gap-0 p-0 sm:max-w-xs md:hidden"
					:data-legacy-body="legacyBodyLocale"
					:close-label="t('Close')"
					:aria-labelledby="offcanvasId + 'Label'"
				>
					<SheetHeader class="border-b border-border px-4 py-3">
						<SheetTitle :id="offcanvasId + 'Label'">{{ offcanvasTitle }}</SheetTitle>
					</SheetHeader>
					<div class="min-h-0 flex-1 overflow-y-auto px-3 py-3">
						<slot name="sidebar" />
					</div>
				</SheetContent>
			</Sheet>

			<main
				id="devlab-content"
				class="flex min-h-0 flex-1"
				tabindex="-1"
				:data-route-role="secondaryMailboxRoute ? 'secondary' : undefined"
				:data-secondary-route="secondaryMailboxRoute ? 'instance-mailbox' : undefined"
			>
				<div
					v-if="showSidebar"
					class="devlab-mail-sidebar hidden h-full flex-col md:flex md:w-1/4 xl:w-1/6"
					:data-legacy-body="legacyBodyLocale"
				>
					<div class="me-[-0.75rem] min-h-0 flex-1 overflow-y-auto pe-3"><slot name="sidebar" /></div>
				</div>
				<div
					class="flex max-h-full min-h-0 flex-col ps-0 pe-0 md:ps-2"
					:class="showSidebar ? 'md:w-3/4 xl:w-5/6' : 'w-full'"
				>
					<aside
						v-if="secondaryMailboxRoute"
						class="devlab-secondary-route mp-enter"
						data-secondary-banner="instance-mailbox"
						data-secondary-locale="localized"
						:aria-label="t('Secondary route')"
					>
						<p class="devlab-secondary-route-eyebrow">{{ t("Secondary route") }}</p>
						<p class="devlab-secondary-route-title">
							{{ t("Instance-wide") }} · {{ secondaryChannelLabel }}
						</p>
						<p class="devlab-secondary-route-copy">
							{{
								t(
									"This capture list is instance-wide and secondary. Project Email, SMS, and Webhooks remain the primary capture surfaces.",
								)
							}}
						</p>
						<div class="devlab-secondary-route-actions">
							<RouterLink
								to="/settings#instance-captures"
								class="devlab-back-link mp-press mb-0"
								data-secondary-action="settings"
							>
								<ArrowLeft class="size-4 shrink-0 rtl:-scale-x-100" aria-hidden="true" />
								{{ t("Back to Settings") }}
							</RouterLink>
							<RouterLink
								:to="emailLink"
								class="devlab-back-link mp-press mb-0"
								data-secondary-action="inbox"
							>
								<Mail class="size-4 shrink-0" aria-hidden="true" />
								{{ t("Open Project Inbox") }}
							</RouterLink>
						</div>
					</aside>
					<div class="flex min-h-0 flex-1 flex-col" :data-legacy-body="legacyBodyLocale">
						<slot />
					</div>
				</div>
			</main>
		</div>
	</div>
	<div><slot name="modals" /><About modals /></div>
	<AjaxLoader :loading="loading" />
</template>
