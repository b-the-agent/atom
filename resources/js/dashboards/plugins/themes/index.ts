import type { DashboardAPI } from '../../types';
import { themes } from './catalog';

export default function (atom: DashboardAPI) {
    atom.registerThemes(themes);
}
