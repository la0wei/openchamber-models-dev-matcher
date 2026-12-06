<script lang="ts">
  import { cn } from "$lib/utils";
  import type { HTMLLabelAttributes } from "svelte/elements";

  let {
    class: className,
    children,
    for: htmlFor,
    ...restProps
  }: HTMLLabelAttributes = $props();
</script>

<label
  for={htmlFor}
  data-slot="label"
  class={cn(
    "flex items-center gap-2 text-sm leading-none font-medium select-none group-data-[disabled=true]:pointer-events-none group-data-[disabled=true]:opacity-50 peer-disabled:cursor-not-allowed peer-disabled:opacity-50",
    className,
  )}
  {...restProps}
>
  {@render children?.()}
</label>
