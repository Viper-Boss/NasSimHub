const zh = {
  scan: '查找 USB 设备',
  empty: '未发现可绑定的 RustSimHub 设备，请检查它是否直接连接到这台 NAS。',
  unavailable: '部分 USB 设备暂时无法读取。',
  unsupported: '部分设备的固件不支持 USB 绑定。',
  bind: '绑定到本机',
  bindConfirm: '确认写入绑定',
  replace: '更换绑定',
  replaceConfirm: '确认替换绑定',
  note: '请先核对设备 ID。确认后，网关会将本机的 USB 绑定信息写入所选设备。',
  confirm: '确认将上方设备的 USB 控制权限绑定到这台 NAS？',
  replaceWarning: '此操作会改写上方设备的 USB 绑定，原 NAS 将失去控制权限。请核对设备 ID 后再确认。',
  failure: '暂时无法确认 USB 状态。请重新查找并核对绑定结果。',
  demo: '演示模式不会扫描、绑定或写入真实设备。',
  bluetoothWrite: '确认后将更新所选设备和本机的蓝牙绑定。请先核对 MAC 地址和线路。',
  states: { available: '可绑定', bound: '已绑定 · USB 在线', owned_elsewhere: '已绑定另一台 NasSimHub', offline: '已记录 · USB 离线', unverified: '等待验证' },
  lines: { ready: 'SIM 就绪', absent: '未插 SIM', locked: 'SIM 已锁定', observing: '正在读取 SIM', unavailable: '暂时读不到 SIM' }
}
const en: typeof zh = {
  scan: 'Find USB devices',
  empty: 'No compatible RustSimHub device found. Check its direct USB connection to this NAS.',
  unavailable: 'Some USB devices could not be read.',
  unsupported: 'Some devices have firmware without USB binding support.',
  bind: 'Bind to this NAS',
  bindConfirm: 'Confirm and write binding',
  replace: 'Replace binding',
  replaceConfirm: 'Confirm replacement',
  note: 'Check the device ID. After confirmation the gateway writes this NAS binding to the selected device.',
  confirm: 'Allow this NAS to control the USB device shown above?',
  replaceWarning: 'Replacing this USB binding removes the previous NAS’s access. Check the device ID before confirming.',
  failure: 'USB status unconfirmed. Scan again to check the current binding.',
  demo: 'Demo mode does not scan, bind or write to physical devices.',
  bluetoothWrite: 'Confirming updates the Bluetooth binding on this NAS and the selected device. Check the MAC address and line first.',
  states: { available: 'Ready to bind', bound: 'Bound · USB online', owned_elsewhere: 'Bound to another NasSimHub', offline: 'Saved · USB offline', unverified: 'Awaiting verification' },
  lines: { ready: 'SIM ready', absent: 'No SIM', locked: 'SIM locked', observing: 'Reading SIM', unavailable: 'SIM unavailable' }
}
export const rustSimHubPairing = (locale: string) => locale.startsWith('zh') ? zh : en
