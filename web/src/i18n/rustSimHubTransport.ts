const zh = {
 title:'RustSimHub 多连接通信', discover:'自动发现局域网设备',
 hint:'棒子需要支持 NAS TLS 服务。在棒子管理页启用 NAS 通信并获取一次性配对码。核对 HTTPS 证书指纹后绑定，USB 网卡、Wi-Fi 和蓝牙共用同一份 NAS 授权。',
 working:'正在连接或搜索，稍候…',empty:'当前网段没有找到兼容设备。可手动输入地址。',
 select:'使用此地址',wifi:'Wi-Fi 地址',usb:'USB 网卡地址（可选）',cert:'设备证书 SHA-256 指纹',bluetooth:'已建立系统蓝牙配对的 MAC（可选）',code:'棒子的 NAS 六位配对码',
 import:'使用本机已有 NAS 蓝牙授权',pair:'绑定通信设备',order:'自动优先 USB，其次 Wi-Fi、蓝牙',
 edit:'编辑传输路径',save:'保存传输路径',cancel:'取消',
 failed:'操作未确认。请核对地址、证书、配对码及设备授权，发送或通话结果不明时先核对记录。',
 confirm:'请确认已通过可信入口核对设备证书指纹，且要将此棒子绑定为 NAS 通信设备。',
 devices:'已绑定设备',refresh:'刷新连接状态',online:'在线',offline:'离线',remove:'移除记录',
 removeConfirm:'确认移除本机记录？请在棒子后台撤销相应 NAS 授权。通话中不能移除。',
 links:{usb:'USB','wifi':'Wi-Fi',bluetooth:'蓝牙'} as Record<string,string>
}
const en:typeof zh={
 title:'RustSimHub communication transports',discover:'Discover LAN devices',
 hint:'The stick must support the NAS TLS service. Enable NAS communication and obtain its pairing code. Verify its certificate fingerprint first. USB Ethernet, Wi-Fi and Bluetooth share one NAS authorization.',
 working:'Connecting or discovering…',empty:'No compatible device found. Enter its address manually.',
 select:'Use address',wifi:'Wi-Fi address',usb:'USB Ethernet address (optional)',cert:'Device certificate SHA-256 fingerprint',bluetooth:'Existing Bluetooth bond MAC (optional)',code:'Six-digit NAS pairing code',
 import:'Use existing NAS Bluetooth credentials',pair:'Bind device',order:'Automatic preference: USB, Wi-Fi, Bluetooth',
 edit:'Edit paths',save:'Save paths',cancel:'Cancel',
 failed:'Operation unconfirmed. Check the address, certificate, pairing code and authorization. Reconcile uncertain calls or messages before retrying.',
 confirm:'Confirm the device certificate fingerprint through a trusted source and authorize this stick for NAS communication.',
 devices:'Bound devices',refresh:'Refresh connections',online:'Online',offline:'Offline',remove:'Remove record',
 removeConfirm:'Remove the local record? Revoke NAS authorization on the stick as well. Removal is disabled during a call.',
 links:{usb:'USB',wifi:'Wi-Fi',bluetooth:'Bluetooth'}
}
export function transportWords(locale:string){return locale.startsWith('zh')?zh:en}
