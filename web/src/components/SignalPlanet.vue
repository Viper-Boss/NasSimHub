<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { MessageCircleMore, Phone, CardSim } from '@lucide/vue'
import { buildGlobe } from './networkGlobeGeometry'

const sky = ref<HTMLCanvasElement>()
// Static point cloud. Only the small signal traces move, without a JS render loop.
onMounted(() => {
  const ctx = sky.value?.getContext('2d')
  if (!ctx) return
  ctx.scale(2, 2)
  ctx.translate(280, 173)
  for (let i = 1; i < 430; i++) {
    const x = (i * 131.3) % 560 - 280
    const y = Math.sin(i * 243.76) * 156 * Math.cos(i * .0122)
    ctx.fillStyle = i % 7 ? '#95d8e479' : '#c2fff2ce'
    ctx.beginPath()
    ctx.arc(x, y, .24 + i % 8 * .089, 0, 2 * Math.PI)
    ctx.fill()
  }
  const r = 128
  const atmosphere = ctx.createRadialGradient(0, 0, 123, 0, 0, 172)
  atmosphere.addColorStop(0, '#4fffe25c')
  atmosphere.addColorStop(.28, '#27cdc120')
  atmosphere.addColorStop(1, '#26dacf00')
  ctx.fillStyle = atmosphere
  ctx.fillRect(-172, -172, 344, 344)
  ctx.beginPath()
  ctx.arc(0, 0, r, 0, 2 * Math.PI)
  const sea = ctx.createRadialGradient(-36, 52, 0, 0, 0, r)
  sea.addColorStop(0, '#081422')
  sea.addColorStop(.63, '#0b2334')
  sea.addColorStop(.92, '#0e4152')
  sea.addColorStop(1, '#31868b')
  ctx.fillStyle = sea
  ctx.fill()
  ctx.strokeStyle = '#a6fff2aa'
  ctx.stroke()
  ctx.clip()
  const light = ctx.createRadialGradient(34, -121, 0, 34, -121, 177)
  light.addColorStop(0, '#6fffeab0')
  light.addColorStop(.32, '#4ae2d737')
  light.addColorStop(1, '#0c859900')
  ctx.fillStyle = light
  ctx.fillRect(-r,-r,2*r,2*r)
  ctx.rotate(-.23)
  const az = -1.87
  const tilt = .39
  for (const p of buildGlobe(25100)) {
    const depth = p.z*Math.cos(az) - p.x*Math.sin(az)
    const z = depth*Math.cos(tilt) + p.y*Math.sin(tilt)
    if (z <= 0) continue
    const x = (p.x*Math.cos(az) + p.z*Math.sin(az))*r
    const y = (depth*Math.sin(tilt) - p.y*Math.cos(tilt))*r
    ctx.globalAlpha = (.25 + .75*z) * (p.land ? .94 : .34)
    ctx.fillStyle = p.land ? '#99f9e4' : '#7bc5ee'
    ctx.beginPath()
    ctx.arc(x, y, p.land ? 1.04 : .56, 0, 2 * Math.PI)
    ctx.fill()
  }
})
</script>

<template>
  <div class="planet" aria-hidden="true">
    <svg class="tracks rear" viewBox="0 0 560 346" fill="none">
      <ellipse cx="280" cy="173" rx="243" ry="73" transform="rotate(-16 280 173)" />
      <ellipse cx="280" cy="173" rx="221" ry="80" transform="rotate(22 280 173)" />
      <ellipse cx="280" cy="173" rx="191" ry="150" stroke-dasharray="2 7" opacity=".55" />
    </svg>
    <canvas ref="sky" width="1120" height="692" />
    <svg class="tracks front" viewBox="0 0 560 346" fill="none">
      <g transform="rotate(-16 280 173)">
        <path d="M37 173a243 73 0 0 0 486 0" />
        <path class="trace" pathLength="500" d="M37 173a243 73 0 0 0 486 0" />
        <circle cx="155" cy="235.6" r="3.1" />
      </g>
      <g transform="rotate(22 280 173)">
        <path d="M59 173a221 80 0 0 0 442 0" opacity=".65" />
        <path class="trace return" pathLength="500" d="M59 173a221 80 0 0 0 442 0" />
        <circle cx="415" cy="236.3" r="2.6" />
      </g>
      <path class="star" d="m153 37 1.4 6.6L161 45l-6.6 1.4L153 53l-1.4-6.6L145 45l6.6-1.4ZM459 159l1 5 5 1-5 1-1 5-1-5-5-1 5-1Z"/>
    </svg>
    <span class="chat"><MessageCircleMore /></span>
    <span class="handset"><Phone /></span>
    <span class="sim"><CardSim /></span>
  </div>
</template>

<style scoped>
.planet { position:relative; width:100%; aspect-ratio:560/346; color:#92f6e4; container-type:inline-size; }
.planet>svg,.planet canvas { position:absolute; inset:0; width:100%; height:100%; }
.tracks { stroke:#8ae5de50; stroke-width:1; }
.front { stroke:#80e6e6a8; }
.trace { stroke:#bcfff8; stroke-width:2.4; stroke-dasharray:3 7 12 478; stroke-linecap:round; animation:travel 8s linear infinite; }
.return { animation-direction:reverse; animation-duration:11s; animation-delay:-6s; }
circle,.star { fill:#d1fffa; filter:drop-shadow(0 0 5px #55ffe7); }
.planet span { position:absolute; display:grid; place-items:center; border:1px solid #8afde858; width:10%; aspect-ratio:1; border-radius:29%; background:linear-gradient(145deg,#214d54,#102c3a 82%); box-shadow:inset 0 1px 4px #adfff325,0 0 29px #25e4cd24,0 8px 24px #03101e24; }
.planet span svg { width:50%; height:50%; stroke-width:1.7; }
.chat { left:9%; top:36%; transform:rotate(-9deg); }
.handset { right:9%; top:17%; transform:rotate(10deg); }
.planet .sim { right:18%; bottom:11%; width:8%; transform:rotate(9deg); }
@keyframes travel { to { stroke-dashoffset:-500; } }
@media(prefers-reduced-motion:reduce){ .trace {animation:none;} }
</style>
