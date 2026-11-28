import { cva } from "class-variance-authority";

export { default as Button } from "./Button.vue";

export const buttonVariants = cva(
	"inline-flex items-center justify-center gap-2 whitespace-nowrap rounded-md text-sm font-medium transition-[color,background-color,border-color,box-shadow,transform] duration-150 ease-out focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background disabled:pointer-events-none disabled:opacity-50 [&_svg]:pointer-events-none [&_svg]:size-4 [&_svg]:shrink-0 active:scale-[0.97]",
	{
		variants: {
			variant: {
				/* Use CSS vars — Bootstrap .bg-primary !important otherwise paints MIM purple */
				default: "bg-[var(--primary)] text-[var(--primary-foreground)] shadow hover:brightness-110",
				destructive:
					"bg-[var(--destructive)] text-[var(--destructive-foreground)] shadow-sm hover:brightness-110",
				outline: "border border-input bg-background shadow-sm hover:bg-accent hover:text-accent-foreground",
				secondary:
					"bg-[var(--secondary)] text-[var(--secondary-foreground)] shadow-sm hover:brightness-95",
				ghost: "hover:bg-accent hover:text-accent-foreground",
				link: "text-[var(--primary)] underline-offset-4 hover:underline",
			},
			size: {
				default: "h-8 px-3 py-1.5",
				xs: "h-7 rounded px-2 text-xs",
				sm: "h-8 rounded-md px-3 text-xs",
				lg: "h-10 rounded-md px-6",
				icon: "h-8 w-8",
				"icon-sm": "size-7",
				"icon-lg": "size-10",
			},
		},
		defaultVariants: {
			variant: "default",
			size: "default",
		},
	},
);
