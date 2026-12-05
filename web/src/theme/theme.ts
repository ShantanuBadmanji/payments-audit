import { createTheme, type CSSVariablesResolver, type MantineColorsTuple } from '@mantine/core';

// Shade 6 is the spec's --color-primary; shade 7 is --color-primary-strong,
// used for filled buttons so white text meets 4.5:1. Hover goes one darker.
const pamsTeal: MantineColorsTuple = [
  '#e6f6f4',
  '#c9ebe7',
  '#a1dcd5',
  '#74cbc1',
  '#4fbcb0',
  '#36ad9f',
  '#2a9d8f',
  '#1f7a6f',
  '#186359',
  '#114a43',
];

// Spec --color-secondary (#264653) at shade 6.
const pamsSlate: MantineColorsTuple = [
  '#eef3f5',
  '#d5e1e6',
  '#b3c8d0',
  '#8eacb8',
  '#6b8f9d',
  '#4c7382',
  '#264653',
  '#203c47',
  '#1a313a',
  '#13252c',
];

// Spec --color-accent (#e76f51) at shade 5. White text needs shade 8 or darker.
const pamsCoral: MantineColorsTuple = [
  '#fdeee9',
  '#fad6cb',
  '#f5b6a2',
  '#f09479',
  '#eb7f60',
  '#e76f51',
  '#d45a3c',
  '#b84a30',
  '#9a3d27',
  '#7c301e',
];

export const theme = createTheme({
  primaryColor: 'pamsTeal',
  primaryShade: 7,
  colors: { pamsTeal, pamsSlate, pamsCoral },
  black: '#333333', // --color-text
  white: '#ffffff', // --color-bg
  fontFamily: 'var(--font-sans)',
  headings: { fontFamily: 'var(--font-heading)', fontWeight: '600' },
  fontSizes: {
    sm: 'calc(var(--text-base) * 0.875)',
    md: 'var(--text-base)',
    lg: 'var(--text-lg)',
    xl: 'var(--text-xl)',
  },
  spacing: {
    xs: 'var(--spacing-xs)',
    sm: 'var(--spacing-sm)',
    md: 'var(--spacing-md)',
    lg: 'var(--spacing-lg)',
    xl: 'var(--spacing-xl)',
  },
  radius: {
    sm: 'var(--radius-sm)',
    md: 'var(--radius-md)',
    lg: 'var(--radius-lg)',
  },
  defaultRadius: 'md',
  shadows: {
    sm: 'var(--shadow-sm)',
    md: 'var(--shadow-md)',
  },
  focusRing: 'auto',
  cursorType: 'pointer',
  components: {
    Paper: { defaultProps: { shadow: 'sm', radius: 'md' } },
    Card: { defaultProps: { shadow: 'sm', radius: 'md', withBorder: true } },
  },
});

// Mantine's default error red (red.6) and dimmed gray fail AA as text on
// white; use the tokens' darker shades.
export const cssVariablesResolver: CSSVariablesResolver = () => ({
  variables: {},
  light: {
    '--mantine-color-error': 'var(--color-error-text)',
    '--mantine-color-body': 'var(--color-surface)',
    '--mantine-color-text': 'var(--color-text)',
    '--mantine-color-dimmed': 'var(--color-text-muted)',
  },
  dark: {},
});
