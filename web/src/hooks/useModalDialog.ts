import { useEffect, useRef } from "react";
import type { MouseEvent, RefObject, SyntheticEvent } from "react";

export type FocusTarget = RefObject<HTMLElement | null> | (() => HTMLElement | null);

/**
 * Props for a full-viewport native `<dialog>` that is only rendered while open.
 * showModal() makes the page behind inert and stacks dialogs; this adds closing
 * on Escape / backdrop click and handing focus back afterwards. Safari doesn't
 * focus buttons on click, so pass `returnFocusTo` instead of relying on the
 * previously focused element.
 */
export function useModalDialog(isOpen: boolean, onClose: () => void, returnFocusTo?: FocusTarget) {
  const ref = useRef<HTMLDialogElement>(null);
  const returnFocusToRef = useRef(returnFocusTo);
  const pressedBackdropRef = useRef(false);

  useEffect(() => {
    returnFocusToRef.current = returnFocusTo;
  }, [returnFocusTo]);

  useEffect(() => {
    const dialog = ref.current;
    if (!isOpen || !dialog) return;
    const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    if (!dialog.open) dialog.showModal();
    // showModal() focuses the first control, which shows a focus ring even when
    // opened by mouse. Focus the dialog itself; Tab then moves into the controls.
    dialog.focus();

    return () => {
      if (dialog.open) dialog.close();
      const target = returnFocusToRef.current;
      ((typeof target === "function" ? target() : target?.current) ?? previousFocus)?.focus();
    };
  }, [isOpen]);

  return {
    ref,
    tabIndex: -1,
    onCancel: (e: SyntheticEvent) => {
      e.preventDefault();
      onClose();
    },
    // A drag between the panel (slider, text selection) and the backdrop, either
    // way, also fires click on the dialog, so require both press and release there.
    onMouseDown: (e: MouseEvent) => {
      pressedBackdropRef.current = e.target === e.currentTarget;
    },
    onMouseUp: (e: MouseEvent) => {
      if (e.target !== e.currentTarget) pressedBackdropRef.current = false;
    },
    onClick: (e: MouseEvent) => {
      if (e.target === e.currentTarget && pressedBackdropRef.current) onClose();
    },
  };
}
