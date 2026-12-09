import { z } from 'zod';

// CSS colors only: hex, or a color function of numbers. No url(), var() or keywords.
const color = z
    .string()
    .max(64)
    .regex(
        /^(?:#[0-9a-fA-F]{3,8}|(?:rgb|rgba|hsl|hsla|oklch|oklab)\([-0-9.,%\s/deg]*\))$/,
        'A hex or rgb/hsl/oklch color',
    );

export const themeColors = [
    'canvas',
    'surface',
    'hover',
    'line',
    'lineStrong',
    'control',
    'fg',
    'fgMuted',
    'fgSubtle',
    'accent',
    'danger',
    'warn',
] as const;

export type ThemeColor = (typeof themeColors)[number];

/**
 * A dashboard's look. Every component draws with these tokens, so changing
 * one changes it everywhere on the page. A preset gives the starting values
 * and the rest override them.
 */
export const themeSchema = z.object({
    preset: z.string().max(40).optional().describe('A registered preset to start from.'),
    scheme: z.enum(['dark', 'light']).optional(),
    colors: z
        .object(
            Object.fromEntries(themeColors.map((c) => [c, color.optional()])) as Record<
                ThemeColor,
                z.ZodOptional<typeof color>
            >,
        )
        .partial()
        .optional()
        .describe(
            'canvas is the page, surface fills cards and controls, line draws borders, fg is text, accent draws charts and highlights.',
        ),
    font: z.enum(['sans', 'mono', 'serif', 'system']).optional(),
    radius: z.number().min(0).max(24).optional().describe('Corner radius of cards in px; controls use about half.'),
    density: z.enum(['compact', 'comfortable', 'spacious']).optional(),
    cards: z.enum(['outlined', 'filled', 'flat']).optional().describe('How Card draws: border, fill, or neither.'),
    css: z
        .string()
        .max(20_000)
        .optional()
        .describe(
            'Raw CSS for this page only, applied after the tokens. Every element renders inside [data-element="<key>"][data-type="<Type>"] with display: contents, so style its box with [data-element="<key>"] > *. No url(), @import or backslash escapes.',
        ),
});

export type Theme = z.infer<typeof themeSchema>;
export type ThemeTokens = Required<Omit<Theme, 'preset' | 'colors'>> & { colors: Record<ThemeColor, string> };

export const baseTheme: ThemeTokens = {
    scheme: 'dark',
    colors: {
        canvas: 'oklch(0.155 0 0)',
        surface: 'oklch(0.195 0 0)',
        hover: 'oklch(0.225 0 0)',
        line: 'oklch(0.265 0 0)',
        lineStrong: 'oklch(0.36 0 0)',
        control: 'oklch(0.52 0 0)',
        fg: 'oklch(0.965 0 0)',
        fgMuted: 'oklch(0.74 0 0)',
        fgSubtle: 'oklch(0.62 0 0)',
        accent: 'oklch(0.965 0 0)',
        danger: 'oklch(0.72 0.18 24)',
        warn: 'oklch(0.83 0.14 82)',
    },
    font: 'sans',
    radius: 8,
    density: 'comfortable',
    cards: 'outlined',
    css: '',
};

const fonts: Record<ThemeTokens['font'], string> = {
    sans: "'Geist Variable', ui-sans-serif, system-ui, sans-serif",
    mono: "'Geist Mono Variable', ui-monospace, SFMono-Regular, Menlo, monospace",
    serif: "ui-serif, Georgia, 'Times New Roman', serif",
    system: 'system-ui, -apple-system, Segoe UI, sans-serif',
};

const space: Record<ThemeTokens['density'], string> = {
    compact: '0.1875rem',
    comfortable: '0.25rem',
    spacious: '0.3125rem',
};

/** Merges a spec's theme over its preset and the base. Invalid fields are dropped, so a bad value never breaks the page. */
export function resolveTheme(raw: unknown, presets: Record<string, Theme>): ThemeTokens {
    const parsed = themeSchema.safeParse(raw ?? {});
    const theme: Theme = parsed.success ? parsed.data : {};
    const preset = theme.preset ? (presets[theme.preset] ?? {}) : {};
    const pick = <K extends keyof Theme>(k: K) => theme[k] ?? preset[k];
    return {
        scheme: pick('scheme') ?? baseTheme.scheme,
        font: pick('font') ?? baseTheme.font,
        radius: pick('radius') ?? baseTheme.radius,
        density: pick('density') ?? baseTheme.density,
        cards: pick('cards') ?? baseTheme.cards,
        // A preset's CSS first, so the page's own rules win.
        css: [preset.css, theme.css].filter(Boolean).join('\n'),
        colors: { ...baseTheme.colors, ...preset.colors, ...theme.colors } as Record<ThemeColor, string>,
    };
}

/** The CSS custom properties that apply a theme to everything inside the element that carries them. */
export function themeVars(t: ThemeTokens): Record<string, string> {
    const c = t.colors;
    const card =
        t.cards === 'filled'
            ? { bg: c.surface, border: 'transparent' }
            : t.cards === 'flat'
              ? { bg: 'transparent', border: 'transparent' }
              : { bg: 'transparent', border: c.line };
    return {
        'color-scheme': t.scheme,
        '--color-canvas': c.canvas,
        '--color-chrome': c.canvas,
        '--color-raised': c.surface,
        '--color-hover': c.hover,
        '--color-line': c.line,
        '--color-line-strong': c.lineStrong,
        '--color-control': c.control,
        '--color-fg': c.fg,
        '--color-fg-muted': c.fgMuted,
        '--color-fg-subtle': c.fgSubtle,
        '--color-accent': c.accent,
        '--color-danger': c.danger,
        '--color-warn': c.warn,
        '--font-sans': fonts[t.font],
        '--radius-lg': `${t.radius}px`,
        '--radius-md': `${Math.round(t.radius * 0.6)}px`,
        '--radius-sm': `${Math.round(t.radius * 0.4)}px`,
        '--dash-space': space[t.density],
        '--dash-card-bg': card.bg,
        '--dash-card-border': card.border,
        // ui-sdk reads these, and :root resolved them from the console's tokens.
        '--ui-background': c.canvas,
        '--ui-foreground': c.fg,
        '--ui-muted': c.hover,
        '--ui-muted-foreground': c.fgMuted,
        '--ui-border': c.line,
        '--ui-input': c.control,
        '--ui-primary': c.accent,
        '--ui-primary-foreground': c.canvas,
        '--ui-destructive': c.danger,
        '--ui-ring': c.accent,
        '--ui-ring-border': c.accent,
        '--ui-radius': `${Math.round(t.radius * 0.6)}px`,
        '--ui-font-sans': fonts[t.font],
    };
}

export function themeStyle(t: ThemeTokens): string {
    return Object.entries(themeVars(t))
        .map(([k, v]) => `${k}: ${v}`)
        .join('; ');
}

// Anything that could load a resource from elsewhere, which on a public page
// would tell a third party who is looking, or read the page out through selectors.
const fetches = /url\(|image-set\(|image\(|element\(|src\(|@import|@font-face|@namespace|\\/i;

/**
 * Rewrites a page's CSS so it can only style elements inside `scope`. Each
 * style rule goes inside `@scope`, whose rules never match an element outside
 * it, and at-rules that act on the whole document are dropped. Keyframes are
 * global, so they must be named dash-*. Rules the browser can't parse vanish
 * when it parses them, so a stray brace can't close the scope early.
 */
export function scopeCSS(css: string, scope: string): string {
    if (!css.trim() || typeof CSSStyleSheet === 'undefined' || fetches.test(css)) {
        return '';
    }
    const sheet = new CSSStyleSheet();
    try {
        sheet.replaceSync(css);
    } catch {
        return '';
    }
    const scoped = (rules: CSSRuleList): string =>
        Array.from(rules)
            .map((rule) => {
                if (rule instanceof CSSStyleRule) {
                    return `@scope (${scope}) { ${rule.cssText} }`;
                }
                if (rule instanceof CSSMediaRule) {
                    return `@media ${rule.conditionText} { ${scoped(rule.cssRules)} }`;
                }
                if (rule instanceof CSSSupportsRule) {
                    return `@supports ${rule.conditionText} { ${scoped(rule.cssRules)} }`;
                }
                if (typeof CSSContainerRule !== 'undefined' && rule instanceof CSSContainerRule) {
                    return `@container ${rule.conditionText} { ${scoped(rule.cssRules)} }`;
                }
                if (rule instanceof CSSKeyframesRule && rule.name.startsWith('dash-')) {
                    return rule.cssText;
                }
                return '';
            })
            .filter((text) => text && !fetches.test(text))
            .join('\n');
    return scoped(sheet.cssRules);
}
