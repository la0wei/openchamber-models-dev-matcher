<script lang="ts">
  import { cn } from "$lib/utils";
  import { alertVariants, type AlertVariant } from "./alert";
  import type { HTMLAttributes } from "svelte/elements";

  type Props = HTMLAttributes<HTMLDivElement> & {
    variant?: AlertVariant;
  };

  let { class: className, variant = "default", children, ...restProps }: Props = $props();
</script>

<div data-slot="alert" role="alert" class={cn(alertVariants({ variant }), className)} {...restProps}>
  {@render children?.()}
</div>
