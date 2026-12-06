<script lang="ts">
  import { cn } from "$lib/utils";
  import { buttonVariants, type ButtonProps } from "./button";

  let {
    class: className,
    variant = "default",
    size = "default",
    type = "button",
    children,
    ...restProps
  }: ButtonProps = $props();
</script>

<button {type} class={cn(buttonVariants({ variant, size }), className)} {...restProps}>
  {@render children?.()}
</button>
