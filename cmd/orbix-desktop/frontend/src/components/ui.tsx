import React from "react";
import { clsx, type ClassValue } from "clsx";
import { twMerge } from "tailwind-merge";

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}

export function Card({
  className,
  children,
}: {
  className?: string;
  children: React.ReactNode;
}) {
  return (
    <div
      className={cn(
        "rounded-xl border bg-white dark:bg-[#111827] border-slate-200 dark:border-slate-800 shadow-sm",
        className
      )}
    >
      {children}
    </div>
  );
}

export function Button({
  variant = "primary",
  size = "md",
  className,
  ...props
}: React.ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: "primary" | "secondary" | "danger" | "ghost";
  size?: "sm" | "md";
}) {
  const styles = {
    primary:
      "bg-indigo-600 hover:bg-indigo-500 text-white shadow-sm disabled:opacity-50",
    secondary:
      "bg-slate-100 hover:bg-slate-200 dark:bg-slate-800 dark:hover:bg-slate-700 text-slate-900 dark:text-slate-100 border border-slate-200 dark:border-slate-700 disabled:opacity-50",
    danger:
      "bg-rose-600 hover:bg-rose-500 text-white shadow-sm disabled:opacity-50",
    ghost:
      "hover:bg-slate-100 dark:hover:bg-slate-800 text-slate-600 dark:text-slate-300 disabled:opacity-50",
  };
  const sizes = {
    sm: "px-2.5 py-1.5 text-xs gap-1.5",
    md: "px-3.5 py-2 text-sm gap-2",
  };
  return (
    <button
      {...props}
      className={cn(
        "inline-flex items-center justify-center rounded-lg font-medium transition-colors focus:outline-none focus:ring-2 focus:ring-indigo-500/40 cursor-pointer disabled:cursor-not-allowed",
        styles[variant],
        sizes[size],
        className
      )}
    />
  );
}

export function Badge({
  tone = "neutral",
  children,
  className,
  ...props
}: React.HTMLAttributes<HTMLSpanElement> & {
  tone?: "success" | "warn" | "danger" | "info" | "neutral";
  children: React.ReactNode;
}) {
  const tones = {
    success:
      "bg-emerald-500/15 text-emerald-700 dark:text-emerald-400 border-emerald-500/30",
    warn: "bg-amber-500/15 text-amber-700 dark:text-amber-400 border-amber-500/30",
    danger:
      "bg-rose-500/15 text-rose-700 dark:text-rose-400 border-rose-500/30",
    info: "bg-indigo-500/15 text-indigo-700 dark:text-indigo-400 border-indigo-500/30",
    neutral:
      "bg-slate-500/15 text-slate-700 dark:text-slate-300 border-slate-500/25",
  };
  return (
    <span
      {...props}
      className={cn(
        "inline-flex items-center rounded-full border px-2 py-0.5 text-xs font-medium",
        tones[tone],
        className
      )}
    >
      {children}
    </span>
  );
}

export function Input({
  className,
  ...props
}: React.InputHTMLAttributes<HTMLInputElement>) {
  return (
    <input
      {...props}
      className={cn(
        "w-full rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0b0f19] px-3 py-2 text-sm text-slate-900 dark:text-slate-100 placeholder:text-slate-400 focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-500/30",
        className
      )}
    />
  );
}

export function Select({
  className,
  ...props
}: React.SelectHTMLAttributes<HTMLSelectElement>) {
  return (
    <select
      {...props}
      className={cn(
        "w-full rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0b0f19] px-3 py-2 text-sm text-slate-900 dark:text-slate-100 focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-500/30",
        className
      )}
    />
  );
}

export function Label({
  className,
  children,
  ...props
}: React.LabelHTMLAttributes<HTMLLabelElement>) {
  return (
    <label
      {...props}
      className={cn(
        "block text-xs font-medium text-slate-600 dark:text-slate-400 mb-1.5",
        className
      )}
    >
      {children}
    </label>
  );
}

export function ProgressBar({
  percent,
  color = "bg-indigo-500",
}: {
  percent: number;
  color?: string;
}) {
  const clamped = Math.max(0, Math.min(100, percent || 0));
  return (
    <div className="h-2 w-full rounded-full bg-slate-200 dark:bg-slate-800 overflow-hidden">
      <div
        className={cn("h-full rounded-full transition-all duration-300", color)}
        style={{ width: `${clamped}%` }}
      />
    </div>
  );
}

export function statusTone(status: string): "success" | "warn" | "danger" | "info" | "neutral" {
  switch (status.toLowerCase()) {
    case "running":
    case "succeeded":
    case "active":
    case "ok":
    case "healthy":
    case "accepted":
      return "success";
    case "failed":
    case "crashed":
    case "error":
    case "rejected":
      return "danger";
    case "preparing":
    case "cloning":
    case "installing":
    case "building":
    case "starting":
    case "checking_health":
    case "promoting":
    case "rolling_back":
      return "info";
    case "queued":
    case "pending":
    case "draft":
    case "local_only":
    case "degraded":
      return "warn";
    default:
      return "neutral";
  }
}
