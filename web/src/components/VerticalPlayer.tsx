import React, { useState, useRef, useEffect, useCallback } from 'react';
import { motion, AnimatePresence, PanInfo } from 'framer-motion';
import { ImgData } from '../dto';
import { X, Volume2, VolumeX, Play, Pause, ChevronUp, ChevronDown } from 'lucide-react';
import { Button } from './ui/Button';
import { cn } from './ui/cn';

const formatTime = (time: number) => {
  if (!time || isNaN(time)) return "0:00";
  const m = Math.floor(time / 60);
  const s = Math.floor(time % 60);
  return `${m}:${s.toString().padStart(2, '0')}`;
};

interface VideoProgressBarProps {
  videoRef: React.RefObject<HTMLVideoElement | null>;
  progressCache: React.MutableRefObject<Record<string, number>>;
  videoKey: string;
}

function VideoProgressBar({ videoRef, progressCache, videoKey }: VideoProgressBarProps) {
  const [currentTime, setCurrentTime] = useState(0);
  const [duration, setDuration] = useState(0);
  const [isDragging, setIsDragging] = useState(false);
  const progressBarRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const video = videoRef.current;
    if (!video) return;

    if (video.readyState >= 1) {
      setDuration(video.duration);
    }

    const cachedTime = progressCache.current[videoKey] || 0;
    setCurrentTime(cachedTime);

    const handleTimeUpdate = () => {
      if (!isDragging) {
        setCurrentTime(video.currentTime);
        progressCache.current[videoKey] = video.currentTime;
      }
    };

    const handleLoadedMetadata = () => {
      setDuration(video.duration);
    };

    video.addEventListener('timeupdate', handleTimeUpdate);
    video.addEventListener('loadedmetadata', handleLoadedMetadata);
    return () => {
      video.removeEventListener('timeupdate', handleTimeUpdate);
      video.removeEventListener('loadedmetadata', handleLoadedMetadata);
    };
  }, [isDragging, videoRef, progressCache, videoKey]);

  const seekTo = (time: number) => {
    setCurrentTime(time);
    if (videoRef.current) {
      videoRef.current.currentTime = time;
      progressCache.current[videoKey] = time;
    }
  };

  const handlePointerSeek = (e: React.PointerEvent<HTMLDivElement> | React.MouseEvent<HTMLDivElement>) => {
    if (!progressBarRef.current) return;
    const rect = progressBarRef.current.getBoundingClientRect();
    const x = Math.max(0, Math.min(e.clientX - rect.left, rect.width));
    const percentage = x / rect.width;
    return percentage * duration;
  };

  if (duration <= 0) return null;

  return (
    <div className="w-full max-w-md pointer-events-auto flex flex-col items-center">
      <div className="flex justify-between w-full text-xs text-on-overlay mb-2 font-mono drop-shadow-md">
         <span>{formatTime(currentTime)}</span>
         <span>{formatTime(duration)}</span>
      </div>
      <div
        ref={progressBarRef}
        className="w-full h-6 flex items-center cursor-pointer group rounded-full focus:outline-hidden focus-visible:ring-2 focus-visible:ring-line-strong"
        role="slider"
        tabIndex={0}
        aria-label="Seek video"
        aria-valuenow={duration > 0 ? Math.round((currentTime / duration) * 100) : 0}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuetext={`${formatTime(currentTime)} of ${formatTime(duration)}`}
        onKeyDown={(e) => {
          if (e.key === 'ArrowRight') {
            e.preventDefault();
            e.stopPropagation();
            seekTo(Math.min(duration, currentTime + 5));
          } else if (e.key === 'ArrowLeft') {
            e.preventDefault();
            e.stopPropagation();
            seekTo(Math.max(0, currentTime - 5));
          } else if (e.key === 'Home') {
            e.preventDefault();
            e.stopPropagation();
            seekTo(0);
          } else if (e.key === 'End') {
            e.preventDefault();
            e.stopPropagation();
            seekTo(duration);
          }
        }}
        onClick={(e) => {
          e.stopPropagation();
          const newTime = handlePointerSeek(e);
          if (newTime !== undefined) seekTo(newTime);
        }}
        onPointerDown={(e) => {
          e.stopPropagation();
          e.currentTarget.setPointerCapture(e.pointerId);
          setIsDragging(true);
          const newTime = handlePointerSeek(e);
          if (newTime !== undefined) setCurrentTime(newTime);
        }}
        onPointerMove={(e) => {
          if (isDragging) {
            e.stopPropagation();
            const newTime = handlePointerSeek(e);
            if (newTime !== undefined) setCurrentTime(newTime);
          }
        }}
        onPointerUp={(e) => {
          e.stopPropagation();
          e.currentTarget.releasePointerCapture(e.pointerId);
          setIsDragging(false);
          const newTime = handlePointerSeek(e);
          if (newTime !== undefined) seekTo(newTime);
        }}
        onPointerCancel={(e) => {
          e.stopPropagation();
          e.currentTarget.releasePointerCapture(e.pointerId);
          setIsDragging(false);
        }}
      >
        <div className="w-full h-1.5 bg-overlay-fill-hover rounded-full relative group-hover:h-2 transition-all shadow-xs pointer-events-none">
          <div
            className="absolute left-0 top-0 bottom-0 bg-on-overlay rounded-full"
            style={{ width: `${(currentTime / duration) * 100}%` }}
          >
            <div className="absolute right-0 top-1/2 -translate-y-1/2 w-4 h-4 bg-on-overlay rounded-full opacity-0 group-hover:opacity-100 transition-opacity translate-x-1/2 shadow-md" />
          </div>
        </div>
      </div>
    </div>
  );
}

