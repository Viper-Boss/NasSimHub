export const guideTitle=(locale:string)=>locale.startsWith('zh')?'首次安装向导':'First-time setup'

export const firstRun=(locale:string)=>locale.startsWith('zh')?{
 steps:['账号','配对设备','短信测试','通话自检','转发','通话录音'],
 help:[
  '管理员账号已创建。核对当前登录身份，在安全设置中检查密码与访问方式。',
  '在配对页发现设备，核对指纹再确认。返回这里刷新，选择实际要测试的 SIM 线路。',
  '先检查注册状态和短信能力。输入你能核实收件情况的号码，再进入短信编辑器填写测试内容。请在收件设备核对是否收到。',
  '检查线路语音和媒体能力。可单独试用麦克风，音轨取得后立即释放。实拨时请与对方核对双向声音。',
  '选择要转发的事件和目标。请核对目标地址，转发可能包含短信或来电信息。没有转发需求可跳过。',
  '默认录音会影响本机后续通话。请在取得通话参与者同意后再启用。'
 ],
 security:'账号安全', pair:'发现与配对', refresh:'刷新状态', line:'测试线路', none:'没有可用的 SIM 线路', number:'测试号码', ready:'线路检查通过', blocked:'线路尚未就绪，请检查网络、SIM 或设备能力',
 sms:'打开短信编辑器', call:'打开拨号盘', mic:'检查麦克风', micOK:'已取得音轨并释放麦克风', micFail:'无法取得有效音轨，请检查浏览器权限及安全连接',
 forwarding:'设置转发', channels:'已启用的通道', waiting:'尚未验证实际送达或接通', off:'关闭默认录音', on:'启用默认录音', enabled:'默认录音已开启', disabled:'默认录音已关闭',
 confirm:'确认继续', review:'请核对线路和号码。打开后还需手动发送或拨号，运营商可能收费。', changes:'将在设置页继续。请核对每项设置后再保存或发送测试。',
 unavailable:'信息不可用或已变化，请刷新后重试。', saved:'已保存', next:'下一步', prev:'上一步', leave:'返回设置', done:'结束向导', checking:'检查中…', back:'从其他页面返回时，可用浏览器后退继续本步骤。'
}:{
 steps:['Account','Pair a device','Test SMS','Check calls','Forwarding','Call recording'],
 help:[
  'Your administrator account is ready. Verify the signed-in account and review access in Security.',
  'Discover the device and verify its fingerprint before pairing. Return here, refresh and select a SIM line.',
  'Check registration and messaging capability. Enter a number you can verify, write a test message in the editor and check the receiving device.',
  'Check voice and media support. The optional microphone check releases the track immediately. Verify two-way audio with the other party during a real call.',
  'Review events and destinations. Forwarding may include messages and caller information. Skip if unnecessary.',
  'This default affects future calls on this NAS. Obtain participant consent before enabling recording.'
 ],
 security:'Account security', pair:'Discover and pair', refresh:'Refresh status', line:'Test line', none:'No SIM line available', number:'Test number', ready:'Line check passed', blocked:'Line unavailable. Check the network, SIM and device capabilities.',
 sms:'Open SMS editor', call:'Open dialer', mic:'Check microphone', micOK:'Audio track acquired and released', micFail:'No audio track. Check permissions and secure access.',
 forwarding:'Configure forwarding', channels:'Enabled channels', waiting:'Delivery and connection are unverified', off:'Disable default recording', on:'Enable default recording', enabled:'Default recording on', disabled:'Default recording off',
 confirm:'Continue', review:'Check the line and number. You still need to send or dial manually. Carrier charges may apply.', changes:'Continue in Settings. Check each option before saving changes or sending a test.',
 unavailable:'Information unavailable or changed. Refresh and retry.', saved:'Saved', next:'Next', prev:'Previous', leave:'Back to settings', done:'Finish setup', checking:'Checking…', back:'Use the browser Back button to resume this step after visiting another page.'
}
