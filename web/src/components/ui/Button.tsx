import { cn } from "./cn"
import type React from "react"

export const FOCUS_RING_SURFACE =
    "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-focus-ring focus-visible:ring-offset-2 focus-visible:ring-offset-[var(--ui-bg)]"

export const FOCUS_RING_SURFACE_INSET =
    "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-focus-ring"

export const FOCUS_RING_OVERLAY =
    "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white"

type BaseButtonProps = Omit<React.ButtonHTMLAttributes<HTMLButtonElement>, "aria-label"> & {
    variant?: "primary" | "ghost" | "glass" | "glass-icon"
}

type IconButtonProps = BaseButtonProps & {
    size: "icon"
    "aria-label": string
}

type StandardButtonProps = BaseButtonProps & {
    size?: "sm" | "md" | "lg"
    "aria-label"?: string
}

export type ButtonProps = IconButtonProps | StandardButtonProps

export function Button({ className, variant = "glass", size = "md", type = "button", ...props }: ButtonProps) {
    const variants = {
        primary: "bg-accent hover:bg-accent-hover text-on-accent border-transparent shadow-lg shadow-accent/20",
        ghost: "bg-transparent hover:bg-fill-hover text-fg border-transparent",
        glass: "bg-fill hover:bg-fill-hover text-fg backdrop-blur-md border-line border shadow-xs",
        "glass-icon": "bg-overlay hover:bg-overlay-strong text-on-overlay backdrop-blur-md border-overlay-line border shadow-xs",
    }

    const sizes = {
        sm: "px-3 py-1.5 text-sm",
        md: "px-4 py-2 text-base",
        lg: "px-6 py-3 text-lg",
        icon: "p-2 aspect-square flex items-center justify-center",
    }

    return (
        <button
            type={type}
            className={cn(
                "inline-flex items-center justify-center rounded-ui-md transition-all duration-200 active:scale-95",
                "disabled:opacity-50 disabled:pointer-events-none",
                variant === "glass-icon" ? FOCUS_RING_OVERLAY : FOCUS_RING_SURFACE,
                variants[variant],
                sizes[size],
                className
            )}
            {...props}
        />
    )
}
