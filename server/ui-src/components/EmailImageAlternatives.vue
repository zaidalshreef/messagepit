<script setup>
import { t } from "../stores/locale";

defineProps({ result: { type: Object, required: true } });
</script>

<template>
	<section class="devlab-inspection mt-3" role="region" :aria-label="t('Image text alternatives')">
		<h4 class="h6">{{ t("Image text alternatives") }}</h4>
		<p class="small text-muted">
			{{
				t(
					"Checks HTML image attributes without loading images. Review whether each alternative is appropriate.",
				)
			}}
		</p>
		<p v-if="result.truncated" class="alert alert-warning" role="status">
			{{ t("Some HTML was not inspected because it exceeded a limit. Results are incomplete.") }}
		</p>
		<template v-if="!result.truncated || result.images > 0">
			<dl class="devlab-inspection-metrics">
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
			<p v-if="result.missing_alt.length" class="small">
				{{ t("Image positions without alt:") }} <bdi dir="ltr">{{ result.missing_alt.join(", ") }}</bdi>
			</p>
			<p v-if="result.empty_alt.length" class="small">
				{{ t("Image positions with empty alt:") }} <bdi dir="ltr">{{ result.empty_alt.join(", ") }}</bdi>
			</p>
			<p class="small text-muted mb-0">
				{{ t("Empty alt can be appropriate for decorative images. Positions follow parsed HTML order.") }}
			</p>
		</template>
	</section>
</template>
