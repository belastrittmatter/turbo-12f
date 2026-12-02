/**
 * Canonical Obsidian + Plum + Electric Orchid tokens for turbo-12f TS/React surfaces.
 */

export const turboTokens = {
  brand: {
    name: 'turbo-12f',
    organization: 'CONE Orgs',
    markVariant: 'R1C2 Parallel Lanes',
    tightViewBox: '0 0 240 120',
    shearAngleDeg: -26.565,
  },
  dark: {
    background: '#0c0c0c',
    foreground: '#ffffff',
    mutedForeground: '#c2c2c2',
    card: '#131014',
    popover: '#161217',
    muted: '#18131a',
    secondary: '#1e1620',
    border: 'rgba(84, 53, 84, 0.58)',
    input: '#745b74',
    scrollbarThumb: '#745b74',
    plumRule: '#543554',
    primary: '#ff96ff',
    primaryForeground: '#0c0c0c',
    accent: 'rgba(255, 150, 255, 0.13)',
    info: '#60a5fa',
    success: '#4ade80',
    warning: '#fbbf24',
    danger: '#fb7185',
    charts: ['#ff96ff', '#a78bfa', '#60a5fa', '#4ade80', '#fbbf24'] as const,
    roles: { po: '#c084fc', lead: '#2dd4bf', dev: '#fb923c', qa: '#a3e635', ops: '#818cf8' },
  },
  light: {
    background: '#faf8fa',
    foreground: '#141016',
    mutedForeground: '#554a59',
    card: '#f3eef4',
    popover: '#ffffff',
    muted: '#efe9f0',
    secondary: '#ede4ef',
    border: '#dfd3e2',
    input: '#9c79a0',
    scrollbarThumb: '#9c79a0',
    plumRule: '#b88fbc',
    primary: '#9e219e',
    primaryForeground: '#ffffff',
    accent: 'rgba(158, 33, 158, 0.09)',
    info: '#245fe2',
    success: '#147839',
    warning: '#a94e08',
    danger: '#be123c',
    charts: ['#9e219e', '#6d28d9', '#2563eb', '#15803d', '#b45309'] as const,
    roles: { po: '#9333ea', lead: '#0f756d', dev: '#ba3e0c', qa: '#48750e', ops: '#4f46e5' },
  },
  signature: {
    dashedDivider: '2px dashed #543554',
    footerTrimHeightPx: 10,
    superellipseExponent: 1.333,
    radiusBaseRem: 0.625,
  },
} as const;

export type TurboThemeMode = 'dark' | 'light';
export type TurboPalette = (typeof turboTokens)[TurboThemeMode];
