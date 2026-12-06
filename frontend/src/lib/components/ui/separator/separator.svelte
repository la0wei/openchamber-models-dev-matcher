<script lang="ts">
  import { cn } from "$lib/utils";
  import type { HTMLAttributes } from "svelte/elements";

  type Props = HTMLAttributes<HTMLHRElement> & {
    orientation?: "horizontal" | "vertical";
  };

  let {
    class: className,
    orientation = "horizontal",
    ...restProps
  }: Props = $props();
</script>

<hr
  data-slot="separator"
  aria-orientation={orientation}
  class={cn(
    "bg-border shrink-0",
    orientation === "horizontal" ? "h-px w-full" : "min-h-full w-px",
    className,
  )}
  {...restProps}
/>
