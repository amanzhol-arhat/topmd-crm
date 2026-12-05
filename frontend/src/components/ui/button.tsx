import { cva, type VariantProps } from "class-variance-authority";
import type { ButtonHTMLAttributes } from "react";
import { cn } from "@/lib/utils";

const buttonVariants = cva(
  "inline-flex items-center justify-center gap-2 rounded-md text-sm font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#1769C2] disabled:pointer-events-none disabled:opacity-50 cursor-pointer",
  {
    variants: {
      variant: {
        default: "bg-[#1769C2] text-white hover:bg-[#0F4F96]",
        outline:
          "border border-[#DCE3EA] bg-white text-[#1B2733] hover:bg-[#EEF2F6]",
        ghost: "text-[#33414E] hover:bg-[#EEF2F6]",
        success: "bg-[#23955B] text-white hover:bg-[#1B7A4A]",
        danger: "bg-[#D93636] text-white hover:bg-[#B42323]",
        subtle: "bg-[#EEF2F6] text-[#1B2733] hover:bg-[#DCE3EA]",
      },
      size: {
        default: "h-9 px-4 py-2",
        sm: "h-8 px-3 text-xs",
        xs: "h-7 px-2.5 text-xs",
        icon: "h-8 w-8 p-0",
      },
    },
    defaultVariants: {
      variant: "default",
      size: "default",
    },
  },
);

export interface ButtonProps
  extends ButtonHTMLAttributes<HTMLButtonElement>,
    VariantProps<typeof buttonVariants> {}

export function Button({ className, variant, size, ...props }: ButtonProps) {
  return (
    <button
      className={cn(buttonVariants({ variant, size, className }))}
      {...props}
    />
  );
}
