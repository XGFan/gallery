import { memo } from "react";
import { FolderOpen, Play, Video } from "lucide-react";
import { ImgData } from "../dto";
import { FOCUS_RING_SURFACE_INSET } from "./ui/Button";

function formatDuration(seconds: number): string {
    const h = Math.floor(seconds / 3600);
    const m = Math.floor((seconds % 3600) / 60);
    const s = Math.floor(seconds % 60);

    if (h > 0) {
        return `${h}:${m.toString().padStart(2, '0')}:${s.toString().padStart(2, '0')}`;
    }
    return `${m}:${s.toString().padStart(2, '0')}`;
}

interface GalleryItemProps {
    item: ImgData;
    size: { width: number; height: number };
    onClick: () => void;
}

export const GalleryItem = memo(function GalleryItem({ item, size, onClick }: GalleryItemProps) {
    const isVideo = item.imageType === 'video';
    const isPlayable = isVideo && item.playable !== false;

    const handleClick = () => {
        onClick();
    };

    const handleKeyDown = (e: React.KeyboardEvent) => {
        if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault();
            handleClick();
        }
    };

    const getAriaLabel = () => {
        if (item.imageType === 'directory') {
            return `Open folder ${item.name}`;
        }
        if (isVideo) {
            const base = isPlayable ? `Play video ${item.name}` : `View ${item.name}`;
            return item.durationSec && item.durationSec > 0
                ? `${base}, ${formatDuration(item.durationSec)}`
                : base;
        }
        return `View image ${item.name}`;
    };

    return (
        <div
            style={{ ...size, position: "relative" }}
            className={`group ${isVideo && !isPlayable ? 'opacity-60' : ''} cursor-pointer ${FOCUS_RING_SURFACE_INSET}`}
            onClick={handleClick}
            role="button"
            tabIndex={0}
            data-testid={isVideo ? 'gallery-video-item' : undefined}
            aria-label={getAriaLabel()}
            onKeyDown={handleKeyDown}
        >
            {/* Simple container with subtle interactions */}
            <div className="overflow-hidden bg-fill hover:bg-fill-hover transition-colors duration-200 w-full h-full relative">
                <img
                    src={item.src}
                    alt={item.name}
                    className="w-full h-full object-cover"
                    loading="lazy"
                />

            {/* Video Overlay */}
            {isVideo && (
                <>
                    <div className="absolute inset-0 flex items-center justify-center bg-black/10 group-hover:bg-black/20 transition-colors">
                        <div className={`p-3 rounded-full bg-overlay backdrop-blur-xs border border-overlay-line text-on-overlay shadow-lg ${isPlayable ? 'group-hover:scale-110 transition-transform' : 'opacity-70'}`}>
                            {isPlayable ? (
                                <Play className="w-6 h-6 fill-on-overlay" aria-hidden="true" />
                            ) : (
                                <Video className="w-6 h-6" aria-hidden="true" />
                            )}
                        </div>
                    </div>
                        {item.durationSec && item.durationSec > 0 ? (
                            <div
                                aria-hidden="true"
                                className="absolute bottom-2 right-2 px-1.5 py-0.5 rounded-ui-sm bg-overlay backdrop-blur-md border border-overlay-line"
                            >
                                <span className="text-[10px] font-medium tracking-wide text-on-overlay">
                                    {formatDuration(item.durationSec)}
                                </span>
                            </div>
                        ) : (
                            <div
                                aria-hidden="true"
                                className="absolute top-2 right-2 px-1.5 py-0.5 rounded-ui-sm bg-overlay backdrop-blur-md border border-overlay-line"
                            >
                                <div className="flex items-center gap-1 text-on-overlay">
                                    <Video className="w-3 h-3" aria-hidden="true" />
                                    <span className="text-[10px] font-medium tracking-wide uppercase">
                                        Video
                                    </span>
                                </div>
                            </div>
                        )}
                    </>
                )}
            </div>

            {/* Directory Overlay */}
            {item.imageType === 'directory' && (
                <div className="absolute inset-x-0 bottom-0 p-2 bg-overlay-strong backdrop-blur-xs pointer-events-none">
                    <div className="flex items-center gap-1.5 text-on-overlay">
                        <FolderOpen className="w-3.5 h-3.5" aria-hidden="true" />
                        <span className="text-xs font-medium truncate leading-tight">{item.name}</span>
                    </div>
                </div>
            )}
        </div>
    );
});
