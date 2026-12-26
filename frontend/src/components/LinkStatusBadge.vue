<script setup lang="ts">
import { computed } from 'vue'
import type { LinkStatus } from '../lib/api'

const props = withDefaults(
    defineProps<{
        status: LinkStatus
        httpStatus?: number
        responseTimeMs?: number
        checkedAt?: string
        error?: string
        compact?: boolean
    }>(),
    {
        httpStatus: undefined,
        responseTimeMs: undefined,
        checkedAt: undefined,
        error: undefined,
        compact: false,
    },
)

const meta = computed(() => {
    switch (props.status) {
        case 'active':
            return {
                label: 'Aktif',
                classes: 'border-emerald-200 bg-emerald-50 text-emerald-800',
                dotClass: 'bg-emerald-500',
            }
        case 'redirect':
            return {
                label: 'Redirect',
                classes: 'border-amber-200 bg-amber-50 text-amber-800',
                dotClass: 'bg-amber-500',
            }
        case 'timeout':
            return {
                label: 'Timeout',
                classes: 'border-amber-200 bg-amber-50 text-amber-800',
                dotClass: 'bg-amber-500',
            }
        case 'broken':
            return {
                label: 'Rusak',
                classes: 'border-red-200 bg-red-50 text-red-700',
                dotClass: 'bg-red-500',
            }
        case 'unreachable':
            return {
                label: 'Tak terjangkau',
                classes: 'border-red-200 bg-red-50 text-red-700',
                dotClass: 'bg-red-500',
            }
        case 'unsafe':
            return {
                label: 'Tidak aman',
                classes: 'border-red-200 bg-red-50 text-red-700',
                dotClass: 'bg-red-500',
            }
        default:
            return {
                label: props.status,
                classes: 'border-slate-200 bg-slate-100 text-slate-700',
                dotClass: 'bg-slate-400',
            }
    }
})

const tooltip = computed(() => {
    const parts: string[] = [meta.value.label]
    if (props.httpStatus) parts.push(`HTTP ${props.httpStatus}`)
    if (typeof props.responseTimeMs === 'number') parts.push(`${props.responseTimeMs} ms`)
    if (props.error) parts.push(props.error)
    if (props.checkedAt) {
        const date = new Date(props.checkedAt)
        if (!Number.isNaN(date.getTime())) {
            parts.push(
                `Dicek ${date.toLocaleString('id-ID', {
                    dateStyle: 'short',
                    timeStyle: 'short',
                })}`,
            )
        }
    }
    return parts.join(' • ')
})
</script>

<template>
    <span
        class="inline-flex items-center gap-1.5 rounded-full border font-semibold whitespace-nowrap"
        :class="[
            meta.classes,
            compact ? 'px-2 py-0.5 text-[10px]' : 'px-2.5 py-0.5 text-xs',
        ]"
        :title="tooltip"
    >
        <span class="h-1.5 w-1.5 rounded-full" :class="meta.dotClass" aria-hidden="true" />
        <span>{{ meta.label }}</span>
        <span v-if="httpStatus" class="font-mono opacity-80">· {{ httpStatus }}</span>
    </span>
</template>
