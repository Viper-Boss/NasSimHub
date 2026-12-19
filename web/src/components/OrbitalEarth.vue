<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { buildGlobe } from './networkGlobeGeometry'

// An illustration only. These orbits never represent actual routes or peer positions.
const props = defineProps<{ active?: boolean }>()
const surface = ref<HTMLCanvasElement>()
let observer: IntersectionObserver | undefined
let timer: number | undefined
let visible = true
const motion = typeof window === 'undefined' ? null : window.matchMedia('(prefers-reduced-motion: reduce)')
let points: ReturnType<typeof buildGlobe>
const tau = Math.PI * 2
function draw(time: number) {
  const ctx = surface.value?.getContext('2d')
  if (!ctx) return
  ctx.setTransform(2, 0, 0, 2, 0, 0)
  ctx.clearRect(0, 0, 440, 350)
  ctx.translate(220, 175)
  const radius = 127
  function glow(x: number, y: number, r: number, color: string) {
    const light = ctx!.createRadialGradient(x,y,0,x,y,r)
    light.addColorStop(0, color)
    light.addColorStop(1, '#387dfa00')
    ctx!.fillStyle = light
    ctx!.fillRect(x-r,y-r,2*r,2*r)
  }
  for (let i=1;i<=320;i++) {
    const x = Math.sin(i*2.3)*219
    const y = (i*97.43)%350-175
    const size = .35 + (i%9)*.12
    ctx.fillStyle = i%7 ? '#a2dafa70' : '#f0ffffac'
    ctx.fillRect(x,y,size,size)
  }
  const tracks = [-.39, .31, -.87]
  function orbits(front: boolean) {
    for (const [i, angle] of tracks.entries()) {
      ctx!.save()
      ctx!.rotate(angle)
      const w = 195 - i*15
      const h = 48 + i*11
      ctx!.beginPath()
      ctx!.ellipse(0,0,w,h,0,front ? 0 : Math.PI,front ? Math.PI : tau)
      ctx!.lineWidth = i === 0 ? 1.15 : .7
      ctx!.strokeStyle = front ? ['#79edffb0','#7eb6ff8f','#c4d4ff6b'][i]! : '#779afb70'
      ctx!.stroke()
      const a = (time * (.38 + .12*i) + .67 + i*2.14) % tau
      if (props.active && (a < Math.PI) === front) {
        const x = w*Math.cos(a), y = h*Math.sin(a)
        glow(x,y,16,'#47dfff')
        ctx!.fillStyle = 'white'
        ctx!.beginPath()
        ctx!.arc(x,y,2.8,0,tau)
        ctx!.fill()
      }
      ctx!.restore()
    }
  }
  glow(0,0,174,'#1489ffcf')
  glow(64,-77,95,'#07c7ffa0')
  orbits(false)
  ctx.save()
  ctx.beginPath()
  ctx.arc(0,0,radius,0,tau)
  const sphere = ctx.createRadialGradient(-63,42,13,-28,27,165)
  sphere.addColorStop(0,'#07122a')
  sphere.addColorStop(.55,'#0a2959')
  sphere.addColorStop(.86,'#1553a2')
  sphere.addColorStop(1,'#26d3fa')
  ctx.fillStyle = sphere
  ctx.fill()
  ctx.strokeStyle = '#7decffb0'
  ctx.stroke()
  ctx.clip()
  ctx.rotate(-.2)
  const t = -1.57+time*.046
  const cos = Math.cos(t), sin = Math.sin(t)
  for (const p of points) {
    const z = p.z*cos - p.x*sin
    if (z <= 0) continue
    const x = (p.x*cos+p.z*sin)*radius, y = -p.y*radius
    ctx.globalAlpha = (.25+z*.75) * (p.land ? .92 : .32)
    ctx.fillStyle = p.land ? '#99e8ff' : '#75adff'
    const size = p.land ? 1.65 : .9
    ctx.fillRect(x,y,size,size)
  }
  ctx.restore()
  orbits(true)
}
function render() {
  window.clearTimeout(timer)
  if (!motion || !visible || document.hidden) return
  draw(motion.matches ? 0 : performance.now()/1000)
  if (!motion.matches && props.active) timer = window.setTimeout(render, 64)
}
watch(() => props.active, () => { if (points) render() })
onMounted(() => {
  points = buildGlobe(14800)
  observer = new IntersectionObserver(entries => { visible = !!entries[0]?.isIntersecting; render() })
  observer.observe(surface.value!)
  document.addEventListener('visibilitychange',render)
  motion?.addEventListener('change',render)
  render()
})
onBeforeUnmount(() => {
  window.clearTimeout(timer)
  observer?.disconnect()
  motion?.removeEventListener('change',render)
  document.removeEventListener('visibilitychange',render)
})
</script>

<template>
  <canvas ref="surface" width="880" height="700" aria-hidden="true" />
</template>
