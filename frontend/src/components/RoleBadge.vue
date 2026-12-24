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
                label: 'Administrator',
                classes: 'border-amber-200 bg-amber-50 text-amber-800',
            }
        case 'user':
            return {
                label: 'User',
                classes: 'border-indigo-200 bg-indigo-50 text-indigo-700',
            }
        default:
            return {
                label: 'Guest',
                classes: 'border-slate-200 bg-slate-100 text-slate-700',
            }
    }
})
</script>

<template>
    <span
        class="inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-medium whitespace-nowrap"
        :class="meta.classes"
    >
        {{ meta.label }}
    </span>
</template>
