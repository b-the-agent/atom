<script lang="ts" module>
    export type ConfirmRequest = {
        title: string;
        description: string;
        action: string;
        destructive?: boolean;
    };
</script>

<script lang="ts">
    import {
        AlertDialog,
        AlertDialogBackdrop,
        AlertDialogClose,
        AlertDialogContent,
        AlertDialogDescription,
        AlertDialogTitle,
        type createConfirm,
    } from '@ui-sdk/svelte/alert-dialog';
    import type { DialogContentState } from '@ui-sdk/svelte/dialog';

    interface Props {
        confirm: ReturnType<typeof createConfirm<ConfirmRequest>>;
    }

    let { confirm }: Props = $props();
</script>

<AlertDialog controller={confirm.controller}>
    <AlertDialogBackdrop />
    <AlertDialogContent class="w-[min(26rem,calc(100vw-2rem))]">
        {#snippet children(state: DialogContentState<ConfirmRequest>)}
            <div>
                <AlertDialogTitle>{state.payload?.title}</AlertDialogTitle>
                <AlertDialogDescription>{state.payload?.description}</AlertDialogDescription>
            </div>
            <div class="flex justify-end gap-2">
                <AlertDialogClose>Cancel</AlertDialogClose>
                <AlertDialogClose
                    value="confirm"
                    data-variant={state.payload?.destructive ? 'destructive-solid' : 'solid'}
                >
                    {state.payload?.action}
                </AlertDialogClose>
            </div>
        {/snippet}
    </AlertDialogContent>
</AlertDialog>
