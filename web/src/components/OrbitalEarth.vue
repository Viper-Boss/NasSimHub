<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { reduceMotion } from '../state/appearance'
import { buildGlobe } from './networkGlobeGeometry'

// Decorative only. Nothing here represents an actual route or peer location.
const props = defineProps<{ active?: boolean }>()
const root = ref<HTMLElement>()
const sky = ref<HTMLCanvasElement>()
const dots = ref<HTMLCanvasElement>()
const tau = Math.PI * 2
const tracks = [-.39, .31, -.87].map((tilt, i) => ({
  tilt, width: 195 - i * 15, height: 48 + i * 11,
  cos: Math.cos(tilt), sin: Math.sin(tilt),
}))

// A single static layer for the stars, atmosphere, sphere and orbit lines.
function paintSky(ctx: CanvasRenderingContext2D) {
  ctx.setTransform(2, 0, 0, 2, 440, 350)
  function glow(x: number, y: number, r: number, color: string) {
    const light = ctx.createRadialGradient(x,y,0,x,y,r)
    light.addColorStop(0, color)
    light.addColorStop(1, '#387dfa00')
    ctx.fillStyle = light
    ctx.fillRect(x-r,y-r,2*r,2*r)
  }
  for (let i=1;i<=320;i++) {
    const size = .35 + (i%9)*.12
    ctx.fillStyle = i%7 ? '#a2dafa70' : '#f0ffffac'
    ctx.fillRect(Math.sin(i*2.3)*219,(i*97.43)%350-175,size,size)
  }
  glow(0,0,174,'#1489ffcf')
  glow(64,-77,95,'#07c7ffa0')
  function orbits(front: boolean) {
    tracks.forEach(({tilt,width,height},i) => {
      ctx.beginPath()
      ctx.ellipse(0,0,width,height,tilt,front ? 0 : Math.PI,front ? Math.PI : tau)
      ctx.lineWidth = i === 0 ? 1.15 : .7
      ctx.strokeStyle = front ? ['#79edffb0','#7eb6ff8f','#c4d4ff6b'][i]! : '#779afb70'
      ctx.stroke()
    })
  }
  orbits(false)
  ctx.beginPath()
  ctx.arc(0,0,127,0,tau)
  const sphere = ctx.createRadialGradient(-63,42,13,-28,27,165)
  sphere.addColorStop(0,'#07122a')
  sphere.addColorStop(.55,'#0a2959')
  sphere.addColorStop(.86,'#1553a2')
  sphere.addColorStop(1,'#26d3fa')
  ctx.fillStyle = sphere
  ctx.fill()
  ctx.strokeStyle = '#7decffb0'
  ctx.stroke()
  orbits(true)
}

// Rotate only the point cloud. One reusable, tightly cropped pixel buffer
// avoids thousands of Canvas state changes and draw calls on every frame.
function makePainter(ctx: CanvasRenderingContext2D, lights: NodeListOf<HTMLElement>) {
  const size = ctx.canvas.width
  const radius = size / 2 - 2
  const pixels = ctx.createImageData(size,size)
  const data = pixels.data
  const points = buildGlobe(14800)
  return (time: number) => {
    const angle = -Math.PI / 2 + time * .046
    const cos = Math.cos(angle), sin = Math.sin(angle)
    data.fill(0)
    for (const p of points) {
      const z = p.z*cos - p.x*sin
      if (z <= 0) continue
      const x = (p.x*cos+p.z*sin)*radius + size/2
      const y = size/2 - p.y*radius
      const opacity = (.25+z*.75) * (p.land ? 235 : 88)
      // Subpixel coverage keeps slow motion smooth, particularly near the rim.
      const width = p.land ? 2.95 : 1.65
      const left = x - width/2, top = y - width/2
      for (let row = Math.floor(top); row < top+width; row++) {
        const weight = opacity * Math.min(1, row+1-top, top+width-row)
        for (let col = Math.floor(left); col < left+width; col++) {
          const offset = (row*size+col)*4
          const alpha = weight * Math.min(1, col+1-left, left+width-col)
          if (alpha <= data[offset+3]!) continue
          data[offset] = p.land ? 153 : 117
          data[offset+1] = p.land ? 232 : 173
          data[offset+2] = 255
          data[offset+3] = alpha
        }
      }
    }
    ctx.putImageData(pixels,0,0)
    tracks.forEach((track,i) => {
      const light = lights[i]!
      const a = time*(.38+.12*i)+.67+i*2.14
      const x = track.width*Math.cos(a), y = track.height*Math.sin(a)
      const dx = x*track.cos - y*track.sin, dy = x*track.sin + y*track.cos
      light.style.transform = `translate(${dx/4.4}%,${dy/3.5}%)`
      light.style.opacity = y < 0 ? String(Math.max(0,Math.min(1,(Math.hypot(x,y)-121)/12))) : '1'
    })
  }
}

let observer: IntersectionObserver | undefined
let motion: MediaQueryList | undefined
let paint: ReturnType<typeof makePainter> | undefined
let visible = true
let frame = 0
let elapsed = 0
let previous = 0
function tick(now: number) {
  if (!paint) return
  if (now - previous >= 15) {
    elapsed += Math.min(now-previous, 64) / 1000
    paint(elapsed)
    previous = now
  }
  frame = requestAnimationFrame(tick)
}
function sync() {
  cancelAnimationFrame(frame)
  if (!paint || !visible || document.hidden) return
  paint(elapsed)
  previous = performance.now()
  if (!motion?.matches && !reduceMotion.value && props.active) frame = requestAnimationFrame(tick)
}
watch(() => props.active, sync)
watch(reduceMotion, sync)
onMounted(() => {
  const base = sky.value?.getContext('2d')
  const layer = dots.value?.getContext('2d')
  if (!root.value || !base || !layer) return
  paintSky(base)
  paint = makePainter(layer, root.value.querySelectorAll('i'))
  motion = window.matchMedia('(prefers-reduced-motion: reduce)')
  observer = new IntersectionObserver(entries => {
    const next = !!entries[0]?.isIntersecting
    if (next !== visible) { visible = next; sync() }
  })
  observer.observe(root.value)
  document.addEventListener('visibilitychange',sync)
  motion.addEventListener('change',sync)
  sync()
})
onBeforeUnmount(() => {
  cancelAnimationFrame(frame)
  paint = undefined
  observer?.disconnect()
  motion?.removeEventListener('change',sync)
  document.removeEventListener('visibilitychange',sync)
})
</script>

<template>
  <div ref="root" class="orbit" aria-hidden="true">
    <canvas ref="sky" width="880" height="700" />
    <canvas ref="dots" class="cloud" width="512" height="512" />
    <i v-for="(_,i) in tracks" v-show="active" :key="i" />
  </div>
</template>

<style scoped>
.orbit { aspect-ratio:440/350; contain:layout paint }
canvas { display:block; width:100%; height:auto }
.cloud { position:absolute; left:50%; top:50%; width:58.182%; transform:translate(-50%,-50%) rotate(-.2rad) }
i { position:absolute; inset:0; display:grid; place-items:center }
i::before { content:''; width:5px; height:5px; border-radius:50%; background:white; box-shadow:0 0 5px 2px #55f4ff,0 0 14px 6px #398cffaa }
</style>
