# NasSimHub Web

NasSimHub 的 Vue 3 + TypeScript 前端，包含消息、联系人、通话、录音、流量、SIM 节点、nMobile、短信转发、诊断、安全、设置和控制中心。

## 本地启动

需要 Node.js 22 或更新版本。首次使用先安装依赖：

```bash
cd web
npm ci
```

Windows 双击本目录的 `preview.cmd` 可以启动演示。终端的默认开发命令使用配置的后端：

```bash
npm run dev
```

演示模式使用内置数据，不连接真实设备，适合查看界面和交互：

```bash
VITE_MODEMDECK_FIXTURE=1 npm run dev
```

演示模式的导航包含首页、通信、设备、网络和入口库。桌面侧栏底部和手机顶栏菜单均可进入设置。按 `Ctrl+K` 或 `⌘K` 可打开全局搜索。

连接真实后端时，不要设置 `VITE_MODEMDECK_FIXTURE`。开发服务器默认把 `/api` 代理到 `http://127.0.0.1:8080`，可通过 `VITE_API_PROXY_TARGET` 修改。Windows 下也可运行 `preview.cmd --live`。

## 检查与构建

```bash
npm run typecheck
npm run lint
npm test
npm run build
```

- `npm test` 运行接口契约和运行时组件测试。
- `npm run build` 先执行类型检查，再生成生产包并检查体积预算。
- 生产包位于 `dist/`，由 Go 服务嵌入提供；不要直接用 `file://` 打开。
- 入口库保存在当前浏览器的 localStorage 中，不上传、不同步。清除浏览器站点数据会重置入口库。

## 环境变量

| 变量 | 用途 |
| --- | --- |
| `VITE_MODEMDECK_FIXTURE=1` | 仅在开发环境启用演示数据 |
| `VITE_API_PROXY_TARGET` | 开发服务器 `/api` 代理目标 |
| `VITE_DEV_HOST` | 开发服务器监听地址，默认 `127.0.0.1` |
| `VITE_MODEMDECK_BUILD_ID` | 可选的构建版本标识 |

演示开关只在开发模式生效，生产构建不会注入演示网关。登录页跟随系统和浏览器语言，可手动切换。通话质量入口为 `/center/quality`。
