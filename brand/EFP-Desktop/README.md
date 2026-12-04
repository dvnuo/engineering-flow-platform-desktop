# EFP Desktop 1.0 · 桌面主题

> 本仓库只保留应用实际用到的文件：`Logo/mark-light.svg`、`Motion/*-light.svg`、`Theme/theme.css`、`Windows/EFP-light.ico` 和 `Windows/EFP-light-1024.png`。下文提到的其余素材（Preview.html、Guide.pdf、macOS、Tray、Web、Reference、深色版本等）属于完整素材包，不在仓库中。

打开 Preview.html 可离线切换系统、浅色、深色和四种状态。窗口内的聊天与任务为视觉示例。Guide.pdf 是五页设计规范。图标和动画均无文字。所有颜色均为中性灰阶。

## 资源如何选

- Windows 目录提供多尺寸 ICO 和 16–1024 px PNG。macOS 目录提供 ICNS、原始 iconset。两个平台分别选 EFP-light 或 EFP-dark。安装包可固定选一个默认图标，应用内主题由程序控制。
- Tray 文件名按背景取名。浅色托盘选 on-light.ico，深色托盘选 on-dark.ico。macOS 菜单栏使用 EFPTemplate.png，按平台 API 启用模板着色，并一同保留 @2x、@3x。
- Logo/app 是带底板的完整图标。Logo/mark 是透明标志。浅色背景用 light，深色背景用 dark。保持 1:1 正方形和原有留白，勿拉伸。窗口内部和加载状态优先用 mark。
- Motion 用于产品。Reference 用于比较造型，保留原始四款 6.4 秒循环版，切勿把参考版笑眼直接用作完成反馈。
- Web 包含 favicon。Theme/theme.css 供 WebView 使用，Theme/tokens.json 供原生客户端或设计系统读取，尺寸以逻辑像素表示。

## WebView 接入示例

将 Theme、Logo、Motion 保持相对目录放入前端静态资源。下例假设页面与三个目录同层。可将 HTML 和脚本拆到项目已有的模板及脚本文件。

```html
<link rel="stylesheet" href="./Theme/theme.css">
<main class="efp-ui">
  <img id="efp-mark" width="64" height="64" alt="">
  <span id="efp-status" role="status"></span>
</main>
<script>
const root = document.documentElement
const dark = matchMedia('(prefers-color-scheme: dark)')
const reduce = matchMedia('(prefers-reduced-motion: reduce)')
let theme = 'system', state = 'idle'
const labels = {idle:'就绪', wink:'已收到', thinking:'处理中', success:'已完成', error:'任务失败', cancelled:'已取消'}
function render() {
  const mode = theme === 'system' ? (dark.matches ? 'dark' : 'light') : theme
  root.dataset.theme = mode
  const animated = !reduce.matches && ['idle','wink','thinking','success'].includes(state)
  const file = animated ? 'Motion/' + state : 'Logo/mark'
  document.getElementById('efp-mark').src = './' + file + '-' + mode + '.svg'
  document.getElementById('efp-status').textContent = labels[state]
}
function setTheme(next) { theme = next; render() }
function setState(next) { state = next; render() }
dark.addEventListener('change', render)
reduce.addEventListener('change', render)
render()
</script>
```

调用 setTheme('system' | 'light' | 'dark') 切换主题。示例只保存当前窗口状态，持久化可接入现有偏好设置。仅使用 CSS 时，移除根元素 data-theme 属性即可跟随系统。原生客户端可读取 themes.light 与 themes.dark，使用 metrics 下的数字设置尺寸。

## 状态与播放规则

| 事件 | 资源前缀 | 播放 |
|---|---|---|
| 等待输入 | idle | 6.4 秒循环，包含自然停顿 |
| 请求已接收 | wink | 0.52 秒一次。如果已经开始执行，直接切换到 thinking |
| 模型生成或工具执行 | thinking | 6.4 秒循环，早结束早切换 |
| 成功 | success | 0.76 秒一次，结束时恢复静态轮廓 |
| 失败或取消 | Logo/mark | 保持静态，旁边显示原因及后续操作 |

应用主动调用 setState('thinking') 等方法。单次动效只表示发生了对应事件。任务实际状态由程序管理，无需等待动画播放完毕。重复触发同一单次事件时可重新挂载 SVG 并重置动画时间。系统偏好减少动画时统一使用静态标志。屏幕阅读器读取相邻状态文本，标志作为装饰图使用空 alt。渲染环境不支持 SVG 动画时直接使用 Logo 中对应静态文件。

## 发布前检查

1. 在 Windows 的 100%、125%、150%、200% 缩放下核对任务栏、窗口标题及托盘。在 macOS 的普通和高分屏上检查 Dock 与菜单栏。
2. 核对 Light、Dark、跟随系统三种设置，尤其是深色托盘配浅色窗口。
3. 试跑快速成功、长时间执行、取消、失败、重复提交。单次动作应只播放一次。减少动态效果时状态文字仍应更新。
4. 测试键盘焦点与高对比度设置。高对比度环境允许系统接管色彩，状态同时提供文字或形状。
