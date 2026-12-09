import { z } from 'zod';
import type { ActionDefs, ComponentDefs } from '../../types';

// The editor shows a picker for props whose meta names one of these.
const device = z.number().int().positive().meta({ editor: 'device' }).describe('Device ID from list_devices.');
const component = z.string().meta({ editor: 'component' }).describe("A component name from the device's components.");
const variable = z.string().meta({ editor: 'variable' }).describe('A variable the device reports.');
const span = z.number().int().min(1).max(4).optional().describe('Columns this takes inside a Grid.');

export const components = {
    DeviceControl: {
        props: z.object({ device, component, span }),
        description:
            "Controls one part of a device the way the device page does: a switch for a light or relay, sliders for brightness, a color picker, a thermostat's setpoint, a sensor's reading. Pick the component from the device's components.",
        editor: { label: 'Control', category: 'Devices' },
    },
    DeviceValue: {
        props: z.object({
            device,
            variable,
            label: z.string().optional(),
            unit: z.string().optional(),
            decimals: z.number().int().min(0).max(4).optional(),
            span,
        }),
        description: 'Shows one variable as a large live value, such as a temperature.',
        editor: { label: 'Value', category: 'Devices' },
    },
    DeviceChart: {
        props: z.object({
            device,
            variable,
            hours: z.number().int().min(1).max(168).describe('How far back to chart, up to a week.'),
            label: z.string().optional(),
            unit: z.string().optional(),
            span,
        }),
        description: 'Charts a numeric or on/off variable over the last hours. Atom keeps a week of history.',
        editor: { label: 'Chart', category: 'Devices', defaults: { hours: 24, span: 2 } },
    },
    DeviceStatus: {
        props: z.object({ device, span }),
        description: "Shows a device's name and whether it is online.",
        editor: { label: 'Status', category: 'Devices' },
    },
    Button: {
        props: z.object({
            label: z.string(),
            variant: z.enum(['solid', 'outline', 'destructive']).optional(),
        }),
        events: ['press'],
        description:
            'A button. Bind on.press to an action such as atom.callFunction, e.g. {"action":"atom.callFunction","params":{"device":3,"function":"open","arg":""}}.',
        editor: { label: 'Button', category: 'Content', defaults: { label: 'Run', variant: 'outline' } },
    },
} satisfies ComponentDefs;

export const actions = {
    'atom.callFunction': {
        params: z.object({ device, function: z.string(), arg: z.string().optional() }),
        description: 'Calls a function on a device with a string argument. Device and function must be literals.',
    },
    'atom.setVariable': {
        params: z.object({ device, variable, value: z.unknown() }),
        description: 'Sets a device variable. Device and variable must be literals; value may be a $state expression.',
    },
} satisfies ActionDefs;

export const rules = [
    'Prefer DeviceControl for anything a device announces as a component; use DeviceValue and DeviceChart for plain variables.',
];
