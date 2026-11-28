import { cva } from "class-variance-authority";

export { default as Alert } from "./Alert.vue";
export { default as AlertTitle } from "./AlertTitle.vue";
export { default as AlertDescription } from "./AlertDescription.vue";

export const alertVariants = cva(
	"relative grid gap-1 rounded-lg border px-4 py-3 text-sm has-[>svg]:grid-cols-[auto_1fr] has-[>svg]:gap-x-3 has-[>svg]:[&>:not(svg)]:col-start-2 [&>svg]:size-4 [&>svg]:translate-y-0.5 [&>svg]:text-current",
	{
		variants: {
			variant: {
				default: "border-border bg-card text-card-foreground",
				destructive:
					"border-destructive/40 bg-destructive/10 text-destructive [&_[data-slot=alert-description]]:text-destructive/90",
				info: "border-brand/40 bg-brand/10 text-foreground",
			},
		},
		defaultVariants: { variant: "default" },
	},
);
