import { cva, type VariantProps } from "class-variance-authority";
import type { HTMLAttributes } from "react";
import { cn } from "@/lib/utils";

const badgeVariants = cva(
  "inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-medium",
  {
    variants: {
      variant: {
        default: "bg-[#E3EEFB] text-[#16539A]",
        success: "bg-[#E2F4EA] text-[#156B3B]",
        warning: "bg-[#FEF3C7] text-[#92400E]",
        danger: "bg-[#FDE8E8] text-[#B42323]",
        neutral: "bg-[#EEF2F6] text-[#5A6876]",
        instagram: "bg-[#FBE8F2] text-[#9C2264]",
      },
    },
    defaultVariants: {
      variant: "default",
    },
  },
);

export interface BadgeProps
  extends HTMLAttributes<HTMLSpanElement>,
    VariantProps<typeof badgeVariants> {}

export function Badge({ className, variant, ...props }: BadgeProps) {
  return (
    <span className={cn(badgeVariants({ variant, className }))} {...props} />
  );
}
