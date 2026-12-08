# AGENTS.md

本仓库的开发流程。这里只说这个项目怎么改、怎么验。

## 技术前提

Go + MyGo 原生 UI，**没有 webview、没有前端构建、没有 JS**。别引入 Vite、别写 `.tsx`。
无 cgo，Windows API 走 `syscall.NewLazyDLL`。

## 改一个东西的流程

1. **先看测试**。布局相关先跑 `go test ./internal/panel`，它会把现状钉出来。
2. **改代码**，别加抽象层。这个项目小，直接写就是最好的抽象。
3. **跑这四条**，缺一不可：

   ```powershell
   go build ./...
   go vet ./...
   go tool mygo vet          # 原生 UI 的 build 生命周期，go vet 抓不到
   go test ./...
   ```

4. **改了界面就出图看**：`go run ./cmd/preview -out docs`，它会渲染四张 PNG（仪表盘、设置、迷你悬浮条、详情页）。
   数值全绿但画面被切是这类固定尺寸布局的典型失败方式，必须看。
5. **改了代码就打包**：

   ```powershell
   go tool mygo build
   ```

   出 `build/windows-amd64/`：`SeeAll.exe` 与 `SeeAll Setup <版本> amd64.exe`。**不需要**再把 exe 复制到仓库根目录。

   改了代码（`.go`、`go.mod`、资源、图标）就要打，只改文档和注释不用。
   `build/` 在 `.gitignore` 里，产物不进版本库，所以**不打包就等于没交付**——提交里说得再好，
   `build/` 里还是上一版。

6. **同步文档**：用户可见的行为改 `README.md`，架构或约定改 `docs/design.md`，
   行为变更记到 `CHANGELOG.md` 的 `[未发布]`。改了面板就重出 `docs/*.png`。
7. **提交并同步到 GitHub**：`type: 中文简述`（feat / fix / refactor / chore / docs），
   body 讲为什么这么改，不复述 diff。**每次提交都要同步到 GitHub**（`git push origin main`）。

## 改配置文件和日志

`seeall.json`、`traffic.json` 和 `logs/seeall.log` 位于系统默认用户数据目录（Windows 下为 `%AppData%\SeeAll`），也是应用**开着就在用**的东西。
想改它们做验证（比如把 `gpu` 改成一张不存在的显卡看失败路径），先停实例再等两秒：

```powershell
Get-Process SeeAll -ErrorAction SilentlyContinue | Stop-Process -Force
Start-Sleep -Seconds 2        # 句柄释放要一会儿，立刻改会撞上同一个文件
```

**改完必须读回来核对，别只看命令报没报错。** 被占用的文件上 `sed -i`、`rm`、
`Copy-Item` 都可能什么也没做而退出码是 0，你以为恢复了、其实没恢复——下次启动还是
坏配置，然后又要从头查一遍。`sed -i` 尤其隐蔽：它写临时文件再改名，
改名被拒时一样是 0。

## 测试的要求

**只照抄实现逻辑的测试等于没测。** 写完问自己：这条测试能发现什么错误的改动？
答不上来就别写。

写完还要**证明它会失败**：临时把修复撤掉跑一遍，看它红。撤掉还是绿的，说明测试没咬住东西。

- 布局断言一律用 `ui.NewTester(p.View, DesignWidth, DesignHeight)` 无头渲染。
  用 `SetCursorPos` + `mouse_event` 驱动真窗口在远程/无焦点会话里会**静默失效**
  （点了没反应也不报错），搭在上面的验证等于没验证。
- 需要硬件的用 `t.Skip`，别用 `t.Fatal`。

## 几条会踩的坑

- `Padding` 是 CSS 顺序：两参数是 **（垂直, 水平）**，写反卡片就缩一圈。
- 主面板尺寸的设计单位是**物理像素**（`660×1110`），窗口收 DIP，`Fit` 必须传 `ScaleFactor`；迷你悬浮条（`368×38`）直接是 **DIP**，`FitMini` 不乘缩放。
- 单行截断用 `MaxLines(1)` + `MaxWidth`，**不要加 `NoWrap`**：MyGo shaper 遇到 `NoWrap` 会按 0 宽度排版，文字照样画到卡片/胶囊外，而且数值断言全绿。
- `ui.Element` 只活一个 build pass，别存进结构体或跨 goroutine 传（`mygo vet` 会抓）。
- 要量控件本身就得写 `.Label()`，否则 `Tester.Find` 量到的是内层文字盒。
- 查 MyGo 控件行为或 API 优先看仓库根目录的 `.ref/mygo`（已忽略，以 `go.mod` 版本为准），别凭记忆猜。
- 面板侧系统副作用（剪贴板、打开路径、结束进程、屏幕常亮、全局快捷键）都挂在 `panel.App` 回调上，单测替换回调避免真机副作用；耗时采样可实现 `SetVisible(bool)`，在隐藏态和迷你态下跳过或降频。
- 宿主**没有定时器**：采样频率写在各插件自己的 `Start()` 里，别在 Manifest 上找。
- 显卡计数器按 LUID 区分，直接 `sum()` 得到的是"所有卡加起来"。
- 联网取的数（天气）**必须能没有**：失败保留上一次、超过三次刷新按没有处理、同一句错误只写一行日志，
  面板退回下一档显示（`Snapshot.Weather` 为 nil 就画回健康分）。别让网络超时卡住本机两秒一次的采样。

## 不要做

- 不要在视图里做 I/O 或起 goroutine。
- 不要为了让测试过而放宽断言——先判断是代码错还是测试错。
- 不要在没验证的情况下说"已上真机验证"。
