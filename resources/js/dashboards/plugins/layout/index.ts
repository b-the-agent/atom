import type { DashboardAPI } from '../../types';
import Card from './Card.svelte';
import { components } from './catalog';
import Grid from './Grid.svelte';
import Heading from './Heading.svelte';
import Stack from './Stack.svelte';
import Text from './Text.svelte';

export default function (atom: DashboardAPI) {
    atom.registerComponents(components, { Grid, Stack, Card, Heading, Text });
}
