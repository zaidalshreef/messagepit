import { cva } from "class-variance-authority";

export { default as Badge } from "./Badge.vue";

export const badgeVariants = cva(
	"inline-flex items-center rounded-md border px-2 py-0.5 text-xs font-semibold transition-[color,background-color,border-color] duration-150 ease-out focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background",
	{
		variants: {
			variant: {
				/* CSS vars — Bootstrap .bg-primary/.bg-secondary !important otherwise wins */
				default: "border-transparent bg-[var(--primary)] text-[var(--primary-foreground)] shadow",
				secondary: "border-transparent bg-[var(--secondary)] text-[var(--secondary-foreground)]",
				destructive: "border-transparent bg-[var(--destructive)] text-[var(--destructive-foreground)] shadow",
				outline: "text-foreground",
			},
		},
		defaultVariants: {
			variant: "default",
		},
	},
);
