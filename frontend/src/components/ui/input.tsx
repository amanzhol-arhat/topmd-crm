import type { InputHTMLAttributes, TextareaHTMLAttributes } from "react";
import { cn } from "@/lib/utils";

export function Input({
  className,
  ...props
}: InputHTMLAttributes<HTMLInputElement>) {
  return (
    <input
      className={cn(
        "flex h-9 w-full rounded-md border border-[#DCE3EA] bg-white px-3 py-1.5 text-sm text-[#1B2733] placeholder:text-[#5A6876]/80 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#1769C2]/40 focus-visible:border-[#1769C2] disabled:cursor-not-allowed disabled:bg-[#EEF2F6] disabled:opacity-70",
        className,
      )}
      {...props}
    />
  );
}

export function Textarea({
  className,
  ...props
}: TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return (
    <textarea
      className={cn(
        "flex min-h-[76px] w-full rounded-md border border-[#DCE3EA] bg-white px-3 py-2 text-sm text-[#1B2733] placeholder:text-[#5A6876]/80 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#1769C2]/40 focus-visible:border-[#1769C2] disabled:cursor-not-allowed disabled:bg-[#EEF2F6] disabled:opacity-70",
        className,
      )}
      {...props}
    />
  );
}
