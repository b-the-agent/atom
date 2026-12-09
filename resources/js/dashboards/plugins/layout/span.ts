/** The grid-column style for a `span` prop, for children of a Grid. */
export function spanStyle(span: unknown): string | undefined {
    return typeof span === 'number' && span > 1
        ? `grid-column: span ${Math.min(span, 4)} / span ${Math.min(span, 4)}`
        : undefined;
}

export const gaps: Record<string, string> = { sm: 'gap-2', md: 'gap-4', lg: 'gap-6' };
