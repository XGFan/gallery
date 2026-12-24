import React, { useId, useRef } from "react"
import { GlassPanel } from "./GlassPanel"
import { X } from "lucide-react"
import { Button } from "./Button"
import { createPortal } from "react-dom"
import { useOverlayFocus } from "../../hooks/useOverlayFocus"
import type { FocusTarget } from "../../hooks/useOverlayFocus"

interface ModalProps {
    isOpen: boolean
    onClose: () => void
    children: React.ReactNode
    title?: React.ReactNode
    returnFocusTo?: FocusTarget
}

export function Modal({ isOpen, onClose, children, title, returnFocusTo }: ModalProps) {
    const dialogRef = useRef<HTMLDivElement>(null)
    const titleId = useId()
    const hasTitle = title !== undefined && title !== null && title !== ""

    useOverlayFocus({
        isOpen,
        containerRef: dialogRef,
        onClose,
        inertBackground: true,
        returnFocusTo,
    })

    if (!isOpen) return null

    return createPortal(
        <div
            ref={dialogRef}
            tabIndex={-1}
            className="fixed inset-0 z-50 flex items-center justify-center p-4 sm:p-6 outline-hidden"
            role="dialog"
            aria-modal="true"
            aria-labelledby={hasTitle ? titleId : undefined}
        >
            <div
                className="fixed inset-0 bg-scrim backdrop-blur-xs transition-opacity"
                onClick={onClose}
                aria-hidden="true"
            />

            <GlassPanel
                intensity="high"
                className="relative transform overflow-hidden w-full max-w-lg p-6 rounded-ui-xl shadow-ui-lg transition-all animate-in fade-in zoom-in-95 duration-300"
            >
                <div className="flex items-center justify-between mb-4">
                    <div id={hasTitle ? titleId : undefined} className="text-lg font-semibold text-fg">{title}</div>
                    <Button variant="ghost" size="icon" onClick={onClose} className="h-8 w-8 rounded-full" aria-label="Close">
                        <X className="h-4 w-4" aria-hidden="true" />
                    </Button>
                </div>
                <div className="text-fg">
                    {children}
                </div>
            </GlassPanel>
        </div>,
        document.body
    )
}
