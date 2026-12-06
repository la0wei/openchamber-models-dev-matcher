<script lang="ts">
  import { cn } from "$lib/utils";
  import { Check } from "@lucide/svelte";

  type Props = {
    id?: string;
    class?: string;
    checked?: boolean;
    disabled?: boolean;
    ariaLabel?: string;
    onchange?: (checked: boolean) => void;
  };

  let {
    id,
    class: className,
    checked = $bindable(false),
    disabled = false,
    ariaLabel,
    onchange,
  }: Props = $props();

  function handleChange(event: Event) {
    checked = (event.currentTarget as HTMLInputElement).checked;
    onchange?.(checked);
  }
</script>

<span class={cn("relative inline-flex shrink-0 items-center justify-center", className)}>
  <input
    {id}
    type="checkbox"
    aria-label={ariaLabel}
    {disabled}
    {checked}
    onchange={handleChange}
    data-slot="checkbox"
    class="peer border-input dark:bg-input/30 data-[state=checked]:bg-primary data-[state=checked]:text-primary-foreground dark:data-[state=checked]:bg-primary data-[state=checked]:border-primary focus-visible:border-ring focus-visible:ring-ring/50 aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40 aria-invalid:border-destructive size-4 shrink-0 cursor-pointer appearance-none rounded-[4px] border shadow-xs transition-shadow outline-none focus-visible:ring-[3px] disabled:cursor-not-allowed disabled:opacity-50 checked:bg-primary checked:border-primary"
  />
  <Check
    class="pointer-events-none absolute size-3.5 text-primary-foreground opacity-0 transition-opacity peer-checked:opacity-100"
  />
</span>
