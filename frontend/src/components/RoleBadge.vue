<script setup lang="ts">
import { computed } from 'vue'
import type { UserRole } from '../lib/api'

const props = defineProps<{
    role: UserRole
}>()

const meta = computed(() => {
    switch (props.role) {
        case 'admin':
            return {
                label: 'Admin',
                classes: 'border-amber-200/90 bg-amber-50 text-amber-800',
                dot: 'bg-amber-500',
            }
        case 'user':
            return {
                label: 'Pro',
                classes: 'border-indigo-200/90 bg-indigo-50 text-indigo-700',
                dot: 'bg-indigo-500',
            }
        default:
            return {
                label: 'Guest',
                classes: 'border-slate-200 bg-slate-100 text-slate-700',
                dot: 'bg-slate-400',
            }
    }
})
</script>

<template>
    <span
        class="inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[10px] font-bold uppercase tracking-wider whitespace-nowrap"
        :class="meta.classes"
    >
        <span class="h-1.5 w-1.5 rounded-full" :class="meta.dot" />
        {{ meta.label }}
    </span>
</template>
