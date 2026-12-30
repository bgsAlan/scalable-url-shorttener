<script setup lang="ts">
import type { BreakdownItem } from '../lib/api'

withDefaults(
    defineProps<{
        title: string
        items: BreakdownItem[]
        barClass?: string
        emptyText?: string
    }>(),
    {
        barClass: 'bg-gradient-to-r from-[#5b4cf5] to-[#06b6d4]',
        emptyText: 'Belum ada data.',
    },
)
</script>

<template>
    <div class="rounded-2xl border border-slate-200/80 bg-white p-4 shadow-2xs transition hover:border-indigo-200/80 hover:shadow-sm">
        <div class="flex items-center justify-between gap-2">
            <h3 class="text-xs font-bold uppercase tracking-wide text-slate-600">
                {{ title }}
            </h3>
            <span v-if="items.length > 0" class="rounded-full bg-slate-100 px-2 py-0.5 font-mono text-[10px] font-semibold text-slate-500">
                {{ items.length }}
            </span>
        </div>

        <p v-if="items.length === 0" class="mt-4 text-xs text-slate-400">
            {{ emptyText }}
        </p>

        <ul v-else class="mt-3.5 space-y-3">
            <li v-for="item in items" :key="item.label" class="space-y-1.5">
                <div class="flex items-center justify-between gap-2 text-xs">
                    <span class="truncate font-semibold text-slate-800" :title="item.label">
                        {{ item.label }}
                    </span>
                    <span class="shrink-0 font-mono text-[11px] font-medium text-slate-500">
                        {{ item.count.toLocaleString('id-ID') }}
                        <span class="text-slate-400">({{ item.percentage }}%)</span>
                    </span>
                </div>
                <div class="h-2 w-full overflow-hidden rounded-full bg-slate-100">
                    <div
                        class="h-full rounded-full transition-all duration-500 ease-out"
                        :class="barClass"
                        :style="{ width: `${Math.max(item.percentage, 3)}%` }"
                    />
                </div>
            </li>
        </ul>
    </div>
</template>
