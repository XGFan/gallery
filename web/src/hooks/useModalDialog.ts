import { useEffect, useLayoutEffect, useRef } from "react";
import type { MouseEvent, RefObject, SyntheticEvent } from "react";

export type FocusTarget = RefObject<HTMLElement | null> | (() => HTMLElement | null);

export interface UseModalDialogOptions {
  initialFocus?: FocusTarget;
  shouldReturnFocus?: boolean | (() => boolean);
}

function resolveFocusTarget(target?: FocusTarget): HTMLElement | null {
  if (!target) return null;
  return typeof target === "function" ? target() : target.current;
}

/**
 * Props for a full-viewport native `<dialog>`.
 * showModal() makes the page behind inert and stacks dialogs; this adds closing
 * on Escape / backdrop click and handing focus back afterwards. Safari doesn't
 * focus buttons on click, so pass `returnFocusTo` instead of relying on the
 * previously focused element.
 */
export function useModalDialog(
  isOpen: boolean,
  onClose: () => void,
  returnFocusTo?: FocusTarget,
  options?: UseModalDialogOptions,
) {
  const ref = useRef<HTMLDialogElement>(null);
  const returnFocusToRef = useRef(returnFocusTo);
  const optionsRef = useRef(options);
  const pressedBackdropRef = useRef(false);

  useLayoutEffect(() => {
    returnFocusToRef.current = returnFocusTo;
    optionsRef.current = options;
  }, [returnFocusTo, options]);

  useEffect(() => {
    const dialog = ref.current;
    if (!isOpen || !dialog) return;
    const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    if (!dialog.open) dialog.showModal();
    // showModal() focuses the first control, which shows a focus ring even when
    // opened by mouse. Focus initialFocus if configured, otherwise the dialog
    // itself so Tab moves directly into the controls.
    (resolveFocusTarget(optionsRef.current?.initialFocus) ?? dialog).focus();

    return () => {
      if (dialog.open) dialog.close();
      const shouldReturn = optionsRef.current?.shouldReturnFocus;
      const allowReturn = typeof shouldReturn === "function" ? shouldReturn() : shouldReturn ?? true;
      if (!allowReturn) return;
      (resolveFocusTarget(returnFocusToRef.current) ?? previousFocus)?.focus();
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
