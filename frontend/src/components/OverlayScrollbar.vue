<template>
  <div
    v-show="scrollable"
    class="overlay-scrollbar-track"
    :class="{ 'is-visible': visible || isDragging, 'is-dragging': isDragging }"
    :style="trackStyle"
    aria-hidden="true"
  >
    <div
      class="overlay-scrollbar-thumb"
      :style="thumbStyle"
      @mouseenter="onThumbEnter"
      @mouseleave="onThumbLeave"
      @pointerdown.stop.prevent="onThumbPointerDown"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onBeforeUnmount } from 'vue'

const props = withDefaults(
  defineProps<{
    target?: HTMLElement | null
    useWindow?: boolean
    topOffset?: number
    bottomOffset?: number
  }>(),
  {
    target: null,
    useWindow: true,
    topOffset: 56,
    bottomOffset: 6
  }
)

const scrollable = ref(false)
const visible = ref(false)
const isDragging = ref(false)
const isHovering = ref(false)

const trackTop = ref(props.topOffset)
const trackRight = ref(4)
const trackHeight = ref(0)
const thumbHeight = ref(36)
const thumbTop = ref(0)

let currentMaxScroll = 0
let currentScrollTop = 0
let lastKnownScrollTop = -1
let hideTimer: number | null = null
let resizeObserver: ResizeObserver | null = null
let boundScrollTarget: HTMLElement | Window | null = null
let dragStartY = 0
let dragStartScrollTop = 0
let prevUserSelect = ''

const clearHideTimer = () => {
  if (hideTimer !== null) {
    window.clearTimeout(hideTimer)
    hideTimer = null
  }
}

const scheduleHide = (delay = 900) => {
  clearHideTimer()
  hideTimer = window.setTimeout(() => {
    if (!isDragging.value && !isHovering.value) {
      visible.value = false
    }
  }, delay)
}

const revealTemporarily = () => {
  if (!scrollable.value) return
  visible.value = true
  scheduleHide(900)
}

const getRootScroller = (): HTMLElement => {
  return (document.scrollingElement as HTMLElement) || document.documentElement
}

const updateMetrics = (): { scrollTop: number; maxScroll: number } => {
  if (!props.useWindow && !props.target) {
    scrollable.value = false
    visible.value = false
    return { scrollTop: 0, maxScroll: 0 }
  }

  let scrollHeight = 0
  let clientHeight = 0
  let scrollTop = 0
  let nextTrackTop = props.topOffset
  let nextTrackBottom = window.innerHeight - props.bottomOffset
  let nextTrackRight = 4

  if (!props.useWindow && props.target) {
    const el = props.target
    scrollHeight = el.scrollHeight
    clientHeight = el.clientHeight
    scrollTop = el.scrollTop
    const rect = el.getBoundingClientRect()
    nextTrackTop = Math.max(props.topOffset, Math.round(rect.top) + 4)
    nextTrackBottom = Math.round(rect.bottom) - props.bottomOffset
    nextTrackRight = Math.max(4, Math.round(window.innerWidth - rect.right) + 4)
  } else {
    const scroller = getRootScroller()
    scrollHeight = scroller.scrollHeight
    clientHeight = window.innerHeight || scroller.clientHeight
    scrollTop = window.scrollY ?? scroller.scrollTop
    nextTrackTop = props.topOffset
    nextTrackBottom = clientHeight - props.bottomOffset
    nextTrackRight = 4
  }

  const maxScroll = Math.max(0, scrollHeight - clientHeight)
  currentMaxScroll = maxScroll
  currentScrollTop = scrollTop

  if (maxScroll <= 1 || nextTrackBottom <= nextTrackTop + 24) {
    scrollable.value = false
    visible.value = false
    return { scrollTop, maxScroll: 0 }
  }

  const availableTrackHeight = Math.max(24, nextTrackBottom - nextTrackTop)
  const ratio = clientHeight / scrollHeight
  const computedThumbHeight = Math.max(32, Math.min(availableTrackHeight, Math.round(availableTrackHeight * ratio)))
  const maxThumbTravel = Math.max(0, availableTrackHeight - computedThumbHeight)
  const progress = Math.min(1, Math.max(0, scrollTop / maxScroll))

  trackTop.value = nextTrackTop
  trackRight.value = nextTrackRight
  trackHeight.value = availableTrackHeight
  thumbHeight.value = computedThumbHeight
  thumbTop.value = Math.round(progress * maxThumbTravel)
  scrollable.value = true

  return { scrollTop, maxScroll }
}

const handleScroll = () => {
  const { scrollTop, maxScroll } = updateMetrics()
  if (maxScroll <= 1) return
  if (lastKnownScrollTop === -1 || Math.abs(scrollTop - lastKnownScrollTop) > 0.2) {
    lastKnownScrollTop = scrollTop
    revealTemporarily()
  }
}

