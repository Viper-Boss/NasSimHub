const zh = {
  lock:'保护录音',unlock:'解除保护',confirmUnlock:'解除后可删除此录音和对应的通话记录，继续吗？',
  lockedCalls:'所选通话包含受保护录音。请先在录音页面解除保护，再删除通话记录。',
  locked:'本段已保护，删除前请管理员解除保护。',lockFailed:'保护状态未更新，请刷新后再试。',
  protectedHint:'收藏仅影响个人列表。保护后禁止删除本段及整通电话。',tasks:'可能需要处理',cues:'点击转写片段定位播放',
  speed: '播放速度', waveform: '查看波形', simple: '波形不可用，仍可拖动进度条',
  month: '按月归档 · UTC', all: '全部月份', archive: '按录音开始月份自动归档，不移动或删除原件。',
  search: '搜索转写内容', none: '没有匹配的转写', history: '最近转写', open: '打开录音',
  transcribe: '本机转写', retry: '重新转写', text: '录音文字', busy: '正在转写…',
  info: '仅调用 NAS 本机语音服务。转写与留言共用加密收件箱，最多保留最近 30 条，每段最多 12000 字。删除录音不会清空收件箱。',
  unavailable: '本机转写未配置。请为 NAS 设置 NASSIMHUB_LOCAL_ASR_URL，并启用加密存储。',
  failed: '转写未完成。请检查本机服务、音频格式或收件箱状态。',
  oversized: '转写文件不得超过 24 MiB。', inaccessible: '无法读取转写收件箱', refresh: '刷新',
  confirm: '确认使用 NAS 本机语音服务转写此段录音？请先确认已获得所需的录音和处理授权。'
}
const en: typeof zh = {
  lock:'Protect recording',unlock:'Remove protection',confirmUnlock:'Allow deletion of this recording and call?',
  lockedCalls:'The selected calls contain protected audio. Remove protection in Recordings before deleting these calls.',
  locked:'An administrator must remove protection before deletion.',lockFailed:'Protection not updated. Refresh and retry.',
  protectedHint:'Favorites are personal. Protection blocks deletion of the segment and its call.',tasks:'Possible action items',cues:'Seek using transcript segments',
  speed: 'Playback speed', waveform: 'Show waveform', simple: 'Waveform unavailable. The seek bar still works.',
  month: 'Monthly archive · UTC', all: 'All months', archive: 'Filed by recording start month. Originals stay in place.',
  search: 'Search transcript text', none: 'No matching transcripts', history: 'Recent transcripts', open: 'Open recording',
  transcribe: 'Transcribe locally', retry: 'Transcribe again', text: 'Transcript', busy: 'Transcribing…',
  info: 'Uses only the local NAS speech service. Transcripts and voicemail share an encrypted inbox limited to 30 recent items, with up to 12,000 characters per segment. Removing audio does not clear the inbox.',
  unavailable: 'Set NASSIMHUB_LOCAL_ASR_URL on the NAS and enable encrypted storage for local transcription.',
  failed: 'Transcription did not finish. Check the local service, audio format and inbox.',
  oversized: 'Transcription is limited to 24 MiB.', inaccessible: 'Unable to read transcripts', refresh: 'Refresh',
  confirm: 'Transcribe this recording using the local NAS speech service? Confirm you have permission to record and process it.'
}
export const recordingText=(locale:string)=>locale.startsWith('zh')?zh:en
