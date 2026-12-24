import { fleetWord } from './fleetHealth'
import type { faultKeys } from '../state/linkQuality'
import type { Check } from '../utils/recordingAudit'

const words = {
  answered: ['本页观察到接通', 'Call observed active'],
  monitor: ['开始采集音质', 'Monitoring started'],
  first: ['首个非静音播放样本', 'First non-silent playback sample'],
  recording: ['首次观察到录制中', 'First observed recording'],
  disconnected: ['首次观察到媒体链路断开', 'First observed media disconnect'],
  recovered: ['首次恢复连接', 'First reconnection'],
  stop: ['停止采集', 'Monitoring stopped'],
  replay: ['通话质量回放', 'Call quality timeline'],
  byMonitor: ['缺少接通时间，从音质采集开始计时。', 'Answer time unavailable. Timed from monitoring start.'],
  byAnswer: ['从本页观察到接通开始计时。', 'Timed from the first active state in this tab.'],
  hint: ['选择节点查看所在时段的音量峰值。断流提示仅依据媒体链路和收包情况，无法确认实际听感。', 'Select a marker to inspect interval peaks. Transport and packet stalls cannot confirm audible gaps.'],
  position: ['回放时间', 'Timeline position'],
  unknown: ['未观测或未知', 'Unobserved or unknown'],
  peaks: ['自音质采集开始。短线表示零，空白表示静音或无读数。', 'From monitoring start. Short bars mean zero. Gaps indicate mute or missing data.'],
  short: ['播放提前结束', 'Playback ended early'],
  waiting:['录制尚未结束','Recording is still in progress'],
  empty:['没有音频数据','No audio data'],
  failed:['录制失败','Recording failed'],
  partial:['录制时媒体中断，可能缺少尾音','Recording was interrupted. The ending may be missing.'],
  unavailable:['该片段当前无法读取','This segment is unavailable'],
  large:['超过 12 MiB，仅核对片段信息','Over 12 MiB. Metadata checks only'],
  mismatch:['文件大小与记录不符','File size differs from the catalog'],
  invalid:['文件格式、页顺序或校验和异常','Unexpected file format, page order or checksum'],
  truncated:['文件被截断或缺少结束标记','Truncated file or missing end marker'],
  time:['文件时长与记录不符','File duration differs from the catalog'],
  ok:['文件结构和时长已核对','Container and duration checks passed'],
  notRead:['未能检查文件，请核对访问权限和连接','Check incomplete. Verify access and connectivity'],
  integrity: ['录音完整性', 'Recording integrity'],
  busy: ['检查中…', 'Checking…'],
  check: ['检查此段', 'Check segment'],
  segment: ['片段', 'Segment'],
  catalog: ['记录时长', 'Catalog duration'],
  file: ['文件时长', 'File duration'],
  scope: ['点击后本浏览器从 NAS 读取此段，最多 12 MiB。核对 Ogg 页、校验和、结束标记和时长，无法判断人声是否清晰。', 'Reads up to 12 MiB from this NAS on request. Checks Ogg pages, checksums, end marker and duration. Voice clarity is not assessed.']
} as const satisfies Record<Check, readonly [string,string]> & Record<string, readonly [string,string]>

type Event = typeof faultKeys[number]
export function audioWord(locale:string,key:keyof typeof words | Event) {
  return key in words ? words[key as keyof typeof words][locale.startsWith('zh') ? 0 : 1]
    : fleetWord(locale,key as Event)
}
