/** The grid-column style for a `span` prop, for children of a Grid. */
export function spanStyle(span: unknown): string | undefined {
    return typeof span === 'number' && span > 1
        ? `grid-column: span ${Math.min(span, 4)} / span ${Math.min(span, 4)}`
        : undefined;
}

/** Spacing in steps of the theme's density, so every gap and padding scales together. */
export function space(steps: number): string {
    return `calc(var(--dash-space, 0.25rem) * ${steps})`;
}

const gapSteps: Record<string, number> = { sm: 2, md: 4, lg: 6 };

export function gap(size: string | undefined): string {
    return `gap: ${space(gapSteps[size ?? 'md'] ?? 4)}`;
}