interface ThinProgressBarProps {
  videoRef: React.RefObject<HTMLVideoElement | null>;
}

function ThinProgressBar({ videoRef }: ThinProgressBarProps) {
  const [progress, setProgress] = useState(0);

  useEffect(() => {
    const video = videoRef.current;
    if (!video) return;

    const handleTimeUpdate = () => {
      if (video.duration > 0) {
        setProgress((video.currentTime / video.duration) * 100);
      }
    };

    video.addEventListener('timeupdate', handleTimeUpdate);
    return () => {
      video.removeEventListener('timeupdate', handleTimeUpdate);
    };
  }, [videoRef]);

  if (progress <= 0) return null;

  return (
    <div className="absolute bottom-0 left-0 right-0 h-[2px] bg-overlay-line z-40 pointer-events-none">
      <div
        className="h-full bg-on-overlay-2"
        style={{ width: `${progress}%` }}
      />
    </div>
  );
}

export interface VerticalPlayerProps {
  items: ImgData[];
  initialIndex: number;
  onClose: () => void;
}

const SWIPE_THRESHOLD = 100;
const SWIPE_VELOCITY_THRESHOLD = 500;
const WHEEL_THRESHOLD = 30;
const WHEEL_COOLDOWN = 500;

export default function VerticalPlayer({ items, initialIndex, onClose }: VerticalPlayerProps) {
  const [index, setIndex] = useState(initialIndex);
  const [direction, setDirection] = useState(0);
  const [isMuted, setIsMuted] = useState(false);
  const [isPlaying, setIsPlaying] = useState(true);
  const [showControls, setShowControls] = useState(false);
  const [showMuteHint, setShowMuteHint] = useState(false);
  const [videoError, setVideoError] = useState(false);
  const dialogRef = useRef<HTMLDivElement | null>(null);
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const lastWheelTime = useRef(0);
  const progressCache = useRef<Record<string, number>>({});
  const isMutedRef = useRef(isMuted);

  const currentItem = items[index];

  useEffect(() => {
    const previousActiveElement = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    dialogRef.current?.focus({ preventScroll: true });
    return () => {
      if (previousActiveElement && previousActiveElement.isConnected) {
        previousActiveElement.focus();
      }
    };
  }, []);

  useEffect(() => {
    isMutedRef.current = isMuted;
  }, [isMuted]);

  useEffect(() => {
    const originalStyle = window.getComputedStyle(document.body).overflow;
    document.body.style.overflow = 'hidden';
    return () => {
      document.body.style.overflow = originalStyle;
    };
  }, []);

  useEffect(() => {
    setShowMuteHint(false);
    setVideoError(false);
    setIsPlaying(true);

    if (currentItem.imageType === 'video' && videoRef.current) {
        const video = videoRef.current;
        video.muted = isMutedRef.current;

        const cachedTime = progressCache.current[currentItem.key] || 0;
        video.currentTime = cachedTime;

        const playPromise = video.play();
        if (playPromise !== undefined) {
            playPromise.catch(error => {
                console.warn("Autoplay failed", error);
                if (!isMutedRef.current) {
                    setIsMuted(true);
                    video.muted = true;
                    video.play().then(() => {
                         setShowMuteHint(true);
                    }).catch(e => console.error("Muted autoplay also failed", e));
                }
            });
        }
    }
  }, [currentItem.imageType, currentItem.key]);

  useEffect(() => {
      if (videoRef.current) {
          videoRef.current.muted = isMuted;
      }
  }, [isMuted]);

  useEffect(() => {
      if (videoRef.current) {
          if (isPlaying) videoRef.current.play().catch(() => {});
          else videoRef.current.pause();
      }
  }, [isPlaying]);

  useEffect(() => {
      if (currentItem.imageType !== 'video') {
          videoRef.current = null;
      }
  }, [currentItem.imageType]);

  const paginate = useCallback((newDirection: number) => {
    setDirection(newDirection);
    setIndex((prevIndex) => {
      let nextIndex = prevIndex + newDirection;
      if (nextIndex < 0) nextIndex = items.length - 1;
      if (nextIndex >= items.length) nextIndex = 0;
      return nextIndex;
    });
  }, [items.length]);

  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        onClose();
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        if (items.length > 1) {
          paginate(-1);
        }
      } else if (e.key === 'ArrowDown') {
        e.preventDefault();
        if (items.length > 1) {
          paginate(1);
        }
      } else if (e.key === 'Tab') {
        // The page behind stays in the tab order: wrap at both ends to keep focus inside.
        const dialog = dialogRef.current;
        if (!dialog) return;
        const stops = [...dialog.querySelectorAll<HTMLElement>('button, [tabindex="0"]')]
          .filter((el) => el.getClientRects().length > 0);
        const active = document.activeElement;
        const edge = e.shiftKey ? stops[0] : stops[stops.length - 1];
        if (!dialog.contains(active) || active === edge || (e.shiftKey && active === dialog)) {
          e.preventDefault();
          (e.shiftKey ? stops[stops.length - 1] : stops[0]).focus();
        }
      }
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [items.length, onClose, paginate]);

  const handleDragEnd = (_: MouseEvent | TouchEvent | PointerEvent, { offset, velocity }: PanInfo) => {
    const swipe = offset.y;
    const swipeVelocity = velocity.y;

    if (swipe < -SWIPE_THRESHOLD || swipeVelocity < -SWIPE_VELOCITY_THRESHOLD) {
      paginate(1);
    } else if (swipe > SWIPE_THRESHOLD || swipeVelocity > SWIPE_VELOCITY_THRESHOLD) {
      paginate(-1);
    }
  };

  const handleToggle = (e: React.MouseEvent | React.KeyboardEvent, action: 'mute' | 'play') => {
      e.stopPropagation();
      if (action === 'mute') {
          setIsMuted(prev => !prev);
          setShowMuteHint(false);
      } else {
          setIsPlaying(prev => !prev);
      }
  };

  const handleContentClick = () => {
      setShowControls(!showControls);
  };

  const handleWheel = useCallback((e: React.WheelEvent) => {
    const now = Date.now();
    if (now - lastWheelTime.current < WHEEL_COOLDOWN) return;

    const deltaY = e.deltaY;

    if (Math.abs(deltaY) > WHEEL_THRESHOLD) {
        if (deltaY > 0) {
            paginate(1);
        } else {
            paginate(-1);
        }
        lastWheelTime.current = now;
    }
  }, [paginate]);

  const variants = {
    enter: (direction: number) => ({
      y: direction > 0 ? '100%' : '-100%',
      zIndex: 0,
      opacity: 1
    }),
    center: {
      zIndex: 1,
      y: 0,
      opacity: 1
    },
    exit: (direction: number) => ({
      zIndex: 0,
      y: direction < 0 ? '100%' : '-100%',
      opacity: 1
    })
  };

  return (
    <div
      ref={dialogRef}
      className="fixed inset-0 bg-black z-50 overflow-hidden overscroll-contain focus:outline-hidden"
      data-testid="vertical-player"
      onClick={handleContentClick}
      onWheel={handleWheel}
      role="dialog"
      aria-modal="true"
      aria-label="Media player"
      tabIndex={-1}
    >
      <button
        type="button"
        aria-label="Close player"
        className="absolute top-4 right-4 z-50 p-2 text-on-overlay-2 hover:text-on-overlay bg-overlay rounded-full focus:outline-hidden focus:ring-2 focus:ring-line-strong"
        onClick={(e) => { e.stopPropagation(); onClose(); }}
      >
        <X size={24} aria-hidden="true" />
      </button>

      <button
        type="button"
        aria-expanded={showControls}
        className="sr-only focus:not-sr-only focus:absolute focus:top-4 focus:right-16 focus:z-50 focus:px-3 focus:py-2 focus:rounded-full focus:bg-overlay-strong focus:text-on-overlay focus:border focus:border-overlay-line focus:text-sm focus:outline-hidden focus:ring-2 focus:ring-line-strong"
        onClick={(e) => {
          e.stopPropagation();
          setShowControls((prev) => !prev);
        }}
      >
        {showControls ? 'Hide playback controls' : 'Show playback controls'}
      </button>

      {items.length > 1 && (
        // On touch screens swiping does this: shown there only along with the other controls.
        <div className={cn('absolute right-4 top-1/2 -translate-y-1/2 z-50 flex flex-col gap-3', !showControls && 'pointer-coarse:hidden')}>
          <Button
            type="button"
            variant="glass-icon"
            size="icon"
            className="rounded-full w-10 h-10"
            aria-label="Previous item"
            onClick={(e) => {
              e.stopPropagation();
              paginate(-1);
            }}
          >
            <ChevronUp size={20} aria-hidden="true" />
          </Button>
          <Button
            type="button"
            variant="glass-icon"
            size="icon"
            className="rounded-full w-10 h-10"
            aria-label="Next item"
            onClick={(e) => {
              e.stopPropagation();
              paginate(1);
            }}
          >
            <ChevronDown size={20} aria-hidden="true" />
          </Button>
        </div>
      )}

      <AnimatePresence initial={false} custom={direction}>
        <motion.div
          key={index}
          custom={direction}
          variants={variants}
          initial="enter"
          animate="center"
          exit="exit"
          transition={{
            y: { type: "spring", stiffness: 300, damping: 30 },
            opacity: { duration: 0.2 }
          }}
          drag="y"
          dragConstraints={{ top: 0, bottom: 0 }}
          dragElastic={0.2}
          onDragEnd={handleDragEnd}
          className="absolute inset-0 flex items-center justify-center w-full h-full"
          data-testid={`slide-${index}`}
          data-key={currentItem.key}
        >
          {currentItem.imageType === 'video' ? (
            videoError ? (
              <div className="w-full h-full flex flex-col items-center justify-center text-on-overlay" data-testid="video-fallback">
                 {currentItem.src && (
                    <img
                      src={currentItem.src}
                      alt={currentItem.name}
                      className="absolute inset-0 w-full h-full object-contain -z-10 opacity-50"
                    />
                 )}
                 <div className="z-10 bg-overlay p-4 rounded-lg flex flex-col items-center gap-2">
                    <span className="text-lg font-medium">视频加载失败</span>
                    <span className="text-sm opacity-70">无法播放此视频</span>
                 </div>
              </div>
            ) : (
            <video
              ref={(el) => {
                if (el) {
                  videoRef.current = el;
                }
              }}
              src={currentItem.videoSrc || currentItem.src}
              poster={currentItem.src}
              className="w-full h-full object-contain max-h-[100dvh]"
              playsInline
              loop
              preload="metadata"
              onError={() => {
                console.error("Video load error", currentItem.videoSrc);
                setVideoError(true);
              }}
            />
            )
          ) : (
            <img
              src={currentItem.src}
              alt={currentItem.name}
              className="w-full h-full object-contain max-h-[100dvh]"
              draggable={false}
            />
          )}
        </motion.div>
      </AnimatePresence>

      <AnimatePresence>
        {showControls && (
          <motion.div
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            exit={{ opacity: 0 }}
            className="absolute bottom-0 left-0 right-0 flex flex-col items-center gap-6 z-40 p-6 pb-12 bg-gradient-to-t from-overlay-strong via-overlay to-transparent pointer-events-none"
          >
            {currentItem.imageType === 'video' && (
              <VideoProgressBar
                 videoRef={videoRef}
                 progressCache={progressCache}
                 videoKey={currentItem.key}
              />
            )}

            <div className="flex justify-center items-center gap-12 pointer-events-auto mt-2">
                 <button
                   type="button"
                   aria-label={isMuted ? 'Unmute video' : 'Mute video'}
                   aria-pressed={isMuted}
                   onClick={(e) => handleToggle(e, 'mute')}
                   className="p-4 bg-overlay-fill rounded-full backdrop-blur-md text-on-overlay hover:bg-overlay-fill-hover transition-colors shadow-lg focus:outline-hidden focus:ring-2 focus:ring-line-strong"
                 >
                     {isMuted ? <VolumeX size={28} aria-hidden="true" /> : <Volume2 size={28} aria-hidden="true" />}
                 </button>
                 <button
                   type="button"
                   aria-label={isPlaying ? 'Pause video' : 'Play video'}
                   aria-pressed={isPlaying}
                   onClick={(e) => handleToggle(e, 'play')}
                   className="p-4 bg-overlay-fill rounded-full backdrop-blur-md text-on-overlay hover:bg-overlay-fill-hover transition-colors shadow-lg focus:outline-hidden focus:ring-2 focus:ring-line-strong"
                 >
                     {isPlaying ? <Pause size={28} aria-hidden="true" /> : <Play size={28} aria-hidden="true" />}
                 </button>
            </div>
          </motion.div>
        )}
      </AnimatePresence>

      {!showControls && currentItem.imageType === 'video' && (
        <ThinProgressBar videoRef={videoRef} />
      )}

      {showMuteHint && (
          <button
            type="button"
            className="absolute top-1/2 left-1/2 -translate-x-1/2 -translate-y-1/2 z-50 px-4 py-2 bg-overlay-strong text-on-overlay rounded-lg pointer-events-auto cursor-pointer flex items-center gap-2 focus:outline-hidden focus:ring-2 focus:ring-line-strong"
            onClick={(e) => handleToggle(e, 'mute')}
          >
              <VolumeX size={16} aria-hidden="true" />
              <span>点击开声</span>
          </button>
      )}

      <div className="absolute top-4 left-4 z-40 text-on-overlay-2 text-xs">
          {index + 1} / {items.length}
      </div>
    </div>
  );
}
