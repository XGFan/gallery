import React, { useEffect, useId, useRef } from "react"
import { GlassPanel } from "./GlassPanel"
import { X } from "lucide-react"
import { Button } from "./Button"

export type FocusTarget =
    | React.RefObject<HTMLElement | null>
    | (() => HTMLElement | null)

interface ModalProps {
    isOpen: boolean
    onClose: () => void
    children: React.ReactNode
    title?: React.ReactNode
    returnFocusTo?: FocusTarget
}

export function Modal({ isOpen, onClose, children, title, returnFocusTo }: ModalProps) {
    const dialogRef = useRef<HTMLDialogElement>(null)
    const returnFocusToRef = useRef<FocusTarget | undefined>(returnFocusTo)
    const titleId = useId()
    const hasTitle = title !== undefined && title !== null && title !== ""

    useEffect(() => {
        returnFocusToRef.current = returnFocusTo
    }, [returnFocusTo])

    useEffect(() => {
        if (!isOpen) return
        const dialog = dialogRef.current
        if (!dialog) return

        const previousFocus =
            document.activeElement instanceof HTMLElement ? document.activeElement : null

        if (!dialog.open) {
            dialog.showModal()
        }

        return () => {
            if (dialog.open) {
                dialog.close()
            }
            const configured = returnFocusToRef.current
            const target =
                typeof configured === "function"
                    ? configured()
                    : configured && "current" in configured
                        ? configured.current
                        : previousFocus
            if (target && target.isConnected) {
                target.focus()
            }
        }
    }, [isOpen])

    if (!isOpen) return null

    return (
        <dialog
            ref={dialogRef}
            onCancel={(e) => {
                e.preventDefault()
                onClose()
            }}
            onClick={(e) => {
                if (e.target === e.currentTarget) {
                    onClose()
                }
            }}
            aria-labelledby={hasTitle ? titleId : undefined}
            className="fixed inset-0 m-0 h-full w-full max-h-none max-w-none border-0 bg-transparent p-4 sm:p-6 text-fg open:flex items-center justify-center backdrop:bg-scrim backdrop:backdrop-blur-xs outline-hidden"
        >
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
        </dialog>
    )
}
