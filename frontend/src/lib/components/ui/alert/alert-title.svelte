<script lang="ts">
  import { cn } from "$lib/utils";
  import type { HTMLAttributes } from "svelte/elements";

  let {
    class: className,
    children,
    ...restProps
  }: HTMLAttributes<HTMLDivElement> = $props();
</script>

<div
  data-slot="alert-title"
  class={cn("col-start-2 line-clamp-1 min-h-4 font-medium tracking-tight", className)}
  {...restProps}
>
  {@render children?.()}
</div>