const handleResize = () => {
  updateMetrics()
}

const onThumbEnter = () => {
  if (!visible.value && !isDragging.value) return
  isHovering.value = true
  clearHideTimer()
}

const onThumbLeave = () => {
  isHovering.value = false
  if (!isDragging.value && visible.value) {
    scheduleHide(650)
  }
}

const onPointerMove = (e: PointerEvent) => {
  if (!isDragging.value || currentMaxScroll <= 0) return
  const travel = Math.max(1, trackHeight.value - thumbHeight.value)
  const dy = e.clientY - dragStartY
  const nextScrollTop = Math.min(
    currentMaxScroll,
    Math.max(0, dragStartScrollTop + (dy / travel) * currentMaxScroll)
  )
  if (!props.useWindow && props.target) {
    props.target.scrollTop = nextScrollTop
  } else {
    getRootScroller().scrollTop = nextScrollTop
  }
}

const onPointerUp = () => {
  if (!isDragging.value) return
  isDragging.value = false
  document.body.style.userSelect = prevUserSelect
  window.removeEventListener('pointermove', onPointerMove)
  window.removeEventListener('pointerup', onPointerUp)
  window.removeEventListener('pointercancel', onPointerUp)
  scheduleHide(850)
}

const onThumbPointerDown = (e: PointerEvent) => {
  if (!scrollable.value) return
  isDragging.value = true
  visible.value = true
  clearHideTimer()
  dragStartY = e.clientY
  dragStartScrollTop = currentScrollTop
  prevUserSelect = document.body.style.userSelect
  document.body.style.userSelect = 'none'
  window.addEventListener('pointermove', onPointerMove)
  window.addEventListener('pointerup', onPointerUp)
  window.addEventListener('pointercancel', onPointerUp)
}

const unbindListeners = () => {
  if (boundScrollTarget) {
    boundScrollTarget.removeEventListener('scroll', handleScroll)
    boundScrollTarget = null
  }
  if (resizeObserver) {
    resizeObserver.disconnect()
    resizeObserver = null
  }
}

const bindListeners = () => {
  unbindListeners()

  if (!props.useWindow && !props.target) {
    updateMetrics()
    return
  }

  lastKnownScrollTop = -1
  if (!props.useWindow && props.target) {
    boundScrollTarget = props.target
    props.target.addEventListener('scroll', handleScroll, { passive: true })
    if (typeof ResizeObserver !== 'undefined') {
      resizeObserver = new ResizeObserver(() => updateMetrics())
      resizeObserver.observe(props.target)
      Array.from(props.target.children).forEach((child) => resizeObserver?.observe(child))
    }
  } else {
    boundScrollTarget = window
    window.addEventListener('scroll', handleScroll, { passive: true })
    if (typeof ResizeObserver !== 'undefined') {
      resizeObserver = new ResizeObserver(() => updateMetrics())
      resizeObserver.observe(document.documentElement)
      if (document.body) {
        resizeObserver.observe(document.body)
      }
    }
  }
  updateMetrics()
}

watch(
  () => [props.useWindow, props.target],
  () => {
    bindListeners()
  }
)

onMounted(() => {
  window.addEventListener('resize', handleResize, { passive: true })
  bindListeners()
})

onBeforeUnmount(() => {
  clearHideTimer()
  window.removeEventListener('resize', handleResize)
  onPointerUp()
  unbindListeners()
})

const trackStyle = computed(() => ({
  top: `${trackTop.value}px`,
  right: `${trackRight.value}px`,
  height: `${trackHeight.value}px`
}))

const thumbStyle = computed(() => ({
  height: `${thumbHeight.value}px`,
  transform: `translate3d(0, ${thumbTop.value}px, 0)`
}))
</script>

<style scoped>
.overlay-scrollbar-track {
  position: fixed;
  width: 12px;
  z-index: 8900;
  pointer-events: none;
  opacity: 0;
  transition: opacity 0.36s cubic-bezier(0.22, 1, 0.36, 1);
}

.overlay-scrollbar-track.is-visible {
  opacity: 1;
  transition: opacity 0.12s ease;
}

.overlay-scrollbar-thumb {
  position: absolute;
  top: 0;
  right: 1px;
  width: 5px;
  border-radius: 999px;
  background: var(--overlay-scrollbar-thumb);
  box-shadow: 0 0 0 1px var(--overlay-scrollbar-ring);
  pointer-events: none;
  cursor: pointer;
  will-change: transform;
  transition: width 0.14s ease, background-color 0.14s ease;
}

.overlay-scrollbar-track.is-visible .overlay-scrollbar-thumb {
  pointer-events: auto;
}

.overlay-scrollbar-thumb:hover,
.overlay-scrollbar-track.is-dragging .overlay-scrollbar-thumb {
  width: 7px;
  background: var(--overlay-scrollbar-thumb-hover);
}
</style>
