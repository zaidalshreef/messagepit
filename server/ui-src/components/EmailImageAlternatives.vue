<script setup>
import { t } from "../stores/locale";

defineProps({ result: { type: Object, required: true } });
</script>

<template>
	<section class="devlab-inspection mt-3 grid gap-3" role="region" :aria-label="t('Image text alternatives')">
		<h4 class="text-sm font-semibold tracking-tight">{{ t("Image text alternatives") }}</h4>
		<p class="text-xs text-muted-foreground">
			{{
				t(
					"Checks HTML image attributes without loading images. Review whether each alternative is appropriate.",
				)
			}}
		</p>
		<p v-if="result.truncated" class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm" role="status">
			{{ t("Some HTML was not inspected because it exceeded a limit. Results are incomplete.") }}
		</p>
		<template v-if="!result.truncated || result.images > 0">
			<dl class="devlab-inspection-metrics m-0">
				<div>
					<dt>{{ t("Images inspected") }}</dt>
					<dd>{{ result.images }}</dd>
				</div>
				<div>
					<dt>{{ t("Missing alt attribute") }}</dt>
					<dd>{{ result.missing_alt.length }}</dd>
				</div>
				<div>
					<dt>{{ t("Empty alt attribute") }}</dt>
					<dd>{{ result.empty_alt.length }}</dd>
				</div>
			</dl>
			<p v-if="result.missing_alt.length" class="text-sm">
				{{ t("Image positions without alt:") }}
				<bdi class="font-mono text-xs" dir="ltr">{{ result.missing_alt.join(", ") }}</bdi>
			</p>
			<p v-if="result.empty_alt.length" class="text-sm">
				{{ t("Image positions with empty alt:") }}
				<bdi class="font-mono text-xs" dir="ltr">{{ result.empty_alt.join(", ") }}</bdi>
			</p>
			<p class="text-xs text-muted-foreground">
				{{ t("Empty alt can be appropriate for decorative images. Positions follow parsed HTML order.") }}
			</p>
		</template>
	</section>
</template>
