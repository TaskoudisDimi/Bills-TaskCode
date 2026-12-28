<script setup lang="ts">
// Swipe right on touch devices to trigger an action (e.g. "mark paid").
// Mouse users keep the regular buttons; only touch input moves the row.
import { ref, computed } from 'vue'

const props = withDefaults(defineProps<{ label?: string; disabled?: boolean }>(), {
  label: 'Πληρώθηκε',
  disabled: false,
})
const emit = defineEmits<{ swipe: [] }>()

const THRESHOLD = 96
const dx = ref(0)
const dragging = ref(false)
let startX = 0
let startY = 0
let locked: 'x' | 'y' | null = null

const progress = computed(() => Math.min(1, dx.value / THRESHOLD))

function onStart(e: TouchEvent) {
  if (props.disabled || e.touches.length !== 1) return
  startX = e.touches[0]!.clientX
  startY = e.touches[0]!.clientY
  locked = null
  dragging.value = true
}

function onMove(e: TouchEvent) {
  if (!dragging.value) return
  const t = e.touches[0]!
  const mx = t.clientX - startX
  const my = t.clientY - startY
  if (!locked) {
    if (Math.abs(mx) < 8 && Math.abs(my) < 8) return
    locked = Math.abs(mx) > Math.abs(my) ? 'x' : 'y'
  }
  if (locked === 'y') return
  e.preventDefault()
  // Only rightward, with resistance past the threshold
  dx.value = mx <= 0 ? 0 : mx < THRESHOLD ? mx : THRESHOLD + (mx - THRESHOLD) * 0.25
}

function onEnd() {
  if (!dragging.value) return
  dragging.value = false
  if (dx.value >= THRESHOLD) {
    if (navigator.vibrate) navigator.vibrate(12)
    emit('swipe')
  }
  dx.value = 0
}
</script>

<template>
  <div class="relative overflow-hidden">
    <div class="absolute inset-0 flex items-center pl-5 gap-2 text-sm font-semibold transition-colors"
      :class="progress >= 1 ? 'bg-emerald-600 text-white' : 'bg-emerald-900/40 text-emerald-300'"
      :style="{ opacity: dx > 0 ? 1 : 0 }" aria-hidden="true">
      <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="2.5" stroke="currentColor"
        class="w-5 h-5 transition-transform" :style="{ transform: `scale(${0.7 + progress * 0.4})` }">
        <path stroke-linecap="round" stroke-linejoin="round" d="m4.5 12.75 6 6 9-13.5" />
      </svg>
      {{ label }}
    </div>
    <div class="relative bg-surface"
      :class="dragging ? '' : 'transition-transform duration-200'"
      :style="{ transform: `translateX(${dx}px)` }"
      @touchstart.passive="onStart" @touchmove="onMove" @touchend="onEnd" @touchcancel="onEnd">
      <slot />
    </div>
  </div>
</template>
