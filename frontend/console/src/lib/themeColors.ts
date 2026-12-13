// Literal theme colors for libraries that cannot read CSS custom properties
// (xterm.js paints on canvas; Mermaid does color math on its inputs).
// Everything else uses the tokens in app.css. tests/themeColors.test.ts keeps
// these in step with those tokens.

export const themeColors = {
  surfaceBase: '#0c0e17',
  surface: '#151824',
  surfaceElevated: '#1d2131',
  surfaceHover: '#252a3d',
  surfaceInset: '#10121d',
  borderDefault: '#373c53',
  borderStrong: '#565d7a',
  textPrimary: '#f5f5ff',
  textSecondary: '#bbc0d5',
  textTertiary: '#989fb9',
  primary: '#b8abff',
  primaryHover: '#cec5ff',
  primaryContrast: '#181331',
} as const

// Terminal: midnight background, lavender cursor, and an ANSI palette tuned
// to the same cool neutrals.
export const terminalTheme = {
  background: themeColors.surfaceInset,
  foreground: themeColors.textPrimary,
  cursor: themeColors.primary,
  cursorAccent: themeColors.primaryContrast,
  selectionBackground: '#443962',
  selectionForeground: '#ffffff',
  black: '#151824',
  red: '#ff6b6b',
  green: '#3ee07f',
  yellow: '#f5c542',
  blue: '#5cb8ff',
  magenta: '#c792ea',
  cyan: '#3fd4b4',
  white: themeColors.textPrimary,
  brightBlack: '#5b646d',
  brightWhite: '#ffffff',
} as const

// xterm search decorations accept only #RRGGBB.
export const terminalSearchDecorations = {
  matchBackground: '#443962',
  matchBorder: themeColors.primary,
  matchOverviewRuler: themeColors.primary,
  activeMatchBackground: themeColors.primary,
  activeMatchBorder: '#ffffff',
  activeMatchColorOverviewRuler: '#ffffff',
} as const

export const mermaidThemeVariables = {
  darkMode: true,
  background: themeColors.surface,
  // Graphite nodes with green edges: light text stays readable.
  primaryColor: themeColors.surfaceElevated,
  primaryTextColor: themeColors.textPrimary,
  primaryBorderColor: themeColors.primary,
  lineColor: themeColors.textTertiary,
  secondaryColor: themeColors.surfaceHover,
  tertiaryColor: themeColors.surface,
} as const
