export const fileLimit = 256 * 1024
export type LocalAttachment = { name: string; data: string }
export function attachmentCopy(locale:string) {
  return locale.startsWith('zh') ? {
    choose:'选择图片或文件', record:'录语音', stop:'结束录音', discard:'移除', download:'下载', view:'查看图片', listen:'播放语音',
    limit:'每条最多 256 KiB，语音最长 30 秒。双方需使用新版 NasSimHub。', bad:'文件过大或名称无效', mic:'无法使用麦克风，请检查浏览器权限。',
    failed:'读取附件失败', queued:'待联网发送', expired:'已过期或身份变更', unknown:'发送结果未知', voice:'语音',
    hint:'离线队列保留 24 小时。双勾表示对端已保存，不表示已读。', preview:'预览', hide:'收起', wait:'请求麦克风权限…'
  } : {
    choose:'Choose an image or file', record:'Record voice', stop:'Stop recording', discard:'Remove', download:'Download', view:'View image', listen:'Play voice',
    limit:'256 KiB per file, 30 seconds per clip. Both peers need an updated NasSimHub.', bad:'File too large or invalid name', mic:'Microphone unavailable. Check browser permissions.',
    failed:'Attachment unavailable', queued:'Queued', expired:'Expired or identity changed', unknown:'Unconfirmed', voice:'Voice',
    hint:'Queue lifetime is 24 hours. Double ticks mean saved by the peer, not read.',preview:'Preview',hide:'Hide',wait:'Requesting microphone…'
  }
}
export function allowedPreview(mime:string){
  return ['audio/ogg','audio/webm','audio/mp4','image/png','image/jpeg'].includes(mime)
}
// Keep untrusted files inert on disk even when the sender uses a double extension.
export function downloadName(name:string, mime:string){
  const suffix:Record<string,string>={'image/png':'png','image/jpeg':'jpg','audio/ogg':'ogg','audio/webm':'webm','audio/mp4':'m4a'}
  const base=name.replace(/[^\p{L}\p{N}_ -]/gu,'_').slice(0,80)
  return 'nMobile-'+base+'.'+(allowedPreview(mime)?suffix[mime]:'bin')
}
