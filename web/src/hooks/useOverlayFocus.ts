import { useEffect, useLayoutEffect, useRef } from "react";
import type { RefObject } from "react";

export type FocusTarget =
    | RefObject<HTMLElement | null>
    | (() => HTMLElement | null);

export interface UseOverlayFocusOptions {
    isOpen: boolean;
    containerRef: RefObject<HTMLElement | null>;
    onClose: () => void;
    inertBackground?: boolean;
    restoreFocus?: boolean;
    returnFocusTo?: FocusTarget;
}

const FOCUSABLE_SELECTOR = [
    "a[href]",
    "area[href]",
    "button:not([disabled])",
    'input:not([disabled]):not([type="hidden"])',
    "select:not([disabled])",
    "textarea:not([disabled])",
    "iframe",
    "object",
    "embed",
    "[contenteditable]",
    '[tabindex]:not([tabindex="-1"])',
].join(", ");

const activeOverlayStack: symbol[] = [];
const backgroundInertLocks = new Set<symbol>();

function setMainInert(inert: boolean) {
    const mains = document.querySelectorAll<HTMLElement>("main");
    mains.forEach((main) => {
        main.inert = inert;
        if (inert) {
            main.setAttribute("inert", "");
        } else {
            main.removeAttribute("inert");
        }
    });
}

function acquireBackgroundInert(id: symbol) {
    if (backgroundInertLocks.size === 0) {
        setMainInert(true);
    }
    backgroundInertLocks.add(id);
}

function releaseBackgroundInert(id: symbol) {
    backgroundInertLocks.delete(id);
    if (backgroundInertLocks.size === 0) {
        setMainInert(false);
    }
}

function isElementVisible(element: HTMLElement, boundary: HTMLElement): boolean {
    if (element.closest("[hidden], [inert]")) {
        return false;
    }

    let current: HTMLElement | null = element;
    while (current) {
        const style = window.getComputedStyle(current);
        if (style.display === "none" || style.visibility === "hidden") {
            return false;
        }
        if (current === boundary) {
            break;
        }
        current = current.parentElement;
    }

    return true;
}

export function getVisibleFocusableElements(container: HTMLElement): HTMLElement[] {
    const candidates = Array.from(
        container.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR)
    );
    return candidates.filter((el) => {
        if (el.tabIndex < 0) return false;
        if (el.hasAttribute("disabled")) return false;
        return isElementVisible(el, container);
    });
}

function resolveFocusTarget(target?: FocusTarget): HTMLElement | null {
    if (!target) return null;
    if (typeof target === "function") {
        return target();
    }
    return target.current;
}

export function useOverlayFocus({
    isOpen,
    containerRef,
    onClose,
    inertBackground = true,
    restoreFocus = true,
    returnFocusTo,
}: UseOverlayFocusOptions) {
    const onCloseRef = useRef(onClose);
    const restoreFocusRef = useRef(restoreFocus);
    const returnFocusToRef = useRef(returnFocusTo);

    // Sync refs before passive useEffect cleanups run so handoffs between
    // overlays (e.g. closing sidebar while opening a modal) see the latest flags.
    useLayoutEffect(() => {
        onCloseRef.current = onClose;
        restoreFocusRef.current = restoreFocus;
        returnFocusToRef.current = returnFocusTo;
    });

    useEffect(() => {
        if (!isOpen) return;

        const container = containerRef.current;
        if (!container) return;

        const overlayId = Symbol("overlay");
        const previousFocus =
            document.activeElement instanceof HTMLElement
                ? document.activeElement
                : null;

        activeOverlayStack.push(overlayId);
        if (inertBackground) {
            acquireBackgroundInert(overlayId);
        }

        let rafId: number | null = null;
        if (!container.contains(document.activeElement)) {
            const focusables = getVisibleFocusableElements(container);
            const firstTarget = focusables[0] ?? container;
            firstTarget.focus();

            // If children are still transitioning from visibility: hidden at t=0,
            // retry focusing the first visible descendant on the next frame.
            if (focusables.length === 0 || document.activeElement !== focusables[0]) {
                rafId = window.requestAnimationFrame(() => {
                    rafId = null;
                    const nextFocusables = getVisibleFocusableElements(container);
                    if (
                        nextFocusables.length > 0 &&
                        !nextFocusables.includes(document.activeElement as HTMLElement)
                    ) {
                        nextFocusables[0].focus();
                    }
                });
            }
        }

        const handleKeyDown = (event: KeyboardEvent) => {
            const isTopmost =
                activeOverlayStack[activeOverlayStack.length - 1] === overlayId;
            if (!isTopmost) return;

            if (event.key === "Escape") {
                event.preventDefault();
                onCloseRef.current();
                return;
            }

            if (event.key !== "Tab") return;

            const focusables = getVisibleFocusableElements(container);
            if (focusables.length === 0) {
                event.preventDefault();
                container.focus();
                return;
            }

            const first = focusables[0];
            const last = focusables[focusables.length - 1];
            const active = document.activeElement as HTMLElement | null;

            if (event.shiftKey) {
                if (!active || active === first || !container.contains(active)) {
                    event.preventDefault();
                    last.focus();
                }
            } else {
                if (!active || active === last || !container.contains(active)) {
                    event.preventDefault();
                    first.focus();
                }
            }
        };

        document.addEventListener("keydown", handleKeyDown);

        return () => {
            if (rafId !== null) {
                window.cancelAnimationFrame(rafId);
            }
            document.removeEventListener("keydown", handleKeyDown);

            const stackIndex = activeOverlayStack.lastIndexOf(overlayId);
            if (stackIndex !== -1) {
                activeOverlayStack.splice(stackIndex, 1);
            }

            if (inertBackground) {
                releaseBackgroundInert(overlayId);
            }

            if (restoreFocusRef.current) {
                const target =
                    resolveFocusTarget(returnFocusToRef.current) ?? previousFocus;
                if (
                    target &&
                    target.isConnected &&
                    !target.closest("[inert]")
                ) {
                    target.focus();
                }
            }
        };
    }, [isOpen, containerRef, inertBackground]);
}
