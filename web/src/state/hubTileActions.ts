import {hubLayout, homeGroups, type HomeGroup} from './hubLayout'
const initial=()=>homeGroups.map(id=>({id,visible:true,expanded:false}))
export function resetLayout(){hubLayout.tiles=initial()}
export function moveTile(index:number,delta:number){
  if(index+delta<0||index+delta>=hubLayout.tiles.length)return
  const next=hubLayout.tiles.slice()
  next.splice(index+delta,0,...next.splice(index,1))
  hubLayout.tiles=next
}
export function tileStyle(id:HomeGroup){
  const order=hubLayout.tiles.findIndex(t=>t.id===id)
  const t=hubLayout.tiles[order]!
  return {order:order+1,display:t.visible?'':'none',gridTemplateColumns:t.expanded?(id==='stats'?'repeat(2,minmax(0,1fr))':'minmax(0,1fr)'):''}
}
