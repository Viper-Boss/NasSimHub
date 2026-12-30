export const displayCopy = (locale: string) => locale.startsWith('zh') ? {
  title: '显示偏好', local: '保存在此浏览器。每种界面风格可单独记住显示模式。',
  light: '浅色', dark: '深色', system: '跟随系统', oled: 'OLED 黑',
  color: '强调色', default: '风格默认', ocean: '海蓝', jade: '青翠', violet: '紫罗兰', rose: '玫瑰',
  reduce: '减少动效', hint: '静止首页星球和网络动画，简化界面切换。关闭时仍遵循系统的减弱动态效果设置。'
} : {
  title: 'Display', local: 'Saved in this browser. Each skin remembers its own display mode.',
  light: 'Light', dark: 'Dark', system: 'System', oled: 'OLED black',
  color: 'Accent', default: 'Skin default', ocean: 'Ocean', jade: 'Jade', violet: 'Violet', rose: 'Rose',
  reduce: 'Reduce motion', hint: 'Pause the globe and network animations and reduce transitions. System motion preferences still apply when off.'
}
