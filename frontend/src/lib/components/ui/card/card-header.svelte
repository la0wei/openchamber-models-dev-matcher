<script lang="ts">
  import { cn } from "$lib/utils";
  import type { HTMLAttributes } from "svelte/elements";

  let {
    class: className,
    children,
    ...restProps
  }: HTMLAttributes<HTMLDivElement> = $props();
</script>

<div data-slot="card-header" class={cn("px-4 grid auto-rows-min items-start gap-1", className)} {...restProps}>
  {@render children?.()}
</div>
