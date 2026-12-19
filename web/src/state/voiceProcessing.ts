const key='nsh.audio.processing'
type Processing={autoGainControl:boolean;noiseSuppression:boolean;echoCancellation:boolean}
export function processing():Processing{
  let saved:Partial<Processing>={}
  try{saved=JSON.parse(localStorage.getItem(key)??'{}')??{}}catch{/* defaults */}
  return {autoGainControl:saved.autoGainControl!==false,noiseSuppression:saved.noiseSuppression!==false,echoCancellation:saved.echoCancellation!==false}
}
export function saveProcessing(p:Processing){
  try{localStorage.setItem(key,JSON.stringify(p));return true}catch{return false}
}
