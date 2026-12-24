import { useState, ReactNode } from "react";
import clsx from "clsx";
import NavigationSidebar from "../components/NavigationSidebar";
import TopBar from "../components/TopBar";
import MobileNav from "../components/mobile/MobileNav";
import { useIsMobile } from "../hooks/useIsMobile";
import { Modal } from "../components/ui/Modal";
import { Button } from "../components/ui/Button";
import { getShuffleOpenMode, setShuffleOpenMode, ShuffleOpenMode, getMixedMode, setMixedMode } from "../utils";

interface RootLayoutProps {
    children: ReactNode;
}

export default function RootLayout({ children }: RootLayoutProps) {
    const isMobile = useIsMobile();
    const [isSidebarOpen, setSidebarOpen] = useState(false);
    const [isShuffleModalOpen, setShuffleModalOpen] = useState(false);
    const [shuffleOpenMode, setShuffleOpenModeState] = useState<ShuffleOpenMode>(() => getShuffleOpenMode());
    const [isMixedMode, setIsMixedMode] = useState(() => getMixedMode());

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
                />
            )}

            {/* Sidebar - Fixed Overlay */}
            <div className={clsx(
                "fixed inset-y-0 left-0 z-50 w-64 transition-transform duration-300 ease-in-out",
                isSidebarOpen ? "translate-x-0" : "-translate-x-full"
            )}>
                <NavigationSidebar
                    className="w-full h-full border-none"
                    onOpenShuffleSettings={handleOpenShuffleSettings}
                />
            </div>

            {/* Main Content Area */}
            <main className="flex-1 flex flex-col relative w-full h-full min-w-0 bg-transparent">
                {/* Navigation: mobile splits nav (top) and mode switching (bottom);
                    desktop keeps the existing hover-driven top islands. */}
                {isMobile ? (
                    <MobileNav
                        onSidebarToggle={() => setSidebarOpen(!isSidebarOpen)}
                        isSidebarOpen={isSidebarOpen}
                    />
                ) : (
                    <TopBar
                        onSidebarToggle={() => setSidebarOpen(!isSidebarOpen)}
                        isSidebarOpen={isSidebarOpen}
                    />
                )}

                {children}
            </main>

            <Modal
                isOpen={isShuffleModalOpen}
                onClose={() => setShuffleModalOpen(false)}
                title="Shuffle Mode"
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
                                lang="zh-CN"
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
                                lang="zh-CN"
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
