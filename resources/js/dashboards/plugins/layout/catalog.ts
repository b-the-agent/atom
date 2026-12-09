import { z } from 'zod';
import type { ComponentDefs } from '../../types';

const span = z.number().int().min(1).max(4).optional().describe('Columns this takes inside a Grid.');

export const components = {
    Grid: {
        props: z.object({
            columns: z.number().int().min(1).max(6).describe('Columns on wide screens; narrow screens stack.'),
            gap: z.enum(['sm', 'md', 'lg']).optional(),
        }),
        slots: ['default'],
        description: 'Lays children out in equal columns. The usual root of a dashboard.',
        editor: {
            label: 'Grid',
            category: 'Layout',
            hint: 'Equal columns',
            container: true,
            defaults: { columns: 3, gap: 'md' },
        },
    },
    Stack: {
        props: z.object({
            direction: z.enum(['vertical', 'horizontal']),
            gap: z.enum(['sm', 'md', 'lg']).optional(),
            span,
        }),
        slots: ['default'],
        description: 'Stacks children in a column or a wrapping row.',
        editor: {
            label: 'Stack',
            category: 'Layout',
            hint: 'A row or a column',
            container: true,
            defaults: { direction: 'vertical', gap: 'md' },
        },
    },
    Card: {
        props: z.object({
            title: z.string().optional(),
            description: z.string().optional(),
            span,
        }),
        slots: ['default'],
        description: 'A bordered panel that groups related widgets under a title, such as a room.',
        editor: {
            label: 'Card',
            category: 'Layout',
            hint: 'A titled panel',
            container: true,
            defaults: { title: 'Living room' },
        },
    },
    Heading: {
        props: z.object({
            text: z.string(),
            level: z.enum(['1', '2', '3']).optional(),
            span,
        }),
        description: 'A section title.',
        editor: {
            label: 'Heading',
            category: 'Content',
            hint: 'A section title',
            defaults: { text: 'Heading', level: '2' },
        },
    },
    Text: {
        props: z.object({
            text: z.string(),
            tone: z.enum(['default', 'muted']).optional(),
            span,
        }),
        description: 'A paragraph of text. Use {"$template":"..."} to mix in state.',
        editor: {
            label: 'Text',
            category: 'Content',
            hint: 'A paragraph',
            defaults: { text: 'Some text', tone: 'muted' },
        },
    },
} satisfies ComponentDefs;
