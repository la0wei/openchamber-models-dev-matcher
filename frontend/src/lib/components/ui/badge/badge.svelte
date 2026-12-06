<script lang="ts">
  import { cn } from "$lib/utils";
  import { badgeVariants, type BadgeVariant } from "./badge";
  import type { HTMLAttributes } from "svelte/elements";

  type Props = HTMLAttributes<HTMLSpanElement> & {
    variant?: BadgeVariant;
    href?: string;
  };

  let { class: className, variant = "default", href, children, ...restProps }: Props = $props();
</script>

{#if href}
  <a {href} class={cn(badgeVariants({ variant }), className)} {...restProps}>
    {@render children?.()}
  </a>
{:else}
  <span class={cn(badgeVariants({ variant }), className)} {...restProps}>
    {@render children?.()}
  </span>
{/if}
