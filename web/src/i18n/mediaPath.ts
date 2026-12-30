export function mediaWords(locale:string) {
  return locale.startsWith('zh') ? {
    paths:'分段诊断',local:'本机采集或播放受阻',rtc:'浏览器 ↔ NAS 媒体中断',
    incoming:'设备 → NAS 读帧中断',outgoing:'NAS → 设备写帧中断',drops:'NAS 上行排队丢帧',
    live:'本次通话累计 · 正在中断',gap:'本次通话累计', times:'次',frames:'帧',
    note:'本机统计麦克风停止或播放受阻。浏览器链路统计断连或持续停包，延迟为往返时间。设备段统计 NAS 读写超出预期帧周期至少 200 毫秒的间隔，不代表运营商丢包。各段可能重叠，未采集显示 —。',
    speaker:'测试扬声器',playing:'停止测试音',played:'已播放测试音。若没有听到声音，请核对输出设备和系统音量。',
    failed:'测试音未能播放，请检查浏览器音频权限和输出设备。',
    silent:'通话音量为零，请先调高音量。',localOnly:'仅在当前输出设备短暂播放测试音，不会发送到通话。',
    denied:'浏览器已停用麦克风，请在网站权限中重新允许，再测试或重新选择输入设备。',
    reconnect:'重新连接麦克风',noMic:'麦克风已断开，请重新插入或切换到其他输入。',
  } : {
    paths:'Media path',local:'Capture or playback blocked',rtc:'Browser ↔ NAS media interruption',
    incoming:'Device → NAS read gaps',outgoing:'NAS → device write gaps',drops:'NAS uplink queue drops',
    live:'Call total · interrupted now',gap:'Call total',times:'gaps',frames:'frames',
    note:'Local time tracks capture or playback issues. WebRTC tracks disconnects and sustained stalls. Delay is round trip. Device gaps are NAS I/O intervals ≥200 ms beyond normal frame time, not carrier loss. Times can overlap. — means unavailable.',
    speaker:'Test speaker',playing:'Stop test tone',played:'Test tone played. If inaudible, check your output device and system volume.',
    failed:'Cannot play the tone. Check browser permissions and the output device.',
    silent:'Raise call volume before testing.',localOnly:'A short tone plays on this output only. It is never sent into a call.',
    denied:'Microphone permission revoked. Allow this site again, then test or reselect the microphone.',
    reconnect:'Reconnect microphone',noMic:'Microphone disconnected. Reconnect or choose a different input.',
  }
}
