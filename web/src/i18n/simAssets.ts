const zh = {
  cards: 'SIM 资产', map: '网关地图', add: '登记 SIM 卡', edit: '编辑资产', history: '账单历史', refresh: '刷新数据',
  total: '登记线路', online: '已注册网络', alerts: '需关注', stations: '网关与节点', all: '全部', search: '搜索名称、运营商、标签',
  nothing: '没有匹配的资产', noCards: '尚未发现 SIM 卡。可以先登记未插入的卡。', admin: '仅管理员可查看 SIM 资产。',
  host: '本机网关', remote: '已配对节点', manual: '手动登记', unbound: '未关联', module: '模组', lines: '线路', received: '最近上报',
  connected: '在线', disconnected: '离线', unknown: '状态未知', inactive: '未注册', detached: '历史线路', notLive: '未接入监控',
  label: '资产名称', carrier: '运营商', plan: '套餐名称', tag: '分组或备注', expires: '到期日期', last: '最近通信', threshold: '低余额提醒（元）',
  idleDays: '闲置天数提醒', manualUse: '手动补记使用日期', auto: '由线路自动关联', station: '所属网关', addStation: '登记网关', stationEdit: '位置与名称',
  stationName: '设备名称', place: '地点备注', lat: '纬度', lon: '经度', coordinateHint: '坐标可留空。填写时请同时输入纬度和经度，位置仅作手动标记。',
  mapped: '已标注位置', noPoints: '尚未标注位置', mapCaption: '世界位置示意图，仅显示管理员标注的坐标。节点状态来自当前网关，手动登记的网关不推测在线状态。',
  source: '来源', recorded: '记录时间', balance: '话费余额', remaining: '剩余流量', quota: '线路套餐', low: '余额偏低', expired: '已到期', due: '7 天内到期', idle: '长期未见通信',
  noHistory: '暂无可识别的账单。可在编辑资产时补记。', scope: '仅识别常见运营商服务号的收件，数值按短信时间显示，可能与实时余额不同。最近通信按短信、已接通通话和手动记录统计。', partial: '部分记录未加载，当前结果不完整。为避免误报，自动闲置提醒已暂停。',
  scan: '正在核对运营商短信…', bookError: '资产记录读取失败，已停用编辑。请刷新重试。', saveError: '保存失败，修改尚未写入。若其他管理员已更新，请关闭并刷新后重试。',
  networkError: '网关或节点数据未完整更新，受影响的在线状态暂不可用。', fixture: '演示模式仅用于预览，不连接实际设备。', delete: '移除登记', removeConfirm: '确认移除登记？不会删除 SIM 卡、设备或短信。',
  clearRecord: '清除备注与补记', invoice: '补记账单', capture: '从短信提取', paste: '可粘贴运营商短信提取数值，正文不会保存。', invalid: '未识别出余额或剩余流量，请核对后手动填写。',
  save: '保存', cancel: '取消', saved: '已保存', close: '关闭', deleteEntry: '删除补记', invalidCoords: '请输入成对有效坐标。', inUse: '请先解除已登记 SIM 卡与此网关的关联。',
  limit: '手动账单已达 100 条，请先删除不需要的记录。', options: '阈值留空即关闭对应提醒。到期前 7 天开始提醒。', loading: '正在读取资产…', update: '上次扫描', lastAuto: '通信记录', more: '显示更多', invalidName: '名称不能为空。', now: '截至', disconnectedDescription: '仅隐藏手动补记，原始短信请到消息页管理。'
}
const en: typeof zh = {
  cards: 'SIM assets', map: 'Gateway map', add: 'Register SIM', edit: 'Edit asset', history: 'Billing history', refresh: 'Refresh',
  total: 'SIM records', online: 'Network registered', alerts: 'Needs attention', stations: 'Gateways & nodes', all: 'All', search: 'Search by name, carrier or tag',
  nothing: 'No matching records', noCards: 'No SIMs detected. Register a card to track it offline.', admin: 'SIM assets are visible to administrators only.',
  host: 'Local gateway', remote: 'Paired node', manual: 'Manual', unbound: 'Unassigned', module: 'Modules', lines: 'Lines', received: 'Last seen',
  connected: 'Online', disconnected: 'Offline', unknown: 'Unknown', inactive: 'Unregistered', detached: 'Previous line', notLive: 'Unmonitored',
  label: 'Asset name', carrier: 'Carrier', plan: 'Plan', tag: 'Group or note', expires: 'Expiry date', last: 'Last activity', threshold: 'Low balance (CNY)',
  idleDays: 'Inactivity (days)', manualUse: 'Record usage date', auto: 'Linked by the gateway', station: 'Gateway', addStation: 'Register gateway', stationEdit: 'Name and location',
  stationName: 'Device name', place: 'Location label', lat: 'Latitude', lon: 'Longitude', coordinateHint: 'Coordinates are optional. Provide both latitude and longitude for a manual marker.',
  mapped: 'Mapped locations', noPoints: 'No markers yet', mapCaption: 'Approximate world map. Only manual coordinates are shown. Status comes from this gateway. Manually registered gateways are not monitored.',
  source: 'Source', recorded: 'Record time', balance: 'Balance', remaining: 'Data left', quota: 'Line plan', low: 'Low balance', expired: 'Expired', due: 'Expires in 7 days', idle: 'No recent activity',
  noHistory: 'No recognized records. Edit the asset to add a manual reading.', scope: 'Only incoming SMS from recognized carrier numbers are parsed. Readings may not reflect the current balance. Activity includes messages, connected calls and manual dates.', partial: 'Some records are unavailable. Inactivity alerts are paused to prevent false positives.',
  scan: 'Checking carrier messages…', bookError: 'Could not read SIM records. Editing is disabled until you refresh.', saveError: 'Changes could not be saved. If another administrator made changes, close the form and refresh before retrying.',
  networkError: 'Some device statuses are unavailable because gateway or node data could not be refreshed.', fixture: 'Preview only. No real devices are connected.', delete: 'Remove record', removeConfirm: 'Remove this record? This does not delete devices, SIMs or messages.',
  clearRecord: 'Clear manual details', invoice: 'Add billing record', capture: 'Extract from SMS', paste: 'Paste a carrier message to extract figures. Its contents are not saved.', invalid: 'No balance or remaining data found. Enter the figures manually.',
  save: 'Save', cancel: 'Cancel', saved: 'Saved', close: 'Close', deleteEntry: 'Remove entry', invalidCoords: 'Enter both latitude and longitude or neither.', inUse: 'Unlink registered SIMs before removing this gateway.',
  limit: 'The limit is 100 manual records. Remove old entries first.', options: 'Leave a threshold blank to disable it. Expiry alerts begin 7 days before expiry.', loading: 'Loading assets…', update: 'Last scan', lastAuto: 'Communication log', more: 'Show more', invalidName: 'Enter a name.', now: 'As of', disconnectedDescription: 'Only manual entries can be removed here. Manage original messages in the inbox.'
}
export function assetLabels(locale: string) { return locale.startsWith('zh') ? zh : en }
