import { useEffect, useRef } from "react";
import type { RefObject } from "react";
import { Check, Home } from "lucide-react";
import clsx from "clsx";
import type { Crumb } from "../../hooks/useGalleryNav";
import { FOCUS_RING_SURFACE } from "../ui/Button";

interface PathSheetProps {
  isOpen: boolean;
  breadcrumbs: Crumb[];
  onClose: () => void;
  onNavigate: (path: string) => void;
  returnFocusTo?: RefObject<HTMLElement | null>;
}

// Bottom sheet that replaces the horizontal breadcrumb on mobile. The ancestry
// is rendered as a vertical, indented list — one tap jumps to any level, with
// zero horizontal scrolling. Deep paths simply scroll vertically inside.
export default function PathSheet({ isOpen, breadcrumbs, onClose, onNavigate, returnFocusTo }: PathSheetProps) {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const returnFocusToRef = useRef(returnFocusTo);

  useEffect(() => {
    returnFocusToRef.current = returnFocusTo;
  }, [returnFocusTo]);

  useEffect(() => {
    if (!isOpen) return;
    const dialog = dialogRef.current;
    if (!dialog) return;

    const previousFocus =
      document.activeElement instanceof HTMLElement ? document.activeElement : null;

    if (!dialog.open) {
      dialog.showModal();
    }

    return () => {
      if (dialog.open) {
        dialog.close();
      }
      const target = returnFocusToRef.current?.current ?? previousFocus;
      if (target && target.isConnected) {
        target.focus();
      }
    };
  }, [isOpen]);

  if (!isOpen) return null;

  const lastIndex = breadcrumbs.length - 1;

  return (
    <dialog
      ref={dialogRef}
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
      onClick={(e) => {
        if (e.target === e.currentTarget) {
          onClose();
        }
      }}
      aria-label="Path navigation"
      className="fixed inset-0 m-0 h-full w-full max-h-none max-w-none border-0 bg-transparent p-0 text-fg open:flex flex-col justify-end backdrop:bg-scrim backdrop:backdrop-blur-xs backdrop:animate-fade-in outline-hidden"
    >
      <div
        className="relative bg-surface-strong backdrop-ui border-t border-line rounded-t-ui-xl shadow-ui-lg pb-[calc(env(safe-area-inset-bottom,0px)+1rem)] pt-3 px-3 max-h-[70vh] overflow-y-auto custom-scrollbar animate-sheet-up"
      >
        {/* Grabber */}
        <div className="mx-auto mb-3 h-1.5 w-10 rounded-full bg-line-strong" />

        <div className="px-1 pb-1 text-[11px] font-bold uppercase tracking-[0.2em] text-fg-3">
          Path
        </div>

        <ul className="flex flex-col">
          {breadcrumbs.map((crumb, idx) => {
            const isCurrent = idx === lastIndex;
            const isHome = idx === 0;
            return (
              <li key={crumb.path || "home"}>
                <button
                  type="button"
                  onClick={() => {
                    if (!isCurrent) onNavigate(crumb.path);
                    onClose();
                  }}
                  aria-current={isCurrent ? "page" : undefined}
                  className={clsx(
                    "flex w-full items-center gap-3 rounded-ui-md py-3 text-left transition-colors",
                    FOCUS_RING_SURFACE,
                    isCurrent ? "text-fg font-semibold bg-fill-hover" : "text-fg-2 hover:bg-fill active:bg-fill-hover"
                  )}
                  style={{ paddingLeft: `${idx * 18 + 12}px`, paddingRight: "12px" }}
                >
                  {idx > 0 && (
                    <span className="text-fg-3 select-none" aria-hidden="true">
                      └
                    </span>
                  )}
                  {isHome ? (
                    <Home className="w-5 h-5 shrink-0" strokeWidth={2} aria-hidden="true" />
                  ) : null}
                  <span className="truncate flex-1">{isHome ? "Home" : crumb.name}</span>
                  {isCurrent && <Check className="w-4 h-4 shrink-0 text-fg-2" strokeWidth={2.5} aria-hidden="true" />}
                </button>
              </li>
            );
          })}
        </ul>
      </div>
    </dialog>
  );
}
