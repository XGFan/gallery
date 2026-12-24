import { useState, useRef, useEffect, useCallback } from "react";
import type { ReactNode } from "react";
import clsx from "clsx";
import NavigationSidebar from "../components/NavigationSidebar";
import TopBar from "../components/TopBar";
import MobileNav from "../components/mobile/MobileNav";
import { useIsMobile } from "../hooks/useIsMobile";
import { useOverlayFocus } from "../hooks/useOverlayFocus";
import { Modal } from "../components/ui/Modal";
import { Button } from "../components/ui/Button";
import { getShuffleOpenMode, setShuffleOpenMode, ShuffleOpenMode, getMixedMode, setMixedMode } from "../utils";

interface RootLayoutProps {
    children: ReactNode;
}

export default function RootLayout({ children }: RootLayoutProps) {
    const isMobile = useIsMobile();
    const [isSidebarOpen, setSidebarOpen] = useState(false);
    const [isSidebarHidden, setSidebarHidden] = useState(true);
    const [isShuffleModalOpen, setShuffleModalOpen] = useState(false);
    const [shuffleOpenMode, setShuffleOpenModeState] = useState<ShuffleOpenMode>(() => getShuffleOpenMode());
    const [isMixedMode, setIsMixedMode] = useState(() => getMixedMode());
    const sidebarRef = useRef<HTMLDivElement>(null);
    const mainRef = useRef<HTMLElement>(null);
    const sidebarOpenerRef = useRef<HTMLElement | null>(null);

    const resolveSidebarOpener = useCallback((): HTMLElement | null => {
        if (sidebarOpenerRef.current && sidebarOpenerRef.current.isConnected) {
            return sidebarOpenerRef.current;
        }
        return (
            mainRef.current?.querySelector<HTMLElement>(
                'button[aria-label="Open Sidebar"], button[aria-label="Close Sidebar"]'
            ) ?? null
        );
    }, []);

    const handleSidebarToggle = () => {
        if (!isSidebarOpen) {
            sidebarOpenerRef.current =
                document.activeElement instanceof HTMLElement &&
                document.activeElement !== document.body
                    ? document.activeElement
                    : resolveSidebarOpener();
            setSidebarHidden(false);
            setSidebarOpen(true);
        } else {
            setSidebarOpen(false);
        }
    };

    useEffect(() => {
        if (isSidebarOpen || isSidebarHidden) return;
        const timer = setTimeout(() => setSidebarHidden(true), 350);
        return () => clearTimeout(timer);
    }, [isSidebarOpen, isSidebarHidden]);

    useOverlayFocus({
        isOpen: isSidebarOpen,
        containerRef: sidebarRef,
        onClose: () => setSidebarOpen(false),
        inertBackground: true,
        restoreFocus: !isShuffleModalOpen,
        returnFocusTo: resolveSidebarOpener,
    });

    const handleOpenShuffleSettings = () => {
        setSidebarOpen(false);
        setShuffleModalOpen(true);
    };

    const handleSelectShuffleMode = (mode: ShuffleOpenMode) => {
        setShuffleOpenMode(mode);
        setShuffleOpenModeState(mode);
        setShuffleModalOpen(false);
    };

    const handleSetMixedMode = (enabled: boolean) => {
        setIsMixedMode(enabled);
        setMixedMode(enabled);
    };

    return (
        <div className="flex w-full overflow-auto text-fg font-sans selection:bg-accent selection:text-on-accent">
            {/* Sidebar Overlay Backdrop */}
            {isSidebarOpen && (
                <div
                    className="fixed inset-0 bg-scrim backdrop-blur-xs z-40 transition-opacity"
                    onClick={() => setSidebarOpen(false)}
                    aria-hidden="true"
                />
            )}

            {/* Sidebar - Fixed Overlay */}
            <div
                ref={sidebarRef}
                tabIndex={-1}
                inert={!isSidebarOpen}
                onTransitionEnd={(e) => {
                    if (!isSidebarOpen && e.target === e.currentTarget) {
                        setSidebarHidden(true);
                    }
                }}
                className={clsx(
                    "fixed inset-y-0 left-0 z-50 w-64 transition-transform duration-300 ease-in-out outline-hidden",
                    isSidebarOpen ? "translate-x-0" : "-translate-x-full",
                    !isSidebarOpen && isSidebarHidden && "invisible"
                )}
            >
                <NavigationSidebar
                    className="w-full h-full border-none"
                    onOpenShuffleSettings={handleOpenShuffleSettings}
                />
            </div>

            {/* Main Content Area */}
            <main ref={mainRef} className="flex-1 flex flex-col relative w-full h-full min-w-0 bg-transparent">
                {/* Navigation: mobile splits nav (top) and mode switching (bottom);
                    desktop keeps the existing hover-driven top islands. */}
                {isMobile ? (
                    <MobileNav
                        onSidebarToggle={handleSidebarToggle}
                        isSidebarOpen={isSidebarOpen}
                    />
                ) : (
                    <TopBar
                        onSidebarToggle={handleSidebarToggle}
                        isSidebarOpen={isSidebarOpen}
                    />
                )}

                {children}
            </main>

            <Modal
                isOpen={isShuffleModalOpen}
                onClose={() => setShuffleModalOpen(false)}
                title="Shuffle Mode"
                returnFocusTo={resolveSidebarOpener}
            >
                <div className="space-y-6">
                    <div className="space-y-3">
                        <p className="text-sm text-fg-2">
                            Choose how Shuffle opens on this device.
                        </p>
                        <div className="grid grid-cols-2 gap-3">
                            <Button
                                onClick={() => handleSelectShuffleMode("web")}
                                variant="glass"
                                className={clsx(
                                    "w-full justify-center rounded-ui-lg",
                                    shuffleOpenMode === "web" && "bg-fill-active border-line-strong"
                                )}
                            >
                                Web
                            </Button>
                            <Button
                                onClick={() => handleSelectShuffleMode("app")}
                                variant="glass"
                                className={clsx(
                                    "w-full justify-center rounded-ui-lg",
                                    shuffleOpenMode === "app" && "bg-fill-active border-line-strong"
                                )}
                            >
                                App
                            </Button>
                        </div>
                    </div>

                    <div className="space-y-3 pt-4 border-t border-line">
                        <p className="text-sm text-fg-2">
                            Mixed Mode (Images + Videos)
                        </p>
                        <div className="grid grid-cols-2 gap-3">
                            <Button
                                onClick={() => handleSetMixedMode(true)}
                                variant="glass"
                                data-testid="mixed-mode-mixed"
                                aria-pressed={isMixedMode}
                                className={clsx(
                                    "w-full justify-center rounded-ui-lg",
                                    isMixedMode && "bg-fill-active border-line-strong"
                                )}
                            >
                                混合
                            </Button>
                            <Button
                                onClick={() => handleSetMixedMode(false)}
                                variant="glass"
                                data-testid="mixed-mode-isolated"
                                aria-pressed={!isMixedMode}
                                className={clsx(
                                    "w-full justify-center rounded-ui-lg",
                                    !isMixedMode && "bg-fill-active border-line-strong"
                                )}
                            >
                                隔离
                            </Button>
                        </div>
                    </div>
                </div>
            </Modal>
        </div>
    );
}
