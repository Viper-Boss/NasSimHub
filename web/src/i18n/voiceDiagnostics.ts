import { hubWord } from './hubTools'
export const pathName=(path:string)=>path==='TURN 中继'?hubWord('relay'):path==='点对点直连'?hubWord('direct'):''
export const diagnostics = (zh: boolean) => zh
  ? { title: 'VoLTE 通话诊断', help: 'LTE 驻网只表示数据接入制式。IMS 为最近 24 小时内的设备检测，实际承载以当前通话上报为准。浏览器编码仅适用于本机与网关之间。' }
  : { title: 'VoLTE diagnostics', help: 'LTE access alone cannot verify VoLTE. IMS shows a device check from the last 24 hours. The bearer comes from the active call. The browser codec covers only the link to this gateway.' }
