# SeeAll 设计与接口约定

SeeAll 是「鼠标电量显示」的完全重写：同一个托盘小工具，但内核换成了插件化监控。
用 Go + [MyGo](https://mygo.egoist.dev/)（原生 UI，无 webview、无前端构建）。

## 一句话

托盘点开一块竖版面板：顶部标签选**监控对象**（插件的实例），下面是它的当前值和读数列表；标题栏的齿轮进配置页。
新增一种「可监控的东西」= 写一个实现 `plugin.Plugin` 的包，加进 `internal/app/builtin.go` 的切片。

## 分层

```
core    ← 与插件无关的读数模型（Reading / Snapshot / Status / Severity / Ring / 单位格式化）
plugin  ← 插件契约（Plugin / Instance / Manifest / Env / Settings），只依赖 core
plugins/* ← 具体插件（mouse、bluetooth、gamepad、system、servers、services、docker、ai、custom），依赖 core + plugin + hid（需要时）
app     ← 宿主：加载/保存设置、创建与停止实例、快照与历史，只依赖 core + plugin + plugins
panel   ← 视图，依赖 app + core + plugin + mygo/ui
tray    ← 图标绘制与面板定位，只依赖 mygo（无 UI 依赖）
main    ← 组装：窗口、托盘、菜单、自启
```

依赖方向单一，插件不知道面板存在，面板不知道 HID 存在。

## 插件契约

```go
type Plugin interface {
	Manifest() Manifest
	New(env *Env) Instance
}

type Instance interface {
	Start()          // 起 goroutine，立刻返回
	Stop()           // 停干净
	Poll()           // 立刻取一次快照，任意 goroutine 可调
}
```

`Env` 是插件能用的全部：`Settings()` 读自己那几项、`Publish(core.Snapshot)` 上报、
`Logf()` 写日志。
插件不碰 UI、不碰文件路径、不管生命周期——取消也是：由 `Start()` 的 goroutine
自己看退出信号，宿主只调 `Instance.Stop()`。

`Manifest` 声明：ID、显示名、一句话说明、分组（设备/本机/服务）、图标、
设置字段（`Setting{Key,Label,Type,Default,...}`）、默认实例名，
`Combined`——这个插件的读数描述同一个东西，页面用一张卡装下（鼠标/蓝牙），
以及 `HideWhenOffline`——可选外设（蓝牙）离线且无读数时不在仪表盘占空位，连上才现身。

**Manifest 只放有人在读的字段。** 采样频率写在各插件的 `Start()` 里（宿主没有定时器），
「未验证协议」的标记在它真的有一个未验证协议时才加回来。

设置页完全由 `Manifest.Settings` 生成：加一个字段就多一个控件，UI 代码不用动。
反过来也成立：**一个没有任何设置字段的插件不在这页上出卡片**——这页的每一条都是能改的东西，
一个只写着自己名字和一句话的卡片不是设置。

## 宿主

```go
host := app.NewHost(dataDir)   // 带内置插件
host.Load()                    // 读 seeall.json；没有就按默认插件各建一个实例
host.AdoptLegacySettings()     // 只有真程序调：接管旧版留在 %AppData% 的设置
host.Instances() []*Instance   // 侧栏顺序
host.Instance(id) *Instance
host.Refresh(); host.RefreshOne(id)
host.Add(pluginID, name, values) *Instance
host.Remove(id)
host.StartAtLogin() bool; host.SetStartAtLogin(bool)
host.LastInstance() string; host.SetLastInstance(id)
host.Inject(id, snap) bool; host.InjectHistory(id, reading, values)
```

`Instance` 对外只有 `Snapshot()`、`History(readingID)`、`Manifest()`、`Settings()`。
快照由 `Env.Publish` 写进来，宿主顺手把它塞进每项读数的环形历史（120 点），面板的小折线就是这么来的。

并发约定：插件的 goroutine 只调 `Publish`；宿主用 `OnChange` 通知界面重绘；
界面只在主线程读。`App.View` 不写任何跨线程状态。

## 读数模型

```go
type Reading struct {
	ID, Label string
	Value     float64
	Unit      Unit      // %、B、bit/s、ms、s，或任意 Unit("W")
	Text      string    // 有它就显示文字，不显示数字
	Severity  Severity  // none / ok / info / warn / critical / offline
	Badge     string    // 卡片标题右边的短标签：「2.24 GHz」「C: · 159 GB」
	Detail    string    // 副行：「2 秒前」「2.1 GB / 5.9 GB」
	At        time.Time
}
```

`Snapshot.Primary` 指定「这页的大数字用哪项」——电量页要环、CPU 页要百分比。
不指定就退化成「最严重的那项」。`Snapshot.Title` 是设备的真名，鼠标取自接收器的产品字符串
（`HidD_GetProductString`），不是按 VID 猜的。

仪表盘还要两种读数模型之外的**关于机器而不是测量值**的东西，它们同样由插件发布，
面板不猜：

```go
type Fact struct{ Label, Value string }   // 头部胶囊；Text() 把两段拼成一句
type Process struct{ Name string; Mem, CPU float64 } // Mem 字节，CPU 整机百分比

Snapshot.Health      int    // 0–100，0 = 这个插件不打分
Snapshot.HealthNote  string // 「很好」
Snapshot.Facts       []Fact
Snapshot.Processes   []Process
```

**读数 ID 是插件与面板的契约**：面板把 `cpu/gpu/mem/disk/net/temp` 摆成六张核心轨道，
`vram` 并进 GPU 的说明行，`uptime` 只进头部的胶囊，`battery` 与鼠标/蓝牙/手柄等电量外设统一合并进一行与其余轨道同高同风格（无框 + 底细线）的全宽「设备电量」环形轨道；
非电量扩展插件（服务器/服务/Docker/本地 AI/自定义）及不认识的读数按两列轨道追加在下方。`Badge` 是卡片的标题行右边那个小标签，
写数字说不出来的那半句（频率、型号、卷标、健康度）。

**Health 由插件算，不由面板算**：什么算「健康」是那个插件的事（鼠标拿电量当分数，
本机按 CPU/内存/GPU/温度/磁盘/电池各自的免罚区间扣分），读不到的维度不扣分。
`0` 是保留值：面板画设备名而不是一个假分数。

**Processes 按程序名在插件里合并**：浏览器是十几个进程，五行 chrome 不如一行「chrome」。

## 面板

停在**屏幕右下角，离边缘和任务栏各 8 像素**——`tray.Inset(work, marginDIPs)` 把工作区
内缩，`tray.Dock(area, w, h)` 再右下对齐。工作区本身已排除任务栏，边距是额外留的浮起感。

**尺寸的单位是物理像素，不是 DIP。** 设计稿画的是 660×1110 px，而窗口只收 DIP，
所以 `panel.Fit` 和 `panel.MarginDIP` 都要显示器的 `ScaleFactor`：

```go
const DesignWidth, DesignHeight = 660, 1110  // 像素
Width  = round(660 / scale)                  // DIP：1x→660，1.5x→440，2x→330
Height = round(1110 / scale)
```

这样面板在任何缩放下都占同样多的屏幕像素。写反了（把 660×1110 当 DIP）在 150% 的机器上
会变成 990×1665 px，大一倍半——`fit_test.go` 有一条测试专门钉这个换算。

放不下时按高度等比缩，宽度再兜一次底。屏幕再大也不跟着长——托盘面板不该铺满屏幕。

一次算定，关掉重开都不变；内容装不下时页内滚动。**这是从老项目继承的硬约束**：
老版本用 `SizeToContent` 让窗口贴着内容长，结果设置页一开就长出屏幕外。
现在页面容器是 `Grow(1) + Shrink(1) + Basis(0)`，页头永远在顶部。

**1110 这个高度是量出来的**：150% 下面板是 440×740 DIP，整页（头、四行卡、进程卡、
16 的底部留白）量到 728 DIP，留 12 DIP 余量。卡高一改这条就破，`dashboard_test.go`
在三个窗口尺寸下断言所有内容都在窗口内。

### 一页

面板只有一套外观语言，并支持**跟随 Windows 系统自动切换浅色 / 深色**（也可在设置页「外观」中固定浅色或深色），同样**只有一页**：`Selected` 只在「是不是设置页」上有意义，其余时候画的是所有监控项的聚合页。

整体采用 **Win11 Acrylic 玻璃底 + 两列双轨波形** 语言：Win11 真机启用 `VibrancyAcrylic` 半透明磨砂底（`c.Vibrancy() == true`），Win10 与无头渲染自动回退至柔和浅灰蓝 / 通透冷灰蓝渐变实色；浅色常态波形为墨色，深色为清爽冰蓝，电量采用薄荷绿，仅警告/危急态切换琥珀/红。自上而下排布为：
1. 头部（左侧大温度与两行天气/城市，无天气时退回大健康分；右侧紧凑健康分与一排 26×26 裸图标工具按钮：刷新、手机音频（启用时出现）、常亮、固定、迷你条、设置；下方点分硬件摘要条与细分割线）
2. 两列统一指标轨道 + 单行环形「设备电量」轨道（动态波动类 CPU / GPU / 内存 / 网络 / 温度渲染 60 根峰值保留竖条波形，带 50% 虚线与底基线；可用空间及服务器/服务/Docker/本地 AI 等扩展项渲染带 25% 刻度的 6px 细水平条；本机电池、无线鼠标、已连接蓝牙耳机/外设与手柄全部合并进一行与其余轨道完全等高（76 DIP）、无框底细线的「设备电量」轨道，左侧显示标题与摘要/告警，右侧按电池 → 鼠标 → 蓝牙 → 手柄稳定顺序横向并排圆形进度环——单电池设备画完整圆环，支持左右耳独立电量的 TWS 耳机自动将同一圆环拆分为 12/6 点对称断开的**左右两个半圆环**分别由下向上蓄能并独立着色，环内居中设备图标、环下显示等宽百分比或 `左/右` 数值，点击进入统一「设备电量」详情页展示左耳/右耳/充电盒独立进度条并支持二次下钻到单设备趋势页与逐级返回）
3. 高占用进程表（前 6 行，支持内存 / % CPU 排序切换、按占比渲染的淡色底条、悬停打开目录与二次确认结束）

详情页大趋势图与主面板统一采用 60 根竖条柱状图，设置页沿用轻玻璃分组卡片；迷你悬浮条（368×38 DIP）同步为 5 段 12 根清晰竖条波形（外设电量用薄荷绿细条）与右侧展开按钮。

面板每帧根据系统深浅色与用户「外观」偏好调用 `dashForMode`，控件、滚动条、开关、迷你悬浮条统一跟随浅色或深色主题。

键盘 `Esc` 采用逐级返回：在设置页或详情下钻页先返回主面板，在主面板再收起窗口（不抢占已聚焦输入框或下拉菜单的 `Esc`）。进程列表在鼠标悬停或处于「确认结束」态时冻结行序但保留实时数值，避免 2 秒刷新重排导致误点。

**卡片一律同尺寸**（`dashCardH`，两列）。电池和鼠标不是横条也不是环，而是和 CPU 一样的一张卡：
数字是电量，图形是进度条。设备卡多一处别人没有的位置：**数字那行的另一端**是设备的另一个
数字——鼠标的 DPI 就摆在那儿，读作电量的属性；最下面一行只写设备名（`Rapoo Gaming Device`）。
`dashDeviceLines` 把设备的多条读数分成这两处，不止一种数字时先来的进右侧、其余还留在说明行。
机器与设备的分界是 `Manifest().Combined`，**不是快照里有没有 Health**——鼠标插件也发 Health，
按快照特征判会把鼠标当成机器，整页反过来。设备掉线时卡还在：数字「—」、徽标「未连接」。

徽标（`Reading.Badge`）是插件告诉卡片写什么的地方：GPU 写型号（面板不画温度，型号才是认得出
那张卡的东西），CPU 写频率，磁盘写卷标，电池写健康度。面板给徽标留了上限宽度（半张卡），
型号再长也压不掉标题；放不下的部分**按词收尾**（`fitBadge`：「RTX 3060…」而不是
「RTX 3060 La…」），原文留在 `Description` 里给读屏。

**放不下的单行文字，收尾靠 `MaxLines(1)`，不能加 `NoWrap`。** MyGo 的 shaper 遇到 `NoWrap`
会把排版宽度当成 0，一行照原样排完，于是 `MaxWidth` 只夹住了盒子、字形照样画到盒子外——
胶囊盖在隔壁胶囊上、型号压过卡片边缘，数值断言全绿，画面上却是坏的。所以这里的规矩是：
**可能被夹窄的文字一律 `MaxLines(1)` + `MaxWidth`，`NoWrap` 只留给不可能变窄的**（大数字、
单位、`设置` 这种标题）。头部的四个胶囊同理：一行放不下时按「水填」分配宽度（`factCaps`，
短的先按原样站住，剩下的平分给长的），再靠 `MaxLines(1)` 收尾。

头在 `Health == 0` 时改画机器名——一个不打分的数据源不该顶着一个假分数。进程卡没有数据就整块不出现。

### 天气

头顶那个位置本来只归健康分，现在归天气：`Snapshot.Weather` 非 nil 时，左边画天气的图形、温度和一句
「天气 · 城市」（`多云 · 重庆`，和原来的「太阳 + 大数字 + 评语」同一个节奏，说的是地方而不是机器）；
健康分退到第一行右端，做成和 `Facts` 一样的胶囊（`90 很好`，绿色描字）。`Weather` 为 nil 时画面回到
原样：大评分 + 评语。这和 `Health == 0` 改画机器名是同一条链：有什么画什么，都没有就退回下一档。

天气和城市是一个 `ui.RichText`、两个 `ui.Span`：天气第二档颜色，城市第三档（`dashNoteSize` 是同一个
字号），中间自己带分隔符——缺哪个就不拼哪个，不会留一个孤零零的「·」。城市不另起一行：头部没有第二行
的高度，多一行就要从整页那 12 DIP 余量里挤。取数时间放 tooltip（`天气 13:41 更新`）：头上没有地方再
放它，它每次刷新都在变。

**评分胶囊不在 `Facts` 那一行。** 四颗胶囊在 440 DIP 下正好排满（量出来字到 406，框宽 408），第五颗
塞进去就得把「已运行 2天18小时」裁掉两个字。所以评分胶囊画在第一行、挨着两个图标按钮；
`TestTheScoreNeverCrowdsTheFacts` 钉住这件事：天气在、四颗胶囊一个不裁、评分在它们上面那一行。

**天气不是读数**：不进 `Readings`，也不占一张卡。它来自插件之外的服务，可以没有，所以是 `Snapshot`
上的可选字段，而不是一条每天都会有的读数。

来源和节奏在 `internal/weather` 与 `system/weather.go`：

- **城市**：先问 `myip.ipip.net`（回答「当前 IP：… 来自于：中国 重庆 重庆」），城市名交给
  Open-Meteo 的 geocoding 换经纬度；这条不通就退到 `ipwho.is`（城市和经纬度一次给全）。
- **天空**：`api.open-meteo.com/v1/forecast?current=temperature_2m,weather_code`。WMO 码到中文
  和图形的映射在 `weather.Report` 的 `Text()` / `Kind()` 里，面板只认 `Kind` 的七个名字
  （sun / partly / cloud / fog / rain / snow / thunder），不认码。
- **节奏**：面板可见时十五分钟一次，在插件自己的 goroutine 上跑；面板隐藏在托盘期间暂停定时外网请求，重新打开时若无新鲜缓存再立即补拉；点刷新会强制唤醒。机器本身两秒/五秒一次，两者互不阻塞。
- **失败**：保留上一次成功的结果，同一句错误只写一行日志；**超过 45 分钟**（三次刷新）的结果按没有
  处理——合盖睡一夜醒来，不该显示昨晚的温度。
- **城市可以手动指定**：`city` 设置非空就跳过定位服务，直接 `FetchCity` 走 geocoding；空（默认）就是
  问 IP 服务。这是全局代理 / TUN 模式下唯一成立的办法，因为出口 IP 那时候一定不是本地的。设置项每
  次取数都重新读，所以设置页保存时触发的那次 `Poll` 就够，不用重启。填的内容原样交给 geocoder，
  头上显示的是 geocoder 认得的名字（`chongqing` → 重庆）。

设置页的页头换成「‹ 返回 + 设置」：返回目标用 `Host.LastInstance()`（`SetSelected(SettingsPage)`
本来就不写它），所以从哪一页进来就回哪一页。

### 设置页

按三类分组卡片排布：「应用」（外观、开机自启、全局快捷键、不透明度）、「托盘与悬浮条」（托盘图标、异常优先提醒、悬浮条指标、全屏自动隐身）、以及各插件自己声明的设置项（本机城市/GPU、服务器列表/默认私钥、服务探活目标/跳过证书校验）。
**没有「添加/移除监控项」，也没有「通知」**——监控项就是内置的五个插件，`Host.Load`
每次都为每个插件建实例，配置文件只存它们的设置值，不存「跑哪几个」。文件里没有的插件也会
被建起来：一个旧文件不该让新插件永远不出现。

**短项排一行，长列表占整行。** 短字段（「城市」、下拉框、开关）名字和说明在左、控件在右，右边缘落在卡片内边缘（宽 `controlW`）；需要输入多条目标或路径的字段声明 `Setting.Wide = true`（如服务器列表、默认私钥、探活目标），标题与说明在上、输入框在下方铺满整张卡片宽度，方便检视与编辑。

**接收器不靠用户报身份。** 鼠标插件没有设置项，因为它按 collection 找设备：usage page
`0xFF00` / usage `0x0002` 是谁的都读（`mouse.IsBatteryChannel`），VID 从前是一个要用户
自己查的十六进制数，现在只是注释里那句「验证过的硬件是 `24AE:185A`」。放宽到所有厂商之后，
`ParseFrame` 成了唯一的闸门——扫到但不是这套协议发不出状态帧，就永远是「等待接收器广播」，
不会有假读数。多个候选同时打开时，面板上的设备名只取**真的发过帧**的那个接收器的产品字符串，
不取先打开的那个。旧的配置文件里残留的 `vid` 会被 `Settings.Load` 丢掉（插件不再声明这个键）。

设置项的 `Options` 是静态的；`Setting.OptionsFor` 留给只有运行时才知道的列表
（显卡那张卡），设置页每帧问一次。**只有一项可选的 choice 不出现**——一个只有一个答案的
问题不是问题，没有显卡的机器就不该有「监控哪张显卡」这一行。

`Settings.Load` 只收 manifest 还声明着的键：插件不再提供的设置（比如本机那行已经删掉的「盘符」）
读进来就丢掉，配置文件里不会留一个没人认识的值，下次保存也就没了。

### 不透明度

设置页「应用」卡最下面一条滑块，把整个窗口调淡，范围 40%–100%，存在配置文件的
`ui.opacity`（没这个字段就是 100%，老配置文件因此不用迁移）。

几个刻意的选择：

- **叫「不透明度」不叫「透明度」**：100% 必须等于「面板一直是的样子」。叫透明度的话
  100% 就是一块看不见的玻璃，这页上没有任何别的控件是这种反向语义。
- **下限 40%**：面板没有边框也没有抓手，淡到看不见就找不回来了。`Host.MinPanelOpacity`
  是唯一的事实来源，滑块和文件读取都过 `clampOpacity`。
- **拖动时只动窗口，松手才落盘**：`panel.App.OnOpacity` 每帧调 `Window.SetOpacity`，
  但要等指针抬起才 `Host.SetPanelOpacity`。一秒六十次重写设置文件不是功能，是磁盘问题。
- **先有窗口还是先有值**：面板在读配置文件之前就建好了，所以读完之后调一次
  `SyncOpacity`，把值推给窗口。忘了这一步的表现是「文件里写着 40%，启动却是全实心」。

Windows 11 22H2+（build 22621+）上窗口通过 `WS_EX_NOREDIRECTIONBITMAP` + DirectComposition 逐像素预乘 Alpha 合成，所以窗口级不透明度恒为 `1.0`，「不透明度」只缩放画布渐变与卡片表面底色的 Alpha，文字、图标、波形与进度条始终保持 100% 不透明清晰锐利（主面板、详情页、设置页、迷你悬浮条与托盘浮层菜单一致生效）；Win10 等不支持逐像素合成的环境自动回退到 `WS_EX_LAYERED` + `SetLayeredWindowAttributes` 整窗透明。

面板里没有状态栏：日志和退出留在托盘右键菜单，面板只负责看。

### 屏幕常亮

头部的常亮按钮是一个**模式**而不是一次动作：按下去要 `ES_DISPLAY_REQUIRED | ES_SYSTEM_REQUIRED`，
屏幕不再自己关、机器也不进睡眠，图标从第三档灰换成强调色；再按一下交还电源计划，退出应用时也交还。
它不落在任何插件上——一个 `Snapshot` 里没有「屏幕」，这是这台机器的事，不是某个监控项的事——
所以 `internal/awake` 自己一条锁定线程，`panel.App.OnKeepAwake` 是唯一的口子，
失败就弹一句 toast 并把按钮留在暗的：亮着却照样黑屏的按钮是这一页唯一能撒的谎。

- **状态是线程的，不是进程的**：`SetThreadExecutionState` 的标记跟着调用它的线程走，线程一被回收
  请求就没了。所以 keeper 起一条 `runtime.LockOSThread` 的 goroutine 专门调它，面板在哪条线程
  上画都无所谓。
- **返回值不能当成败**：它回的是**调用前**的状态，新线程上是 0，失败也是 0。所以 `apply` 设完
  再问一次，看上一句要求的位有没有真的立在那儿（`TestTheHoldReachesWindows` 也是这么看的）。
- **不跨重启记住**：这是「这一个小时别黑屏」，不是一项偏好。写进 `seeall.json` 的话，
  昨晚上开的会会让今晚的机器莫名一直亮。
- **窄了先让位**：面板 420 DIP 以下先收起迷你悬浮条按钮（`Ctrl+M` 与托盘菜单仍可用），400 DIP 以下收起固定图钉（`Ctrl+P` 与托盘菜单仍可用），340 DIP 以下收起手机音频按钮（托盘菜单仍可用），300 DIP 以下收起常亮——
  再窄就只剩刷新和设置，那两个没有别的入口。挤一挤能把齿轮挤出窗口，那比少一个按钮糟。

`internal/panel/fit_test.go` 把三个页面按「桌面」和「笔记本」两种可用区各渲染一遍，
断言标题栏在顶部、标签页在其下、页面内容在标签页之下且起点在窗口内——这是能自动发现
「内容撑破固定高度」的手段，因为失败方式是画面被切，数值上全绿。

## 托盘与定位

`tray.Icon(State)` 画 64×64 高 DPI PNG：采用单通道解析式 SDF 绘制半透明表盘底衬、圆角端点进度弧与居中圆角几何矢量数字（1/2/3 位数自适应字号与留白，离线画居中短横线），深浅任务栏各用一套墨色，`Tray.Dark()` 与 `OnAppearanceChange` 跟着变。右键菜单采用原生亚克力毛玻璃浮层（`mygo.NewFlyout` + `internal/panel/traymenu.go`）。

`tray.Inset` 与 `tray.Dock` 都是纯函数，表驱动测试覆盖多显示器、超大面板、
边距小于 1 像素三种边界。

所有配色走 `palette`，跟随系统深浅色；自定义形状（环、折线、圆点）都用
`ui.Element.Draw` 画，没有图片资源。

## 环境与构建

- Go 1.27+，`go.mod` 只依赖 `github.com/egoist/mygo` 与 `golang.org/x/sys`。
- 无 cgo：Windows API 全走 `syscall.NewLazyDLL`，HID 用 setupapi/hid/kernel32。
- `mygo.json` 是应用配置（名字、identifier、版本、图标）。
- `go tool mygo build` 出 `build/windows-amd64/SeeAll.exe` 与安装包。

## 日志

日志只记**真正失败**的事，不记流程：面板上看得到的东西（读数、状态、离线）不需要
再抄一份到文件里。

失败分两种，都要留痕：

- **报错的失败**——`hid.Enumerate` 失败、读报文被打断。走 `mouse.fail()`，它同时写面板和日志。
  打开某个候选 collection 失败不算：所有厂商的同类 collection 都是候选，别人家打不开的那个
  不该盖在正在用的鼠标上，只有**一个都没打开**时才把它写进面板和日志。
- **不报错的失败**——接收器没插时 `Enumerate` 返回空列表而不是错误；性能计数器某
  一项在这台机器上不存在。这类「静默降级」原本只在页面上表现为少一张卡，日志里
  什么都没有，所以每一处都显式 `Logf`。

同一条问题只在**变化时**记一次：`ensureReaders` 每三秒跑一次，不设防的话一个没插的
接收器会让日志变成一句话复制一千遍。判据是「这条和上一条不同」，问题消失时把记录清掉，
这样它再次出现才算新事件。

## 诚实边界

- 雷柏接收器**没有读回通道**：除状态帧里的 DPI，写进去的参数无法确认。
  SeeAll 这一版只读不写，不做「你以为写进去了」的显示。
- HID 读取只有 Windows 实现，其他平台编译通过但鼠标插件报没有通道。
- 网络速率、GPU 占用与显存只有 Windows 实现：它们走 `pdh.dll` 的性能计数器
  （`\Network Interface(*)\Bytes Received/sec`、`\GPU Engine(*)\Utilization Percentage`、
  `\GPU Adapter Memory(*)\Dedicated Usage`）。其他平台的 `sampler` 不填这几项，
  插件就不报对应的读数。
- **显卡是按 LUID 分开读的**。性能计数器把每张卡的每个引擎都放在同一个计数器里，实例名
  是 `pid_12772_luid_0x00000000_0x0000E3CD_phys_0_eng_0_engtype_3D`；不认这个 LUID，
  求和出来的是「所有卡加起来」。设置页选中哪张卡，就只累加那张卡的实例。
- 显卡列表走 DXGI（`CreateDXGIFactory1` + `EnumAdapters1` + `GetDesc1`），与任务管理器
  「性能」页同一份来源：名字、显存（`DedicatedVideoMemory`）、LUID 都在 `DXGI_ADAPTER_DESC1` 里。
  不用注册表 `HardwareInformation.qwMemorySize` 了——那是按驱动实例排的，和计数器的 LUID
  对不上，同一块卡在 DXGI 里还可能列出两次。
- 只有**有引擎计数**的适配器才出现在选择里：DXGI 会把同一块 3060 列两次（一个没有引擎），
  也可能列一张已禁用的卡，选进去就是一行永远 0% 的读数。
- GPU 占用是所选卡各引擎利用率的**求和**（与任务管理器一致），不是平均值；软件渲染适配器
  （`DXGI_ADAPTER_FLAG_SOFTWARE`）不列出来。
- 磁盘只读**系统盘**（`%SystemDrive%`）：`GetDiskFreeSpaceExW` 取余量、`GetVolumeInformationW`
  取卷标与总量。仪表盘那张「可用空间」卡说的就是这个盘，不做所有卷求和。
- **温度来源**：系统温度走 PDH 的 `\Thermal Zone Information(*)\Temperature`（开尔文），取最热的 zone，
  只接受 0–125°C，文案写「系统 59°」不冒充 CPU 封装温度；GPU 核心温度、实时功耗与风扇转速走用户态
  `nvml.dll`（NVIDIA）与 `atiadlxx.dll`（AMD ADL2），均免内核驱动与管理员权限，读不到则不编造数字。
- **电源模式**：同时支持传统 S3 电源计划（`PowerSetActiveScheme`）与现代待机 S0ix 电源模式滑块（`PowerSetActiveOverlayScheme` / `PowerGetEffectiveOverlayScheme`），在现代 Win11 笔记本上也能顺畅切换省电/平衡/高性能。
- **日志轮转**：启动时若 `logs/seeall.log` 达到 2 MiB，自动轮转为 `logs/seeall.log.old`，避免长期运行无限增长。
- 进程榜：单次 `NtQuerySystemInformation(SystemProcessInformation)` 复用缓冲一次取回全部进程的工作集与累计 CPU 时间（两次采样之间的增量 ÷ 墙钟 ÷ 核数），按程序名合并后取内存前 5（详情页前 24），仅对最终保留行的主 PID 按 PID 缓存调用 `QueryFullProcessImageNameW`；间隔不到 100ms 的两次采样不算 CPU%（否则连点刷新会得到天文数字）。
- 渲染与后台低耗：主程序默认设置 `MYGO_GPU=0`（可由环境变量覆盖）走软件光栅化，避免把 GPU 用户态驱动与几十条驱动线程常驻在托盘进程内，并启用 MyGo 的 2 秒空闲帧缓冲释放；窗口隐藏时跳过 `Invalidate()`、将本机采样降频至 5 秒（跳过进程、磁盘温度 IOCTL、电池功率与非必要 NVML/ADL，开机静默启动不预载 `nvml.dll` / `atiadlxx.dll`，暂停天气定时外网请求），并在隐藏 3 秒后触发一次 `GC + FreeOSMemory + SetProcessWorkingSetSize(-1, -1)` 回收物理页。外设与网络插件均按需退避或零目标停表。
- 电池健康度：`CM_Get_Device_Interface_List` 找到电池设备，`IOCTL_BATTERY_QUERY_INFORMATION`
  读 `DesignedCapacity` 与 `FullChargedCapacity`；拿不到就不写「健康 78%」那个徽标。
- **蓝牙耳机电量与 OPPO/一加/realme `Tlsp` 左右耳读取**（`internal/plugins/bluetooth`）：Windows 经典蓝牙耳机把 `DEVPKEY_Bluetooth_Battery` 挂在 HFP Hands-Free AG 子节点（其自身 `DEVPKEY_Device_IsConnected` 常为 `false`），而把物理连接态 `IsConnected=true` 挂在同 `ContainerId` 的 `BTHENUM\DEV_*` 主节点上。扫描枚举 `BTHENUM` / `BTHHFENUM` / `BTHLE` / `BTHLEDEVICE` 后按 `ContainerId` 关联连接态（过滤已断开耳机的旧缓存电量）、取主节点干净名称并按 HFP/A2DP/HSP Profile UUID 识别蓝牙耳机（`Kind: "headphones"`）。若同容器同时暴露 `Tlsp` UUID（`0000079A-D102-11E1-9B23-00025B00A5A5`），则按需通过纯 Win32 `ws2_32.dll`（`AF_BTH` / `BTHPROTO_RFCOMM`，`port=0` 自动 SDP 解析）发起短连接发送 OPO v1 HELLO + `0x06/0x01` 只读电量查询，解析左耳/右耳/充电盒各自百分比与充电位（`0x80`），读完立即关闭 socket 避免独占通道；面板隐藏时暂停 RFCOMM 轮询，连续失败 3 次自动静默回退 HFP 单值。
- **休眠/唤醒感知**：`internal/powerwatch` 注册 `PowerRegisterSuspendResumeNotification`（同时覆盖 S3 睡眠与现代待机 S0ix），收到唤醒广播后 2 秒防抖分发至各插件 `OnResume()`——重置 CPU/PDH/流量基线丢弃跨休眠尖峰、重建失活 SSH 长连接、唤醒天气与外设扫描。
- **今日累计流量**：基于既有 2 秒/5 秒网速读数积分，单步间隔超 15 秒自动丢弃防休眠虚增，按本地自然日零点自动归零，延迟落盘至 `traffic.json`（每 60 秒或退出时原子写入），网络详情页提供「清零」入口。
- 自带鼠标、蓝牙、手柄、本机、服务器、服务、Docker、本地 AI、自定义九个内置插件：可选/未运行插件通过 `HideWhenOffline` 自动隐身，不占仪表盘空间。
- 天气靠 IP 定位：认的是**出口 IP**，挂着全局代理时会定到代理落地那座城市。这是免 key 方案的
  固有限制；服务不通时左上角回到健康分，不显示一个编出来的温度。

## 验证过的事

- `go run ./cmd/diag -capture` 在本机雷柏接收器上收到 `BB B0 42 B0 04 01 5F` 帧，
  解析出 95% / 1200 DPI / 无线，与老 .NET 版的抓包结果一致。
- 面板在真实窗口里跑起来（`PrintWindow` 截图），深色面板下都正常渲染。