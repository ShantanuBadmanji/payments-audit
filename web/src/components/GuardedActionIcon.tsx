import { ActionIcon, Tooltip, VisuallyHidden, type ActionIconProps } from '@mantine/core';
import { useId, type ReactNode } from 'react';

interface Props extends ActionIconProps {
  /** Why the action isn't available; null when it is. */
  blocker: string | null;
  'aria-label': string;
  onClick: () => void;
  children: ReactNode;
}

/**
 * An icon button that, when blocked, stays focusable and says why: on hover
 * and focus as a tooltip, and to screen readers as its description. (A
 * disabled button gets neither hover nor focus, so its reason would be lost.)
 */
export function GuardedActionIcon({ blocker, onClick, children, ...props }: Props) {
  const id = useId();
  if (!blocker) {
    return (
      <ActionIcon {...props} onClick={onClick}>
        {children}
      </ActionIcon>
    );
  }
  return (
    <>
      <Tooltip label={blocker} withArrow multiline w={240} events={{ hover: true, focus: true, touch: true }}>
        <ActionIcon {...props} data-disabled aria-disabled="true" aria-describedby={id} onClick={(e) => e.preventDefault()}>
          {children}
        </ActionIcon>
      </Tooltip>
      <VisuallyHidden id={id}>{blocker}</VisuallyHidden>
    </>
  );
}
