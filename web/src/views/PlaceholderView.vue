<script setup lang="ts">
defineProps<{
  title: string
  subtitle: string
}>()
</script>

<template>
  <section class="mx-auto max-w-5xl px-4 py-8 sm:px-8 sm:py-12">
    <div class="rounded-2xl border border-canvas-border bg-canvas-card/80 p-6 sm:p-10 shadow-xl">
      <div class="inline-flex items-center gap-2 rounded-full bg-accent/15 px-3 py-1 text-xs font-medium text-accent">
        Phase 1 · MVP 基础架构就绪
      </div>
      <h1 class="mt-4 text-2xl font-bold tracking-tight text-white sm:text-3xl">
        {{ title }}
      </h1>
      <p class="mt-3 max-w-2xl text-sm leading-relaxed text-zinc-400 sm:text-base">
        {{ subtitle }}
      </p>
    </div>
  </section>
</template>
