import type { DashboardAPI } from '../../types';
import Button from './Button.svelte';
import { actions, components, rules } from './catalog';
import DeviceChart from './DeviceChart.svelte';
import DeviceControl from './DeviceControl.svelte';
import DeviceEvent from './DeviceEvent.svelte';
import DeviceState from './DeviceState.svelte';
import DeviceStatus from './DeviceStatus.svelte';
import DeviceValue from './DeviceValue.svelte';

export default function (atom: DashboardAPI) {
    atom.registerComponents(components, {
        DeviceControl,
        DeviceValue,
        DeviceChart,
        DeviceState,
        DeviceEvent,
        DeviceStatus,
        Button,
    });
    atom.registerActions(actions, {
        'atom.callFunction': async (params, { source }) => {
            const error = await source.callFunction(
                Number(params.device),
                String(params.function),
                String(params.arg ?? ''),
            );
            if (error) {
                throw new Error(error);
            }
        },
        'atom.setVariable': async (params, { source }) => {
            await source.setVariable(Number(params.device), String(params.variable), params.value);
        },
    });
    rules.forEach(atom.addPromptRule);
}
