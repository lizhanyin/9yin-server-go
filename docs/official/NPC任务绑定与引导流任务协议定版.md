# NPC 任务绑定与引导流任务协议定版

> 2026-12-12 更新：任务系统统一建模落地（§八–§十二）——条件取值面并成一份
> （`fssoloworld/condview.go`，读法表 `condrule/forms.go`）并按条件号索引做变更刷新；
> 任务生命周期补齐（脚本绑定、提交闸、已接行限制列、放弃、NotShowMenu、重复任务、
> 任务时限，§九·§十）；身份改为按条件激活与领取（§十一）；门派建模（§十二）。
> 带接取文案的 12758 条任务里，此前永远出不来的 4839 条降到 440 条（另有 357 条只等
> 活动开关、2851 条只等门派 / 新门派 / 势力身份）。未提交未部署，待真机验证。
>
> 2026-12-11 更新：任务前置闸落地（§二·前置闸，`fssoloworld/taskgate.go`）——
> 此前只判前置任务，且只管玩家自己点的接取：链式 / 链根自动接取与 NPC 头顶
> 「可接」标记不设闸，真表一万五千多条任务对新号几乎全量放出（带接取文案的
> 12758 条里六千多条可接）。现在前置任务 / 链式前序 / 接取条件（主表
> `AcceptLimit` → `rule/condition.ini`）/ 声望 / 名俊四道闸，对话接取与全部服务端
> 接取入口过同一道闸；新号可接的接取行降到 853 条。已提交 6d3ab8f；未部署，待真机验证。
> 同日审查的两处订正：`Task_Completed` 的 min=0 是「未交」（此前当成已交，
> 互斥的几个变体会互相等对方交）；闸门逐任务跑，目录改由调用方传入（原先
> 每个任务重新解析一次数据根，线上走目录探测）。代价也量了：这 12758 条里
> 4839 条（38%）在本服永远出不来——要门派 / 势力身份的约 1800 条、被本服
> 求不了的条件类型（出身来历、时间窗、NPC 业报、容器、活动函数门）拦住的
> 2947 条、数据自身的关停写法（实力 100–99）106 条，三类有重叠。
>
> 2026-11-26 晚更新：真机「任务栏没有显示任务」查出是缺 m390 [5, 0]——客户端
> 追踪栏窗体只在它之后显示，官服每次进场就绪簇末尾都发，本服此前从不发；
> 新手引导的选择流（初出茅庐 m972 [4]／再战江湖 m972 [5]）按男号「跳过引导」
> 抓包落地（§七）。未提交未部署，待真机验证。
>
> 2026-11-26 更新：真机反馈「接取后目标 NPC 不见了、物品也没有给」——查出接取影像
> （m104）是一场客户端剧情副本，客户端进副本会清场景对象、官服在影像开始 0.6 秒后
> 重发视口 NPC，本服此前只发影像不重发（§六·接取影像）；任务奖励（步骤物品、完成
> 奖励的碎银/物品/声望/历练）落地（§六·任务奖励）。未提交未部署，待真机验证。
>
> 2026-11-25 更新：任务记录同步层落地（§六）——客户端三张任务记录表按官服帧序
> 行级同步（接取/步进/完成/追踪回置/NPC 任务标记），§二/§三的运行时规则随之
> 重写；订正 §3.1「全程无 m327」、§3.3 提交帧序、§4.2 的 0x29 内层头布局。未提交
> 未部署，待真机验证。

> 2026-11-24 更新：任务目录只从服务端任务域 XML（`ini/Quest`）装载。旧版 JSON 快照
> `taskdata/tasks.json`、它在运行时的回退与 `NINEYIN_TASK_SNAPSHOT` 环境变量、以及生成它的
> task 构建器均已移除；§一里涉及快照链的描述是定版当时的记录。


> 对象：NPC 对话框的任务行下发与接取/提交受理（internal/fssoloworld/npctask.go +
> npcinteract.go）、任务数据链审计（npcgen/taskgen）、引导抓包任务协议
> （资料/初始账号登陆-完整引导-女.pcapng）、LZ47 解码链（tools/lz_exact.py）。
> 2026-11-23 定版；同日晚任务域改由客户端 `share/task` 树重生成（§一 订正）。
> 相关：《NPC服务端XML构建链与黑金样板.md》（NpcConfig 构建）、
> 《外服0x29批量预载通道解析.md》（登录簇 0x29/LZ 池种子）、《初始账号外服教程态
> 方言.md》（Task_Completed 位图）、2433 分支《fxnet2-LZ压缩方言全量定案.md》
> （lz_exact 算法权威）。

## 一、数据链审计结论（2026-11-23；任务域晚间重生成后订正）

| 数据 | 状态 | 规模 | 说明 |
|---|---|---|---|
| `ini/Quest/Task/Task.xml` | ✅ 重生成 | 15435 任务（14926 有客户端文案） | 客户端 `share/task/task/task_*.txt` → XML（npcgen；取代 BGserverCJ 2014 快照） |
| `ini/Quest/{StoryTaskList,SubFunction,HuntList,…}` | ✅ 重生成 | 15 域 + 3 根级散表 | 同一客户端任务域树并档：StoryTaskList 8430 行 / SubFunction 28327 行 / InteractiveList 12839 行 / Prize 10194 行（原空壳）等 |
| `ini/Npc/NpcConfig` + `NpcTemplate.xml` | ✅ 齐 | 77093 模板 + 6272 战斗行 | 76 表 + npctemplate*.tab 合并 |
| `ini/scene/*/npc_creator.xml` | ✅ 齐 | 405 场景 268507 实例 | 44653 唯一 ID 中 4223 个绑有 Task.xml 任务 |
| `ini/Text/TaskText.xml` | ✅ 齐 | 239672 键 | stringtask_normal + special 全收集 |
| `ini/Text/NpcTalk.xml` | ✅ 新增 | 52845 键 | string_npctalk/string_taskmenu/stringtalk 三散档（npcgen convertNpcTalk） |
| `taskdata/tasks.json` | 回退源 | 17534 任务 + 3226 绑定 + 2171 NPC | storytasklist/qianjiu_tasknpc.ini 派生（cmd/taskgen）——ini/Quest XML 缺席时才用 |

不可补的源缺口（非转换遗漏）：
- Task.xml 509 任务（3.3%）的 TitleId 在客户端文案表无键（无标题即无行文案），
  装载链不入目录；
- 27 个 NPC 引用（clonenpc_snailphone_task_01、jjc_* 竞技场 NPC 等）不在
  NpcConfig，影响 57 任务（0.4%）；
- m5 标题键 `task_WorldNpc01230`/`task_FuncNpc00107` 同样缺席（官服版本差异，
  键形正确时客户端解析失败仅标题空，窗照开）。

**任务 ID 体系（2026-11-23 晚订正）**：客户端 `share/task/task/task_*.txt`
（275 档入表，15435 任务，ID 40~87227）是任务主表正典——ID 与客户端文案键
（`title_<TID>`/`CompleteMenu_<TID>`…）、官服 0x29 记录帧同一体系：引导链
1340→1347→1341→1342→1343→1344→1345→1346→1648 的接/交 NPC、前后置、剧情组
（1340→story 482 五段）与 §4.2 解码表逐项吻合。此前 Task.xml 取自
BGserverCJ（2014 服务端快照）：4156 任务只覆盖客户端表的 2886 个同号 ID，
引导链等 12549 个任务缺席、1270 个 ID 客户端已无；同号任务中 886 个的接/交
NPC 或前后置已漂移，HuntList 同号 899 行仅 17 行一致。旧稿「两套任务 ID
体系不相交、须用 tasks.json」的结论作废——易误判点：表内 `Title` 列是过期的
设计期备注（与客户端文案七成不一致），拿它对文案会把同号任务误判成异任务；
显示名须按 `TitleId` 解析（npcgen 已回填进 Title）。`storytasklist` 派生的
tasks.json 降为 XML 缺席时的回退源。

## 二、运行时绑定（npctask.go）

数据装载（候选源序）：env `NINEYIN_TASK_SNAPSHOT` 显式快照 > 服务端任务域
XML `<数据根>/ini/Quest`（正典，2026-11-23 起：Task.xml 主表 Title 为 TitleId
解析的客户端显示文本，无文案任务不入目录；SubFunction(story)×StoryTaskList
合成剧情段）> 旧 JSON 快照 `<数据根>/taskdata/tasks.json` >
`<数据根>/../artifacts/local/tasks.json`（仓内 testdata 布局）；进程级缓存，
缺档降级不发任务行（不阻塞对话）。剧情段语义两条链一致——**每行即剧情一段**
（同 StoryID 多行按行序为段序，引导抓包 story_482_1..5 与源表 5 行互证；
JSON 链 taskdata 快照 v2 的 Binding 增剧情段字段且多段行全保留）。源表只在
一组剧情的首段行写 NpcID，续段行沿用组内上一行的 NPC（装载链续填——否则
引导链 1340 只剩第 1 段）。

- `npcTaskLines`：`Catalog.TasksForNPC(ConfigID)`（绑定且已加载文案的任务，
  TID 升序，同任务多剧情行只计一次）→ 行规则按**玩家进度**（2026-11-25，
  进度取 `roleState.TaskTracks`，见 §六）：
  - 已接且当前步是本 NPC 的剧情步 → 500 进行中行（`story_menu_<剧情组 ID>`）；
  - 已接且可提交（各步记满且非 `AutoSubmit`；没有步骤数据的任务接取即可
    提交）→ 200 提交行；
  - 已接的交互步**不出主窗行**：点 NPC 时主窗之后追加步骤确认窗（下）；
  - 未接 → **仅当任务有接取文案键**（主表 `CanAcceptMenu`）且**前置闸放行**
    （下·前置闸）才发 100 接取行——客户端没有该键时发出去只会显示原始键名
    （引导链任务全都没有）；
  - 已交（`roleState.TaskCompleted`）→ 不出行；已在已接表但没有进度行的
    （建号种子的功能门行）→ 不出行；已交分两种（2026-12-12，§十）：不可重复的、
    可重复但这一轮没到 / 当日次数已满的不出行（`npcTaskDone`），一轮到了照常出
    接取行；
  上限 `NINEYIN_NPC_TASK_LIMIT`（缺省 8——客户端菜单每页 4 行翻页；<0 关停）。
- 主表 `NotShowMenu`（2026-12-12，§九）：位 1 不出接取行（支线专用，从别的路径
  接），头顶也就不出可接标记；位 2 不出提交行、不贡献可提交标记。
- 步骤确认窗（`npcTaskStepWindowFrames`，`sendNPCTalkMenu` 在主窗帧之后连发）：
  任务当前步是本 NPC、带对话的交互步时追加第二个对话窗
  `m4 / m5 "<DialogID>" / m6 [500×10⁶+TID, "okmenu_<步骤号>"] / m6 [600000000,
  "ui_form_talk_leave"] / m7`（官服 103.635s：问候窗只有 ui_exit，紧接
  `DialogID_558` 窗）。无对话的交互步（`DialogID` 空，如 1346 的事件步 568）
  不出窗。
- 前置闸（`taskgate.go`，2026-12-11）：任务此刻能不能接，四道闸全满足才放行
  ——`PreTaskLimit` 任一已交（链式目标把链式前序并进来判：`AutoAcceptID` 指向
  它的任务任一已交——续篇多只靠串链、不写前置表）/ `AcceptLimit` 条件号全部
  满足（`internal/condrule`，公式按 `condition_formula.ini` 展开；2026-12-12 起
  经统一取值面求值，读法与数据源见 §八）/ `AcceptReputationLimit`
  声望达标 / `NeedVip` 名俊在期。口径「判得了才算数」：本服求不了的条件
  （帮会 / 婚姻 / 师徒 / 好友这类没有记录镜像的、未建模属性；容器 / buff、时间窗、
  活动开关 2026-12-12 起求得了，§八）按不满足。闸挂在
  统一接取入口 `npcTaskAcceptFrames`——对话接取、链根首谈 / 进场自动接取、
  链式接取、脚本 `nx_accept_task`、触发器 task accept 全部过闸；头顶「可接」
  标记与主窗接取行同一口径（`npcTaskOfferable`）。进门派任务另有一道：已有门派、
  正在做别的进门派任务的不能再接（2026-12-12，§十二）。
  - 已交任务的两种写法（`condrule` Type 8 `Task_Completed`）：min=1 已交、
    min=0 未交。min=0 是互斥 / 一次性的写法，不是已交的同义——接取条件闭包里
    2072 处 min=0 引用有 1805 处反向也是 min=0（「海捕引导」1570~1573 /
    1770~1774、「暑期狂欢」298↔299、八派校本任务 43882~43889 逐一互斥）、
    自引 83 处、没有一处当「前置已交」用；min=1 的 15601 处互指与自引皆 0
    （2026-12-11 审查订正，真表锚点 `TestRecordSemanticsRealData`）。
  - 目录由调用方传进闸门（`npcTaskGate(pl, catalog, task)`），不在闸门里取
    `npcTaskCatalogOf`：它在标记刷新里逐任务跑，线上启动脚本不设
    `NINEYIN_DATA_ROOT`、每次取目录都走目录探测（一串 stat）——原先全量
    5236 个绑定 NPC 算一遍标记 732 ms，改后 16 ms。
- 链根自动接取（`autoAcceptChainStarts` / `npcAcceptSceneGuideRoots`）：无接取
  文案的链上任务（链根＝无前置、不是任何任务的 `AutoAcceptID` 目标；或链式
  目标）前置闸放行才接。两种触发：进场景后延时 5 秒接取「接取 NPC 摆放在当前
  场景」的新手引导链根（官服 1340 在进场约 15 秒后自动接取）+ 首谈即接（车夫
  抓包：1648@Transcity05D 首次点击即进行中行）。27509 是 1648 的链式目标，
  平时随 1648 提交接入（`npcTaskAcceptChain`）；那一刻被闸下的，前置齐了之后
  首次点到绑定 NPC 再接。
- `npcTaskMenuFrames`：m6 任务行，**双文本键**（首键=行文案，次键 title 作
  TextManager 格式化参数）：
  - 接取 `[100×10⁶+TID, "<主表 CanAcceptMenu 键>", "title_<TID>"]`
  - 提交 `[200×10⁶+TID, "CompleteMenu_<TID>", "title_<TID>"]`
  - 进行中 `[500×10⁶+TID, "story_menu_<剧情组 ID>", "title_<TID>"]`
- mark 受理（handleNPCMenuSelect → handleNPCTaskMark）：
  - flag 100 接取：首次=推接取窗（见 §五.1）；同 TID 二次（pendingTask
    状态机）=真接取 → 接取簇（§六）→ 重发菜单；
  - flag 200 提交：任务可提交时**只回提交窗参数**
    `m209 [2, NPC, 201×10⁶+T, T, "complete_T", "submit_T", 0, "", Line]`，客户端
    弹提交窗；flag 201（窗内确认）= 完成簇（§六）；目标未完成的提交被拒；
  - flag 500：任务当前步是本 NPC 的交互步=确认完成该步；是剧情步=剧情窗第 1 段；
  - flag 501..599 剧情续：窗 N 的续行点击发窗 N+1；末窗续行=剧情步记满进度
    （末步且 `AutoSubmit` 即进完成簇，其余置可提交并紧接提交窗参数）；
  - flag 601..699 剧情离：关窗；
  - 300/400/700 留痕。
- 回归锚点：`TestNPCGuideDialogMatchesOfficial` 把 funnpcborn003031 主窗五帧
  （m4/m5/m6 进行中/m6 ui_exit/m7）与官服引导抓包 98.16s 的明文逐字节比对；
  `TestTaskSyncOfficialOrder` 把 1340→1347→1341 的接取簇、剧情窗五段、完成簇、
  步骤确认窗、追踪回置、提交窗逐帧摘要与官服时间线对拍；
  `TestTaskSyncGuideChainToEnd` 模拟客户端从 1340 走到链尾 1346。

## 三、引导抓包任务协议（女号完整引导流，8032 world 连接）

抓包拆解：`tools/pcapsplit <pcapng> 8032` → EE 去转义 + XOR 0xFA6D3BCC 解帧
（c2s 3809 / s2c 13272 帧，任务相关事件 461 条）。工具与产物留存
`tmp/guide_f/`（parse_tasks.py / timeline.py / taskline.py）。

### 3.1 总体形态

- 引导任务**全部由服务端自动接取**：全程无 100 接取域 mark、无 task_msg 字符串
  路由——接取窗/提交窗均由客户端从任务记录**本地渲染**，服务端只做记录帧状态
  同步（§六）。客户端每接一环上报一次追踪列表 `m327 [6,"0,<TID>"]`（lua 拼串
  里混进的 0 占位忽略；2026-11-25 订正：旧稿「全程无 m327」有误）。
- 任务链（官服时间线，2026-11-25 订正）：
  **1340→1347→1341→1342→1343→1344→1348→1349→1597→1345→1346**，引导结束
  （1346 无后继）；进城（场景 17）时进场自动接取 1648（车夫链根）与 34096。
- 双窗模式（交互步）：NPC 问候窗（m5 `task_<ConfigID>`，仅离开行）+ 紧接
  **步骤确认窗**（m5 `DialogID_<步骤号>`，行=`[500×10⁶+TID, okmenu_<步骤号>]`
  + `ui_form_talk_leave`），玩家点一次推进一步。剧情步走主窗的 500 行进
  `story_<组 ID>_<段>` 窗（§3.2）。

### 3.2 菜单任务行域表（m6 funcid = flag×10⁶+TID，form_talk_data.lua g_menu_id）

| flag | 语义 | 行文本键（按序） |
|---|---|---|
| 100 | 接取（多样本抓包实证 `[100081264, "CanAcceptMenu_81264", "title_81264"]`、`[100000616, …]`；只对有 CanAcceptMenu 文案的任务发） | `CanAcceptMenu_<TID>` + `title_<TID>` |
| 200 | 可提交（任务目标完成后出现） | `CompleteMenu_<TID>` + `title_<TID>` |
| 201 | 提交+奖励单选（lua `funcid+singleselect*base`，恒随 200） | — |
| 500 | 进行中（已接任务行）／步骤确认窗的确认行 | 主窗 `story_menu_<组 ID>` + `title_<TID>`；确认窗 `okmenu_<步骤号>` |
| 50N/60N | 剧情窗 N 的续/离行（N=1..99）——**窗 N 的续行点击发窗 N+1，末窗续行=剧情步完成** | `storymenu_<组 ID>_N` / `9607` |
| 600 | 离开 | `ui_exit` / `ui_form_talk_leave` |

（2026-11-25 订正：旧实现把续行 50N 点击当成「发窗 N」，点一次重发同一窗、
剧情永远走不完——这是「对话正常但接不了任务」的直接病因之一。）

npc.pcapng（主城，玩家无任务在身）佐证：任务域行一条不发，全是服务行
（805 商店/807 仓库/898 通用/600 离开）——**服务端只按玩家实际任务状态发任务行**。

### 3.3 提交流帧序（TID=1347 实证，2026-11-25 按净时间线订正）

```
S2C  m4 / m5 "task_funnpcborn003035" / m6 [200001347, "CompleteMenu_1347", "title_1347"]
     / m6 [600000000, "ui_exit"] / m7          ← 可提交主窗（146.728s）
C2S  op07 mark=200001347                        ← 点"完成任务"行
S2C  m209 [2, NPC, 201001347, 1347, "complete_1347", "submit_1347", 0, "", 9]
                                                ← 提交窗参数，客户端弹窗（147.593s）
C2S  op07 mark=201001347                        ← 提交窗内确认（148.054s）
S2C  完成簇（§六）：奖励提示 → 完成位图 → 删目标行/已接行 → m209 [8,1347] →
     m1 "9631" → 1341 接取簇 → m24 "task_complete" → m18 [NPC,""] → m8
```

剧情对话流（TID=1340）：主窗 500 行 → 点后 5 段剧情窗（story_482_1..5，每窗
50N 续行 + 60N "9607" 离行）→ 末窗续行（505）点击=剧情步记满，末步自动提交
进完成簇（m8 单发关窗）。

### 3.4 文本键数据归属

| 键型 | 归属（全覆盖验证 2026-11-23） |
|---|---|
| title_/CompleteMenu_/CanAcceptMenu_/story_menu_/storymenu_/story_/DialogID_/okmenu_ | TaskText.xml（stringtask_normal+special） |
| task_<ConfigID>（NPC 问候标题） | NpcTalk.xml（string_npctalk，23356 键） |
| ui_form_talk_leave 等 ui_* | 客户端本地 interface.idres（服务端发键即可） |

### 3.5 多样本对话窗（npc-点击对话.pcapng，7072，81 窗）

拆解工具：`tools/pcapsplit <pcapng> 7072` → `tools/pcapevents … dumpall` →
`tmp/cf/dialogs.py`（以 S2C m4 为界切窗，输出 m5 标题 + m6 行清单）→
`tmp/cf/join.py`（联客户端 npcconfig 模板列）。

**「赠送物品 / 侠恶查询」通用行（898000024 / 898000023+1000）不是每窗必带**——
只在模板 `Character`（善恶参数）有值且 `KarmaLevel`（地位评分）≥1 的 NPC 上
出现（世界 NPC、钱庄、部分商铺）；引导 NPC、车夫驿站、生活职业、多数商店
都没有。两行可独立出现（WorldNpc01081 只有侠恶查询，唯一单行样本，未找到
区分列，现两行同发）。捕快类 NpcType 235/236 虽有业报值但走专属行
（`1000 ui_apply_police` / `2000 ui_query_arrest`）。例外样本：FuncNpc00644
（114，业报 1/2）在车夫抓包（8031，另一角色）里未发两行——疑为角色侧条件
（新号/侠恶系统未开），未建模。实现＝`npcKarmaDialog`（npcgen 已把两列折进
NpcConfig；客户端自己按本地 npcconfig 的 Character 列做关系界面，不读服务端
下发的这两个字段值）。

| NPC | NpcType | Character | KarmaLevel | 官服行 |
|---|---|---|---|---|
| WorldNpc01230 常鞅 / 01231 / 01240 | 96 | 1 | 3 | 898×2 + 离开 |
| WorldNpc01108 | 96 | 1 | 1 | 898×2 + 离开（KarmaLevel=1 即有） |
| WorldNpc01635 | 96 | 4 | 5 | 接取行 100081264 + 898×2 + 离开 |
| FuncNpc00107 钱百魁 | 67 | 1 | 3 | 807 仓库×2 + 898×2 + 离开 |
| FuncNpc00102 / 00101 / 00111 | 63/62/114 | 1 | 3/3/2 | 805 商店 + 898×2 + 离开 |
| WorldNpc01081 易吉 | 96 | 1 | 3 | 仅 898000023 + 离开 |
| WorldNpc01244 / 01245 | 235/236 | 1 | 6 | 1000/2000 捕快专属行 |
| Transcity05D 车夫 | 69 | - | 0 | 900 骑乘 + 805 + 进行中行 + 830 传送×2 + 离开 |
| JobSuZ002 | 123 | - | - | 806 生活×5 + 897 + 899 + 805 + 离开 |
| yqd_npc_001 / hd_dw_001 / JinybNpc001 | 61/95/60 | - | -/0 | 805 / 805 / 2300 + 离开 |

其它行形态（待接，现仅记录）：服务行文本键多为 `ui_buy<ConfigID>`（NPC 专属
键）而非通用 `ui_shop`；驿站 `830100000 ui_trans_scene 0` + `830000000
ui_trans_city 0`；闲聊 `890000895 ui_gossip_talk`；二级窗（点服务行后）
`m4 + m6 [2, "ui_return"] + m7`，YD_017 的层级菜单用 `841…` 域并以父级
funcid 作返回行；m5 标题在有 `NpcTalkRule` 的 NPC 上可为 `talk_<规则>_<n>_<m>`；
交互步骤窗＝「问候窗（仅 ui_exit）+ `DialogID_<步骤ID>` 窗（`[500×10⁶+TID,
okmenu_<步骤ID>]` + `ui_form_talk_leave`）」双窗连发，玩家点一次推进一步。

## 四、0x29 记录帧解码（LZ47）

### 4.1 解码器

**2433 分支 `tools/lz_exact.py` 为终版**（fxgame.DMP 运行时抠取 fxnet2_rebuilt.dll
逐指令反汇编定案，2026-11-15；取代旧 lzdec.py——后者三处语义偏差仅 81% 通过率）。
已落地本分支 tools/ 同路径。要点：

- mode 0x47=LZ+9B 头（`[op][0x47][帧总长 u32][outlen u32][位流]`）；
- flags u32 LSB 先消费，`==1` 重填；**bit0=1 是 match 回引**（peek u32：
  idx=(v>>4)&0xfff 12 位池索引，nib=v&0xf 长度——≠0 时 len=nib+2 消费 2B，
  =0 时 len=byte[+2] 消费 3B）；
- literal：n=flags&0xf 查 T=[4,0,1,0,2,0,1,0,3,0,1,0,2,0,1,0]，**先写 peek 的
  u32 共 4 字节**（溢出字节参与后续 hash 注册）；
- 全局池 4096 槽（.data+0x32F0），hash=((u32@pos>>12)^u32@pos)&0xfff；
  **官服 S2C 编码器跨帧复用池** → 必须会话模式（`Session().decode`）按线序
  喂全部 0x27-0x30 族帧；
- 尾段（write≥outlen-0xb）逐字节 1 bit，重填=跳过 u32、flags=0x80000000。

本仓发送端 `entergen.WrapAs47Literal` 的全字面量编码是官方解码器接受的
安全子集（4bit 型 0010/0100/1000/0000 ↔ T[2]/T[4]/T[8]/T[0]，bit0 恒 0）。

### 4.2 官方 0x29 任务记录帧明文布局（本抓包定版）

```
[0x00][obj u32][own u32][recIdx u32][rows u16] + 行体（逐行拼接，无长度前缀）
```

（2026-11-25 订正：旧稿记作 `[0x00][recIdx u16][obj u32][own u32][row u16]
[rows u16]`——那是把 obj 的低 16 位 0x00f3 误读成了「recIdx=243」。净时间线
解码：`#1538 op=29 rec=29 rows=1 id=1340`，每环接取各一张单行批；与
entergen.recordBatch0x29 的 29B 头方言不同——两者客户端均可解，2433 实证。
`tmp/cf/lz29.py` 按 `<BIIIH` 解全部 0x27..0x30 族 LZ 批。）

行体 Task_Accepted 28 列（客户端记录表列型，`internal/entergen/taskrecords.go`
逐列编码并与官服行体逐字节对拍）：

```
id i32 | line i32 | "Server" | submit_scene i32 | submit_npc 串 | title 串 |
status i32 | track i32 | step i32 | time i64 | plot i32 | can_giveup byte |
target 串 | context 串 | accept_npc 串 | accept_scene i32 | submit_npc_ex 串 |
prize_base 串 | prize_ex 串 | prize_over 串 | accept_limit 串 | submit_limit 串 |
repute_limit 串 | vip byte | sceneid i32 | prize_cond 串 | 0 i64
```

官服行里 status/track/step/time 是玩家进度（接取时 0/1/0/Unix 秒，随后 0x13
写 step=1）；prize_base 形如 `"1000,0,repute_jianghu,10,…,5,5000,0,0"`。

引导链解码结果（41/41 帧 fail=0，含丢包重同步点之后）：

| TID | NPC | 接取时刻 | 奖励 |
|---|---|---|---|
| 1340 | funnpcborn003031 | 00:51:58 | 1000 钱 + 声望 10 |
| 1347 | funnpcborn003035 | 00:53:07 | 1000 钱 + 声望 20 |
| 1341 | funnpcborn003036 | 00:53:53 | 5000 钱 + 声望 80 |
| 1342 | funnpcborn003032 | 00:55:13 | 2000 钱 + 声望 40 |
| 1343 | funnpcborn003033 | 00:56:34 | 5000 钱 + 声望 250 |
| 1344 | funnpcborn003033 | 00:58:06 | 3000 钱 + 轻功书 book_qinggong_7_fc |
| 1345 | funnpcborn003037 | 01:01:57 | 10000 钱 + additem_0020×2 |
| 1346 | funnpcborn003034 | 01:02:18 | 20000 钱 + additem_0011 + 宝箱 |
| 1648 | Transcity05D | 01:06:19 | 声望 20 + 坐骑 mount_2_001yd |

（注：早期启发式字节扫描曾把 #2425 误读为 1342，LZ 精确解码实为 1341——
启发式结论须以 lz_exact 解码为准。）

## 五、遗留处置（2026-11-23 第二轮，全部落定）

1. **接取行（100 域）官方形态**：2026-11-24 多样本抓包（§3.5）实证菜单行
   `[100×10⁶+TID, "CanAcceptMenu_<TID>", "title_<TID>"]`，且**只对有
   CanAcceptMenu 文案的任务发**（81264/616 两个样本；点击后的接取窗帧序
   仍未采到——样本里玩家直接点了离开）。接取窗本身仍按客户端 lua 链路
   推断实现并标注待真机验证：
   首次 100=服务端推接取窗（`KeyedMessageFrame("task_msg", 1, npc, funcid,
   task_id, "context_<TID>", "task_menu_accept_<TID>", prize×3 空串, 0,0,0,
   "", title 富文本, 0, 0)`——show_accept_form 15 参族）；窗内「接受任务」
   行同 funcid 二次到达（菜单簿记 pendingTask 状态机）=真接取。entergen 新增
   `KeyedMessageFrame`（0x1E 字符串路由）。
2. **500 进行中行 + 进度系统**：2026-11-25 由任务记录同步层取代——进度是
   持久化的 `roleState.TaskTracks`（追踪标志/当前步序/各步已记次数），菜单
   行、步骤确认窗、NPC 任务标记全由它推导（§六）；旧的连接期
   `Player.taskStoryDone` 布尔态已删。
3. **剧情对话窗**：已实现（抓包帧族逐字节复刻）——500 mark 发段 1 窗
   （m4/m5 "story_<组 ID>_N"/m6 [50N×10⁶+TID, "storymenu_<组 ID>_N"]/m6
   [60N×10⁶+TID, LeaveTextID‖"9607"]/m7）；50N 发段 N+1（2026-11-25 订正：
   旧实现差一位、点了重发同一窗）；末窗续行=剧情步记满进度（末步自动提交
   进完成簇，否则置可提交并紧接提交窗参数）；60N 中断=关窗（未实证，按离开
   语义）。
4. **接取窗参数族**：已实现（见 1）；奖励三槽无数据发空串（prize 数据源
   在官方 0x29 帧体/BGserverCJ Award.xml，未接）。
5. **15B 头对齐：不做**——recordBatch0x29 现行 29B 头方言客户端实证可解
   （四连崩根因是池回引非头布局），对齐需动 Task_Accepted 全通道（登录
   挂载行推/m327 sub6/批量重放）+ golden 测试，收益（字节级对拍）小于风险。

**新遗留**：接取窗/剧情窗/步骤确认窗真机验证（需 fork 客户端联调）；奖励里
未建模的部分不发也不提示（官银 CapitalType2 等其余奖励串字段、1345/1346 完成
时的真气/经脉/内功类奖励簇）；杀怪/特殊/事件交互步只能占位推进（§六）；接取行
前置门（PreTaskLimit——已交历史不可追溯，现未校验）；新号初始物品未做（官服
新号首次登录的就绪段里下发 35 条物品行：轻功书 zs_normal_00~14、16 共 16 本、
CS_jh_cqgf01/04/06/04_sky 4 本、taolu_zhenfa_wzyx/cfxz、CS_light_rad_81、布衣
三件、box_wnhd_dllb01/box_card_310/box_guj_20200808_001/box_20220401_mpwjb_fc_001
4 个盒子——书与武学类在我方物品目录里缺席，只有 4 个盒子能走现有入包链；本服
新号背包为空）。
已落定（2026-11-24）：链推进（AutoAcceptID——提交后自动接取下一环）、链根
自动接取、AutoSubmit 目标达成即交、通用行按业报门控。已落定（2026-11-25）：
任务记录行级同步、DialogID 双窗交互步骤流、200→提交窗→201 结算、追踪列表
回置、NPC 任务标记（§六）。已落定（2026-11-26）：接取影像的视口重发与结束
收尾、任务奖励发放（§六）。已落定（2026-12-11）：任务前置闸（§二·前置闸——
前置任务 / 链式前序 / 接取条件 / 声望 / 名俊，全部接取入口过闸）。引导链 NPC（funnpcborn00303x）摆放在
born_single_01（场景 300）与 adv056，不在出生场景 born03（烟雨庄）。
真机悬案：`story_menu_482` 在用户客户端显示为原始键名——我方该组 m4/m5/
m6/m7 与官服抓包逐字节一致、文案键也在客户端语言包里（stringtask_special_
yd_01.idres），非服务端帧差异；待确认官服上同一行是否同样显示键名。

## 六、任务记录同步协议（2026-11-25 定版，internal/fssoloworld/taskrecord.go）

净时间线解码器 `tmp/cf/tasksync.py`（按 TCP seq 增量重组 + 帧内 `EE 00` 转义
还原 + XOR；早期按抓包序拼接的解码会因子段乱序到达把帧序打乱——曾误读出
「提交确认先于完成簇发下一环通知」「34 字节掩码 op07」两个假象，均已订正）。
玩家进度三态：`roleState.TaskAccepted`（已接序＝客户端已接表行号）、
`roleState.TaskTracks`（每个流程接取任务的追踪标志/步序/各步已记次数）、
`roleState.TaskCompleted`（完成位图来源）。建号种子的功能门行
（`SeedTaskIDs`：1069~1073、1344、1555~1562、1140~1147、51002）在已接表里
但没有进度行——不是玩家接的任务，不出行不推目标行；链推进遇到它们按
「已接表已有该行」处理（1344：目标行照发，已接行逐格写追踪/接取时刻/步序），
已交的（1346）照常重新接取。

客户端行布局（服务端按同一规则推算行号；重登簇 `entergen.taskRecordRows`
同源，测试 `assertRecordLayout` 对拍）：

- `Task_Accepted`：行号＝已接序下标；
- `Task_Record`：每个有进度行的已接任务占「步骤数」行，按已接序拼接。

事件簇（帧序即下发序；奖励与 NPC 标记见下）：

```
接取 T      （限时任务先加时限行 0x11 TaskTimeLimitRec，§十）
         → 0x11 Record row=start+i × n（零进度行）
         → 0x11 Accepted row=a（已接表已有该行则改逐格写 track=1、time）
         → 0x13 step=1 →（首步杀怪）0x13 Record 首行 flags=1
         → NPC 标记 → m209 [9,T] → m24 [玩家,40,"task_accept"] → m1 [1,"9628","title_T"]
         →（限时任务）簇尾 m143 [服务器时间]：开倒计时窗（§十）
            （官服的已接行走 LZ 0x29 单行批，小行明文 0x11——等价，本服恒明文）
            （官服同时置 CantMove/CantBeAttack=1 冻结玩家；T 有 AcceptMovie 约
              半秒后 m8 + m104 [0/0, 影像号, 4]——见「接取影像」）
客户端     m327 [6,"0,T"] → 列表内的已接行连写 0x13 track=0、track=1
一步完成    （记满且有步骤奖励）入包帧 → m1 [1,"9645","<物品>",<数量>]
         → 0x13 curnum →（非末步）0x13 step=k+1 ／（末步且非自动提交）0x13 status=2
         → 0x13 flags=32+h → 0x13 flags=48+h →（下一步杀怪）0x13 下一行 flags=1
         → NPC 标记 → m24 "task_ok" → m18 [NPC,""] →（末步非自动提交）m209 提交窗参数 → m8
            h＝杀怪步带位 1（写 33/49）；杀怪步不关对话（无 m8）
            末步且自动提交：不发 step/status/flags 写与 task_ok，curnum 后直接进完成簇
完成 T      奖励（见「任务奖励」）→（限时任务先删时限行 0x12 TaskTimeLimitRec，§十）
         → 完成位图（客户端没有的位图行先 0x11 加零值
            行，再 0x13 写格；行＝T/32、位＝T%32）→ 0x12 Record row=start × n
         → 0x12 Accepted row=a
         → m209 [8,T] → m1 [1,"9631","title_T"] → NPC 标记
         → 后继任务接取簇（AutoAcceptID）→ m24 [玩家,40,"task_complete"]
         → 对话中：剧情窗/交互确认窗 m8，提交窗确认 m18 → m8；杀怪无
```

放弃 T（C2S 327 子命令 0，2026-12-12，§九）：（限时任务）0x12 TaskTimeLimitRec
         → 0x12 Record row=start × n → 0x12 Accepted row=a
         → NPC 标记 → on_task_giveup；完成位不动
限时到期  同上三种删行帧 → m1 [2,"ui_renwushibai"]（§十；官服抓包无样本，推定）

NPC 任务标记 `m209 [15, obj, state]`（引擎侧消费，NPC 头顶任务图标；位义按
官服引导抓包各簇取值归纳）：1＝当前步在此 NPC、2＝可提交／任务待回此 NPC
（当前步在别处，与 1 同现＝3）、4＝此 NPC 有可接取的任务（2026-12-11 起只认
前置闸放行的，§二·前置闸；2026-12-12 起已交且不能再接的不算，§十）、8＝当前步是此 NPC
的剧情步（与 1 同现＝9）。只发与上次不同的 NPC（首推同官服：视口内每个 NPC
各一帧）；采集对象的标记 100 未接。

占位推进：服务端没有 NPC 战斗/伤害、打坐/经脉、场景事件这些通路，杀怪步
（1341/1343/1346/1349）、特殊步（1342 的打坐 2061、1348 的经脉 2091）、无对话
的事件交互步（1346 的 568）无从达成——`NINEYIN_TASK_STUB=guide`（缺省，只
占位新手引导链任务）｜`all`｜`off`：特殊步到步即过，其余每 1.5 秒记一次进度
（帧序同官服击杀）。

进场：`normalizeTaskTracks` 给旧流程只记了任务号的已接任务补进度行（旧流程
没有目标行/追踪标志，任务行也不出）；`npcTaskEnterScene`（NPC 物化后）补发
标记并延时 5 秒接取本场景的引导链根。引导链根自动接取只认 `IsGuide`
（SearchID `s980301`）且接取 NPC 摆放在当前场景的任务——全表链根 7543 个
（场景 17 就有 415 个），不能全接；2026-12-11 起接取入口带前置闸（AcceptLimit
等，§二·前置闸），链根接取同样过闸。

### 接取影像（2026-11-26，internal/fssoloworld/taskmovie.go）

主表 `AcceptMovie` → 接取约半秒后 `m8` + `m104 [0/0, 影像号, 4]`（1340→473、
1341→474）。这不是一小段动画，而是一场**剧情副本**：客户端
`ini/movie/movie_clone003_<号>.ini` → `scenario=clone003\<脚本>.ini`（473
「开场」把玩家变成 NPC 演员放在副本地点、敌人按脚本表演、`esc_key=0` 禁跳过、
`restore_pos=1` 结束传回；官服实录 473 约 27 秒、474 约 5 秒）。客户端进副本
会清掉场景对象——官服在影像开始约 0.6 秒后把视口内 NPC 的物化帧整批重发
（33.486 m104 → 34.095 六帧 0x28，与进场首推同一组、隔 1 秒再补第 7 个），玩家
回到原位时 NPC 还在。本服此前只发影像不重发 → 副本结束 NPC 全没了（2026-11-26
真机「接取任务后目标 NPC 不见了」）。

```
官服  T+0.0   接取簇，同时 0x10 CantMove=1、0x10 CantBeAttack=1（#2439/#2440）
      T+0.5   m8 → m104 [0/0, 影像号, 4]（#1559/#1560）→ FinishFreshmanRecStr
      T+1.1   m98 145 → 视口 NPC 0x28 重发
      副本中   客户端照常每 6 秒上报站立态位移（坐标即出生点），约 +1.9 秒发
               m440、m431 [obj 0/0]
      结束     C2S m806 [影像号] → 0x10 CantBeAttack=0 → 0x10 CantMove=0 → m107
               （#1789..#1791）→ 客户端报 m950 [0,"<新手引导步>"] → 0x10 HelpStepID
本服  不冻结（客户端不上报结束也不会卡住）；副本期间位移不收编（等价官服冻结时的
      服务端口径），行走态位移（state 7）视作玩家已离开副本、立即收尾并照常收编；
      影像在途态 3 分钟超时兜底；自动步（占位推进）在影像期间顺延、结束后接着走
      （官服 1341 的怪是 474 影像结束后才刷的）。影像只在进场自动接取与完成簇内的
      链式接取后播，对话中接取不播（半秒后的 m8 会把刚开的对话窗关掉）。
开关  NINEYIN_TASK_MOVIE=off 不发影像（彻底不进副本）；
      NINEYIN_TASK_MOVIE_REPUSH_MS 重发延迟（缺省 600；0＝不重发）。
未做  官服接取时的 m24 [玩家,56]、0x31 对象列表、FinishFreshmanRecStr 与 HelpStepID
      （新手引导 UI 步骤链 m950）、副本后 scripted 刷怪（1341 的村民/怪物）。
```

### 任务奖励（2026-11-26，internal/fssoloworld/taskreward.go）

取数面 `internal/taskdata/prize.go`，帧编码 `internal/entergen/taskrewards.go`
（原字节对拍官服引导抓包）。只发已到账的奖励：物品目录里没有的物品、背包放不下
的那一件不发也不提示；奖励串里未建模的字段（官银 CapitalType2 等）不发。

```
步骤奖励  交互步记满时、目标行 curnum 写入之前（InteractiveList GetItems/LostItems）
          入包帧（0x19 预清 + 0x18 行，叠堆/新行走 npcshop 的入包链）
          → m1 [1,1,"9645","<物品>",<数量>] 逐件 → m1 [1,1,"9697","<物品>",<数量>]（扣除）
             （#2089..#2092：1347 步骤 558 给武学书；#6196..#6200：1344 步骤 566 给内功书扣暮蓼）
完成奖励  完成簇开头、完成位图之前（Prize 域奖励串 prize_base）
          物品：入包帧 → m1 9645 逐件 → m1 [1,8,"10012,<物品>,<数量>|…"]（整单一张）
          碎银：0x10 CapitalType1=新余额 → m1 [1,1,"1303",<数量>]（「您获得碎银 N」）
          声望：Repute_Record 行（名称、数值、标志 1；新声望 0x11 加行，已有 0x13 写列 1）
                → m1 [1,1,"9693","<声望名>",<数量>]
          历练：0x10 LiveGroove_<奖励串 LiveGroove 下标>=新余额
                → m1 [1,1,"8055",<LiveGrooveCount/1000>]（「您获得历练 N 点」）
             （#1931..#1939：1340＝碎银 1000+江湖声望 10+LiveGroove_5 +5000；
               #6827..#6852：1344＝book_qinggong_7_fc+碎银 3000+LiveGroove_1）
状态      roleState.Money（原有）、LiveGrooves（下标 1..5）、Reputes——随 0x04 存档；
          重登簇下发 LiveGroove_1..5（原写死 0）与 Repute_Record 行
引导链各环  1340 碎银1000/声望10/历练5点；1347 1000/20/10；1341 5000/80/5；
          1342 2000/40/5；1343 5000/250/5（历练记 LiveGroove_2）；1344 物品
          book_qinggong_7_fc+3000/–/5（LiveGroove_1）；1345 物品 additem_0020×2+10000/–/7；
          1346 物品 additem_0011+box_cdjh_001+20000/–/10。步骤物品：1347 的 558/559/560
          给 tbook_CS_jh_cqgf03/02/05，1342 的 562/570/139 给 book_zs_default_01/
          book_hw_normal/hw_fb_rw_01003×60，1344 的 564/566 给 book_qinggong_4/
          ng_tbook_jh_001。
```

验证：`go test ./internal/... ./cmd/...` 66 包通过（2026-11-26）。未做：真机
验证；官服脚本事件（`m1 [2,"Borninfo_<T>_11"]` 黄字广播、村民逃跑等场景编排）；
采集对象点击；打坐/经脉等特殊步的真实条件；官银及真气/经脉/内功类奖励
（1345/1346 完成簇里的 m1 8065/8095、m24 zhenqi 族）；新号初始物品。

## 七、引导选择流与任务追踪栏刷新（2026-11-26 定版，fssoloworld/guide.go）

抓包：女号「初始账号登陆-完整引导-女.pcapng」（8032，点**初出茅庐**）、男号
「初始账号登陆-跳过引导-男.pcapng」（服务端口 7114、客户端口 56929，点**再战
江湖**）。两号都是新号首次登录，进的同一个新手副本 born_single_01。

### 任务追踪栏不显示（真机「任务栏没有显示任务」）

客户端 `stage_main.lua` 预载 `form_task_trace` 后把它置 `Visible=false`；让它
显示的只有 m390（`custom_refresh_track_info` → `form_task_trace.on_ready`：
`form:Show()` → 按已接表的追踪标志重建追踪列表 → 上报 m327 [6,"…"]），或玩家
手动开关。官服**每次进场的就绪簇末尾都发** m390 [5, 0]（女 #1508 首次进场、
#13179 切图重入；男 #1604、#2258）；本服此前从不发——任务行、标记、通知帧都
对，窗体没建出来。现在 `readyTail` 在首次进场（`clientReady`）与切图重入
（`reentryReady`）的就绪簇末尾、任务记录行之后下发。

2026-11-27 订正：引擎 handler 表里 m390 是原生处理，lua 的 `custom_refresh_track_info`
是 m52 [1, 服务器时间]——上面把两者当成了一个。m390 的语义没解出来；表见
`docs/verified/s2c-custommsg-handler-table-*.tsv`。

### 选择窗

客户端引擎窗体 `form_single_blackback`（黑幕，两个按钮）→ `custom_send_single_step`
→ **C2S m972 [4]**（初出茅庐，文案 `ui_xsyd_ccml_001`「选择“初出茅庐”进入单机引导
剧情」）/ **[5]**（再战江湖，`ui_xsyd_zzjh_001`「选择“再战江湖”进入江湖世界，将
跳过初始引导剧情」）。Lua 数值到线是 double。点选之前是引导阶段通知与输入锁。

**选择窗的触发帧是 m427**（2026-11-27 订正，真机已验证）：官服在客户端 op09 之后的
就绪簇发 `m346 [2, 0]` → `m427 []` → `CanntOperator=1`，五个弹窗会话逐字节相同，已定档的
角色没有这一块；客户端引擎按消息号调 lua `on_query_fresh_man`，对 `form_single_blackback`
做 `ShowModal`。`FinishFreshmanRecStr`（idx225）不是弹窗条件，只是新手进度条的数据源。
下表帧号沿用旧工具的编号；触发帧与证据见
`docs/verified/新手引导选择窗触发帧m427.md`：

| 帧 | 女号（引导线） | 男号（跳过线） |
|---|---|---|
| 0x10 BornServerGameStep | #183 =45 | #293 =55 |
| m414 ["gamestep", 主步, 5] | #437 =4/5 | #547 =5/5 |
| 0x10 HelpStepID | #466 "chengdu_00" | #576 "jimingyi_00" |
| 0x10 CanntOperator=1（就绪簇内） | #881 | #987 |
| C2S m972 | #53 [4] @31.924s | #94 [5] @70.388s |

出生阶段与 m414 主步在建号时就已按选择定下（45＝主步 4 子步 5）；HelpStepID
是目的地的新手帮助链（女号→成都、男号→鸡鸣驿，`freshmanhelp.ini` 节名）。

### 初出茅庐 m972 [4]（女号）

```
C2S m972 [4] → 0x10 CanntOperator=0（#1532，+41ms）
            → 约 1 秒后引导链根 1340 接取簇（#1537..#1552，§六）
            → 接取影像 m104 [0/0, 473, 4]（taskmovie.go）
C2S m950 [0,"chengdu_02"]（影像结束后）→ 0x10 HelpStepID="chengdu_02"（#1792）
```

### 再战江湖 m972 [5]（男号跳过簇，#1612..#1948）

```
后续任务接取：Task_Record 行 + 已接行（1647「初入江湖」车夫剧情 @Transbron01A、
              28111「近乡情怯」鸡鸣驿事件）→ 0x13 step=1 → NPC 标记 →
              m209 [9,T] → m24 task_accept → m1 "9628"
0x10 RelivePositon="4,693.908,24.694,404.35,3.611,ui_pos_ReliveCJ100101"（#1631，鸡鸣驿）
完成位图（零值行先补，再逐格写）：
  行 41：1339→0x08000000、1340→0x18000000、1341→0x38000000、1342→0x78000000、
         1343→0xF8000000
  行 42：1344→1、1345→3、1346→7 → m543 → 1347→15、1348→31、1349→63
  行 49：1597→0x20000000
奖励：0x11 GiveItemRec {item_skipsp_001,1} → 入包 → m1 [1,"9645","item_skipsp_001",1]
      历练 ×5 档：m1 [1,"8055",N] → m24 [玩家,1,N] → m24 [玩家,40,"huodelilian"]
                  → 0x10 LiveGroove_k=余额（N＝5/5/10/15/32，余额 5000/5000/10000/
                  /15000/33000——第 5 档含新号基线 1000）
      江湖声望 700：0x11 Repute_Record {repute_jianghu,700,标志 2} → m98 [177]
                  → m1 [1,"9693","repute_jianghu",700]
      → m142 life_freshmanhelp_caiji/zhizao/wenhua/shijing → m98 [712]
      内功 ng_jh_001（对象帧 + m141 + m1 "9491"）、14 条经脉（m141 + m1 "8303"）
入江湖：0x10 PowerLevel=1 → YinLevel=1 → CanntOperator=0 → GroupID=-1
切出副本：m711 sns 事件 → 0x0C → HomePointList {HomePointborn01A,…} → 0x0B born01
          （落点 728.968,23.952,354.622，朝向 2.828）
```

跳过后承接的任务因落地面异：男号进鸡鸣驿是 1647 + 28111；女号走完引导进成都
（场景 17）是 1648 + 34096。本服按玩家出生地换发这两张，见 §十五。

### 本服实现与差异

- **状态**：`roleState.GameStep`（0 未定／4／5）、`HelpStepID`、`RelivePositon`
  随 0x04 存档；档案帧 0x28 取存档的帮助步骤与复活点（未入链仍是外服常量）。
- **待选态**只认「身在新手副本 + 阶段未定 + 引导链未开始」的角色：锁输入、
  不排链根的延时自动接取；其余角色行为不变。黑幕窗由服务端就绪簇的 m427 请求
  弹出（2026-11-27 订正：`readyTail` 在锁输入前发 m346 → m427），点选后收到 0x0A
  信封 `[972, 步骤]`——2026-11-28 订正：超时兜底（`NINEYIN_GUIDE_CHOICE_TIMEOUT` 秒，
  缺省 20、0＝一直等、按性别焦点线自动选）已整个去掉，服务端一直等点选，与官服一致。
- **m972 [5]** 只在待选态受理（引导链已在进行则拒绝），办过再点零帧。
- **新号默认出生在新手副本 born_single_01**（`rolestate.DefaultBirthScene`，
  2026-11-26 晚改，此前是烟雨庄 born03）：落点 `rolestate.GuideSceneLanding`
  （197.626, 4.746, -108.829, -2.746，与 GM「新手引导」传送预设同一个值）；
  五维/资源属性行回落烟雨庄（副本不在官方建角表里）；建角态角色列表的所在
  场景显示「暮色之村」。`gm scene <who> 新手引导` 仍可进副本（重入即待选）；
  `gm guide <who> start|skip` 不等黑幕窗直接走对应分支，`end` 把收尾链当场往下推
（§十五）。
- **建号种子**：本服把 1344 种在已接表、1346 种在完成位图（官服两号没有）——
  跳过簇里 1344 那一次写的值是 5（带 1346 的位）而非官服的 1，1346 不重写；
  后续任务落在种子行之后（官服第 0、1 行）。
- **历练基线**：官服新号登录即有 LiveGroove_5=1000（女 #1367、男 #1461），本服
  建号是 0 → 本服所有历练余额比官服少 1000（1340 完成写 5000，官服 6000）。未改。
- 后续任务两张的次序：官服先发两张任务的行、再逆序发通知（28111 后 1647）；
  本服按任务逐张「行＋通知」。
- **出图那一拍**（2026-12-12）：再战江湖簇尾的切出生地也在配置里（`scene goto
  birthplace`）；按出生地发回家任务 / 车夫任务、完整引导线的收尾影像 472 与出图
  见 §十五。
- **未建模**：内功对象帧与 14 条经脉、GiveItemRec 挂载 0x14、m711 sns 事件、
  HomePointList 行、切图簇尾段（本服走自己的重入簇）、官服首登在触发帧之前的
  `SingleState / m8 / m250 / m252`。

### 抓包工具更正

`tools/pcapevents`、`tools/pcapsplit` 此前没按 IP 头总长截断，纯 ACK 的以太网零
填充被当成载荷，同 seq 的真数据被当重传砍头——男号包里 m390、m681 的帧首 6
字节因此解成零（女号包「t=522.8 带外标记」同源，见《初始女号抓包m54手动格挡
全解》§六更正）。已修（`trimIPTotal`）。

验证：entergen 帧原字节对拍 6 条（m390／m414／四个属性帧族／跳过奖励帧族／
完成位图 12 写／上行 m972·m950 解码），fssoloworld 流程 8 条（追踪栏刷新、待选
锁输入、待选不排自动接取、初出茅庐、再战江湖跳过簇逐行、非待选零帧、帮助步骤、
gm guide），`-race` 在 GOMAXPROCS=1/2/4 下稳定；全仓 71 包通过
（`fssolopublic TestBootChainOverTCP` 为既有负载偶发，单独跑 3/3 过）。**未真机。**

2026-11-27：选择窗弹出与「再战江湖」线真机已验证（本服线路抓取：m346 → m427 → 锁输入
→ 客户端 `[972, 5.0]` → 跳过簇 → 解锁 → 切出副本），见
`docs/verified/新手引导选择窗触发帧m427.md`；「初出茅庐」线与其余各项仍未真机。

## 八、条件取值面与变更刷新（2026-12-12 定版，fssoloworld/condview.go、internal/condrule、fssoloworld/condchanged.go）

`condrule` 的四个接口（`View` 属性 / `Records` 容器·记录行·位图 / `FuncView` 函数门 /
`Clock` 时间窗）在玩家存档上只有一份实现 `condView`：穿戴条件、任务两道闸、触发器
rule 条件、物品脚本分支、面板行级条件、身份表达式都从这里取数。此前四处各写一套
（`playerCondView` / `taskGateView` / `triggerProp` / `condProp`），认识的属性各不相同，
旧类型已删。求值器按「读法」归口（`condrule/forms.go`）：基础条件的 Type + Name 决定
走哪个接口、取哪一列；不在读法表里的按「求不了」。口径分两种：

- `Satisfied`（接取闸、身份激活 / 领取）是严的：求不了的条件按不满足；
- `Blocked`（提交闸）是宽的：判得了且确实不满足才拦，求不了的放行——真表 174 条
  带提交条件的任务里，入门任务（拜入少林 / 拜入师门 24 条）的提交条件 121669 在
  条件表里都没有，严口径就谁也入不了门派。

数据目录与数据根：内功 / 装备 / 经脉三个目录首次用到才装载，一个取值面只装载
一次；数据根也是每个取值面只解析一次（`condView.root`；`npctask.go` 的
`npcTaskRootOf`）。这几个装载入口每次都要探一遍数据根（没设 `NINEYIN_DATA_ROOT`
时是一串 stat），而任务标记刷新是逐任务建取值面。任务目录是按数据根缓存的：调用方
手里那份就是缓存里这份时，根就是缓存记的那个，不再探；设了 `NINEYIN_DATA_ROOT`
且与它不符、或手里是别的目录（夹具）的，照常现解析。

读法与数据源（行形态的语义见 forms.go 文件头，每种都有真表锚点）：

| 读法 | 类型 | 数据源 |
|---|---|---|
| 属性比较 | 1 | 存档字段直出：实力、运行内功与五行、修炼位、性别、等级、名俊、门派七件、内功点数、经脉四件、称号、三种货币…；其余数值属性问已建好的战斗面板。认不到＝取不到 |
| 容器元素个数 / 元素的某一列 | 2 / 3 | ToolBox＝背包件数；BufferContainer＝在效 buff（存档行＋已穿装备给的）；Skill / NeiGong＝已学武学与层数；EquipBox＝已穿；XueWei / JingMai＝经脉；QingGong＝轻功层数与上限 |
| 记录行存在 / 某一列 | 4 / 5 | Task_Accepted（状态格）、Repute_Record（数值 / 等级；等级按 `repute_level.ini`，`internal/reputedata`——此前登录与重放写死 1）、job_rec、UseCardRec、SecondWearWuJiRec、QingGongRec、clone_success_level_rec |
| 位图的一位 | 8 | Task_Completed 已交、Origin_Completed 已获得身份、CardRec 已收集卡片、OpenMapRec 已开图、Plot_Completed 剧情关键任务全交（`taskdata/plot.go`） |
| 函数门 | 19 | 27 活动开关（缺省全关；环境变量 `NINEYIN_ACTIVITY_SWITCHES` 与 `gm switch`）、22 / 33 九阴志进行到第 N 章 / 第 N 章已完成、106 当前修炼武学类型 |
| 时间窗 | 21 / 22 / 23 | 日期段 / 时刻段 / 星期段，取 `combatNow()`；年、月可以留空（每年一轮、每月一轮），结束早于起始＝跨零点 / 跨周 |

仍然求不了（按不满足）：业报（Type 6/7）、帮会、婚姻、师徒、好友、剧情记录、阵法
——这些没有记录镜像；另有几类各只有个位数行、读法拿不准的（Type 9–13、Type 18
装备槽）不收。真表代价（部署数据根，带接取文案的 12758 条任务，对新号）：前置闸
上线时（2026-12-11）永远出不来的 4839 条，现在剩 440 条——条件里含本服求不了的叶子
（数据自身的关停写法，如实力 100–99，也在里面）；另有 357 条只等活动开关（函数门
27，缺省全关）、2851 条只等门派 / 新门派 / 势力身份（§十二），其余 9110 条看玩家自身
进度。

变更刷新（`condchanged.go`）：各变更点报一句「哪些来源变了」（`condChanged`；来源键
`prop:<属性名>` / `rec:<表或容器名>` / `func:<号>` / `time`），合并去抖后只重判用到
这些来源的条件——按「来源键 → 条件号 → NPC」三级索引走，不做全量重算。挂了变更点
的来源：任务接取 / 完成 / 放弃、声望、名俊、实力、内功 / 武学、身份、门派、活动
开关。背包件数与生活职业没有挂变更点（变更太碎），靠每分钟一轮的任务生命周期扫
（`taskLifeSweep`）和点 NPC 时的现算，最多晚一分钟。

## 九、任务生命周期：脚本绑定、提交闸、限制列、放弃、菜单位（2026-12-12，tasklife.go / tasklua.go / taskgate.go）

- **脚本绑定**（`tasklua.go`）：主表 `TaskScript` 列（`task.Script`，真表 246 行写了，
  如 `task\active\task195.lua`）优先；没写的按号猜名（`task/task<号>` →
  `task/task_<号>` → `task/task_s_<号>` → `task/task_o_<号>`）；都没有回落缺省模板
  `task/task`。钩子七个：`Task_Accept_Condition` / `Task_After_Accept` /
  `Task_Complete_Condition` / `Task_After_Complete` / `on_complete_step` /
  `on_task_giveup` / `on_task_failed`（后两个这次才走到：客户端放弃、时限到期）。
- **提交闸**（`npcTaskSubmitGate`）：主表 `SubmitLimit` / `SubmitLimitNew` 全满足才
  受理，显式提交（提交窗确认 201）与自动提交都过；口径是 `Blocked`（§八）。显式
  提交被拦回一句条件说明（`m1 [2,"desc_condition_<号>"]`），已接行不动；自动提交
  被拦的停在「目标已满」，条件齐了由变更刷新补交（`npcTaskSubmitRetry`）。
  进度声望门槛（主表 `ReputationLimit`，真表 77 行）：接了之后该项声望跌到线下，
  目标进度不记。
- **已接行的限制列**（`entergen.TaskAcceptedCells`）：plot、can_giveup、accept_limit、
  submit_limit、repute_limit、vip、tiaozhan_begin / tiaozhan_time 取自主表（此前恒空 /
  0）——客户端接取窗、提交窗与详情靠它们显示门槛（`form_task_main task_limit_info`
  按逗号拆逐条判，所以这里用逗号接、主表是分号）。
- **放弃**（C2S 327 子命令 0 → `giveUpNPCTask`）：主表 `CanGiveup` 0 不能、1 能
  （与已接行第 11 列同极性；新手引导链 1340~1347、「拜入师门」41 都是 0；另有两行写
  4，按能放弃）。不能放弃的回 `m1 [2,"9657"]`「此任务不可放弃」。放弃簇：
  （限时任务先删时限行，§十）→ 0x12 Record row=start × n → 0x12 Accepted row=a →
  NPC 标记 → `on_task_giveup`。完成位不动，放弃之后还能再接。
- **NotShowMenu**（主表按位）：位 1 不出接取行（字典「（支线专用）1 不显示接任务
  菜单」——这种任务从别的路径接：道具、活动界面…），头顶也就不出可接标记；位 2
  不出提交行、不贡献可提交标记。隐藏的只是菜单行，闸照常。

## 十、重复任务与任务时限（2026-12-12，fssoloworld/taskrepeat.go、entergen/tasktimelimit.go）

真表（部署数据根，目录 14925 条）：可重复 4868 条（RepeatType 1 接起 n 天一轮 4041、
2 接起 n 小时一轮 586、3 字典没有说明 241——按 1 处理）；每日有次数上限 4266、
写 999 一类等于不限 595；限时 155 条（其中可重复 45；`TimeLimitClear=1` 的 10 条）；
前置里列了可重复任务的任务 257 条，其中自己不可重复的 76 条。RepeatType≠0 而周期
是 0 的 357 条分两类（§十三·订正 3）：写了每日次数上限的 45 条（「解救人质」每日 20 次
这类）可重复，轮与轮之间不等、只受每日次数约束；没写的 312 条按一次性——无间隔又
无上限的可重复任务在本服的闸口径下能无限刷，官服拿什么限没有依据
（`taskdata.Task.Repeatable`）。

**重复**：已交的可重复任务满足「上一轮已到（上次接起 n 天 / n 小时，周期 0 的不等）＋当日次数没满
（`CountDayLimit`，05:00 翻日）」才再接；没有轮次记录的（功能上线前交的）按已到算。
存档 `roleState.TaskRounds`（上次接起时刻、日键、当日次数）。主窗接取行、头顶标记、
`gm task offerable` 与受理（`npcTaskAcceptFrames`）判的是同一道（`npcTaskDone` /
`npcTaskRepeatOpen`）；一轮到了由任务生命周期扫重新放出。

**完成位缺省不清**（与原计划「再接时清完成位」不同，缘由三条）：

1. 官服完成位图只增不减——2026-12-12 扫过手里 32 份官服抓包的解码档：登录重放
   1,677 行、局内逐格写 56 次、置位 325 个，清位 0 次（官服抓包里没有重复任务再接
   的样本，这条是旁证）；
2. 真表有 76 条一次性任务把可重复任务列在前置里（叛师链 45502「心中佛道」← 45501、
   「忠良之后」5121 ← 5120 等）：清位会让它们在日常重做期间被前置闸关掉，身份线里
   「已完成任务 X」的条件也跟着变；
3. 客户端对已接任务读的是已接行状态（fxgamelogic `GetTaskStatus`：先查
   Task_Accepted 行、取第 6 列状态，没有行才看完成位），不清位不影响在做任务的显示。

要试「再接即清位」开 `NINEYIN_TASK_REPEAT_CLEARBIT=on`（清位用与置位同一种逐格写帧，
叛师清任务完成位用的也是它）。

**时限**：接取时记到期时刻（`TaskTrack.Deadline`）——`TimeLimitLength` 分钟；
`TimeLimitClear=1` 的不按接起计时，到 `ClearDayHour` 点整（今天已过就是明天）。客户端
表 `TaskTimeLimitRec`（官方记录表 32，6 列 int32×4＋int64×2）一行一个在做的限时任务。
帧序照官服引导抓包（初始账号登陆-完整引导-女，`tools/pcapevents` 的 S2C 流内序号；
m371 定版文档里的 #5602 即这里的 #4441）：

```
接取 1343（限时 10 分钟）
  #4431  m1 [1,"9631","title_1342"]            上一环 1342 的完成通知
  #4435  0x11 TaskTimeLimitRec add row=0 [1343, 1, 0, 0, 1795366594, 1795367194]
  #4436.. 目标行 ×4 → #4440 op=0x29 批 → #4441 m371 接取提示 → …
  #4457  m209 [9,1343] → m24 task_accept → #4459 m1 [1,"9628","title_1343"]
  → m24 task_complete → m18 → #4464 m8
  #4465  m143 [1795366594]                     m8 后 38ms：开倒计时窗，参数是服务器时间
提交 1343
  …奖励簇 #5612..#5621
  #5622  0x12 TaskTimeLimitRec del row=0        时限行最先删
  #5623  0x13 Task_Completed → #5624.. 目标行删 ×4 → #5628 已接行删
1346（限时 15 分钟）同形：#8389 加行 [1346,1,0,0,1795366938,1795367838] → #8416 m143；
提交 #12526 删行。
```

到期时刻＝接起＋`TimeLimitLength`×60 秒（两条样本都对上）。客户端
`form_task_time_limit.lua` 绑这张表：行一变就按［任务号, 类型, 结束时刻］重列，一行
没了就关窗；`time_limit_show`（m143）关旧窗重开，倒计时＝结束时刻 − 服务器时间，
窗内每秒自己走。登录重放：挂载计划尾项追加 `TaskTimeLimitRec`（官服登录样本里没有
在做限时任务的号，位置无据），按接起时刻升序、同刻按任务号；运行期加行按同一个序的
行号加（客户端按下标插行），删的时候各按自己的行号——序才对得上。就绪簇的 m52
`custom_refresh_track_info` 带的 first_flag>0 时，客户端 `on_ready` 自己调
`refresh_time_info` 开窗，登录不用另发 m143。

到点由任务生命周期扫按失败收尾（`npcTaskExpire`）：时限行、目标行、已接行删掉 →
`m1 [2,"ui_renwushibai"]`「任务失败」→ 刷标记 → `on_task_failed`。完成位不动，之后
还能再接。官服抓包里没有任务到期的样本——**这一段的提示与帧序是推定的**。离线
期间到点的在登录挂点收掉（`taskExpireLoginPrepare`，进场帧生成之前）：只改档、
不重放它的目标行与时限行（口径同过期的坐骑行），也不跑 `on_task_failed`——不这么做
的话登录会先重放出一窗倒计时，等第一轮定时扫（最多一分钟）才收。

开关：`NINEYIN_TASK_REPEAT=off`（已交的一律不能再接，回到功能上线前的口径）、
`NINEYIN_TASK_TIMELIMIT=off`（不记时限、到点不收尾；已记的到期时刻留着不碰），
两块缺省都开。

**GM**（`gmtask.go`）：`gm task <who> why <号>`（列没满足的叶子：`condrule.Explain`）、
`npc <号>`（它绑在哪些 NPC）、`offerable`（此刻会放出的任务）、`accept <号>`（过闸
接取）、`done <号>`（置完成位）、`reset <号>`（删进度行 / 已接行——限时任务连时限行，
清完成位与轮次记录，任务回到「没接过」）；`gm switch list | open <号> | close <号>`
（活动开关，函数门 27）；`gm origin <who> why <号> | refresh`（§十一）。GM 面板前端的
命令表同步在 `gmpanel/web/static/assets/js/gmcomplete.js`——world 的命令目录与它双向
钉着（`TestGmCatalogMatchesWorldCommands`），补全表钉着条数与表序（`TestGmCompleteJS`）。

## 十一、身份：按条件激活与领取（2026-12-12，fssoloworld/originrule.go）

此前登录时 1197 个身份全部强制激活，700 / 705 照单全收，服务端一个条件也不判。
现在激活 / 领取按主表 `ActiveConditions` / `GetConditions`（condition.ini 的条件号用
`&` 与、`|` 或接成的表达式）走统一取值面（§八），`NINEYIN_ORIGIN_MODE=conditions`
（缺省）；`all` 是旧口径。口径是严的（求不了按不满足）：没有数据的系统（帮会、
婚姻、师徒、好友…）支撑的身份不激活，免得下游任务按「身份已获得」放出来。

```
登录       激活集按条件重算（只改状态，表随就绪簇整推）＋ origin_check_delete.ini 清理
           （只删「判得了且确实不满足」的：条件里有求不了的叶子、规则表缺席都不删——
           删了收不回来，已领奖位一起清等于奖励能重领）；
           就绪簇之后全量重判一遍，可领取而没通知过的报给客户端
条件变更   激活条件落在受影响条件号上的身份重判：新满足的置激活、推 Origin_Active 行；
           可领取而没通知过的报 refresh_origin_condition [0, 身份号]
700 激活   客户端判「可激活」后发来：服务端再按激活条件判一次
705 领取   客户端判「可领取」后发来：服务端按「已激活＋领取条件」判一次；领到之后
           读「它已获得」的条件都算变了（下游身份线、任务条件跟着重判）
702 领奖   须已获得
706        客户端的「请求通知」，不是「刷新 / 重推表」：记 OriginNotified，
           Origin_Notify 位图由它来；回 m1 11800（参数布局与旧实现相同，对照客户端
           custom_sysinfo 后确认不用改）
```

真表（部署数据根）：身份 1197 个，激活表达式判得了 1154、领取表达式判得了 1002
（另 28 个没写领取条件）；判不了的叶子集中在业报 / 帮会 / 婚姻 / 好友 / 师徒类的
属性与记录（`CharacterFlag`、`CharmLevel`、`GuildName`、`MarryStatus`、`rec_buddy`
…）和未建模的函数门；新号可激活 2 个、可领取 0 个。

## 十二、门派（2026-12-12，fssoloworld/school.go、internal/schooldata、rolestate/school.go）

存档 `rolestate.SchoolState`：School / NewSchool / Force / LastSchool（代码是
`task_school_lead.ini` 的节名：`school_shaolin`… 13 个传统门派、`newschool_*` 新门派、
`force_*` 势力）与 LeaveSchoolType / SchoolMark / SchoolRuleValue。玩家属性 189–194、
375；属性 School 为空就是无门派。LeaveSchoolType：0 在门 / 1 叛师 / 2 下山 / 3 易容
（客户端 `get_school()`：School 空而类型 2 / 3 时仍按 LastSchool 算本门）。

表（`internal/schooldata`，部署数据根）：

| 表 | 内容 | 用途 |
|---|---|---|
| `task/task/task_school_lead.ini` | 13 门派：EnterTaskList / FirstTask / TaskList / PostID | 任务 → 门派；入门后接引导首任务 |
| `rule/school_leave_guide.ini` | `[门派] <方式>=<指引任务>` | 离开指引链的链头 |
| `task/task/betrayschooltask.ini` | 35 节（13 门派＋无门派＋8 势力＋13 新门派）：UnCompleteTask / UnCompletePlot / 5NeiTask / GiveupRound | 叛师清哪些任务完成位 |
| `task/task/joinschooltask.ini` | 13 新门派：AcceptTask / CompleteTask | 新门派入门清理 |
| `rule/new_school.ini` | 新门派 → 关联门派 | |
| `task/origin/origin_delete.ini` | 53 组 `r=<身份号>` | 叛师删这个门派的身份 |

- **入门**：完成带 `EnterSchool=1` 的任务（主表 39 条，与引导表 EnterTaskList
  13 门派 × 3 条两个方向都对得上）即入门——任务 → 门派取 EnterTaskList；脚本
  `nx_join_school(player, 门派)`（官服 `lua/task/task_baishi.lua` 的
  `Task_After_Complete` 调的就是它；`g_menpai = {[41]="school_shaolin",…}`）走同一个
  `joinSchool`。入门排在完成簇里标记刷新与链式接取之前（后继的接取条件常看门派：
  拜入少林 41 的后继 1151 要 `School == school_shaolin`）。新门派写 NewSchool＋
  SchoolMark=1，势力写 Force。重复入门、已在别的门派 / 新门派、不认的代码都不动。
- **拜师接取闸**（`npcTaskEntryGate`）：已有门派、或正在做别的进门派任务的不能再接
  （task_baishi.lua `Task_Accept_Condition` 同款）。
- **叛出**：`school_leave_guide.ini [门派] 1=<指引任务>`，从指引任务顺着后续任务
  走到链尾，链尾任务完成即离开——只对此刻还在这个门派的人生效（接了指引链之后
  中途下山 / 易容、或被 GM 换了门派，再做完链尾不算叛师）；13 条方式 1 的链都走到链尾：`school_shaolin`
  45501→45503、`school_wudang` 45507→45509、`school_emei` 45504→45506、
  `school_gaibang` 45510→45512、`school_junzitang` 45522→45524、`school_tangmen`
  45513→45515、`school_jilegu` 45516→45518、`school_jinyiwei` 45519→45521、
  `school_mingjiao` 45575→45577、`school_tianshan` 45595→45597、`school_kunlun`
  45625→45627、`school_wuxu` 45647→45649、`school_xingtianbao` 45636→45638）。离开写
  LastSchool、清 School、LeaveSchoolType=1；按 betrayschooltask.ini 清任务完成位
  （逐格写帧）；按 origin_delete.ini 删这个门派的身份（已激活 / 已获得 / 已领奖 /
  已通知四处）。
  再入门时 LeaveSchoolType 归 0（推断：任务 41 的接取条件带 `LeaveSchoolType != 1`）。
- **下发**：School / NewSchool / Force / LastSchool / LeaveSchoolType / SchoolMark 改了
  就推玩家对象的 0x10 单属性帧；登录数据与档案读存档（此前写死空串）；0x0D 与旁观者
  建档帧只在有值时带 School / LeaveSchoolType / LastSchool；条件取值面同源，看门派
  的条件、身份、任务标记随 `condChanged` 重判。
- **C2S 973**（`CLIENT_CUSTOMMSG_GUIDE_ADD_SCHOOL`）子命令 2＝离开确认 `[2, 方式]`
  → `leaveSchool`。**GM**：`gm school <who> join <代码> | leave [1|2|3] | guide [方式]
  | mark <n> | rule <n>`。
- 带接取文案、接取条件要某个门派 / 新门派 / 势力身份的任务（部署数据根）：13 门派
  1610 条（`school_junzitang` 181、`school_wudang` / `school_tangmen` 各 166、
  `school_emei` 158、`school_shaolin` 156、`school_jinyiwei` 148、`school_jilegu` 141、
  `school_gaibang` 140、`school_mingjiao` 81、`school_xingtianbao` 77、
  `school_tianshan` 68、`school_kunlun` 67、`school_wuxu` 61）、14 新门派 656 条
  （`newschool_xuedao` 109 最多）、8 势力 630 条（`force_yihua` 162、`force_taohua`
  154）——拜入门派之后这些才放出来。

没接的：下山 2 / 易容 3 的指引链（表里有链，本服只有 GM 入口）；势力与新门派的入门
（表是另一套 `forceschool/joinforce.ini`，只有 GM 入口）；叛师清武学
（betrayschooltask.ini 的 5NeiTask / GiveupRound 只装载）；离开后的冷却（客户端按
C2S 975 拿离开时刻算 30 天，本服不应答）；S2C 536 `on_leave_school`（开客户端的离开
确认窗）与 C2S 975；`task_repute_reduction.ini`（`[protect_level] value=3`＋
`[diff_level] 0=100 1=80 2=20 3=0`）——原计划当「叛师降声望」接，读下来是任务声望
奖励按等级差的衰减表，不是叛师惩罚，**没有接**，叛师不降声望。

## 十三、审查订正与非任务路径的影响（2026-12-12）

统一取值面替换的是几个调用方共用的那一层，不只任务闸在用。审查时按真表量了它对
别处的影响，并订正了三处逻辑。

**非任务路径的条件开始真判**（部署数据根，新号取值面；「旧取值面认得」按被删的
`playerCondView` 六个属性算，单位是条件的引用处数）：

| 路径 | 口径 | 引用 | 旧取值面认得 | 新认得（新号满足 / 不满足） | 仍求不了 |
|---|---|---|---|---|---|
| 穿戴（`canWear`） | Blocked | 5267 | 0 | 3474（3452 / 22） | 1793 |
| 学书门槛（`itembook.go`） | Blocked | 11429 | 0 | 11201（110 / 11091） | 228 |
| 物品使用（`itemUseGate`） | Blocked | 16168 | 2440 | 11781（345 / 11436） | 1947 |
| 属性包行条件（`PanelOf`） | Satisfied | 7076 | 323 | 3069（28 / 3041） | 3684 |

- 学书新判不满足的 11091 处里：新门派 / 势力身份 8710（本服没有这两类的入门路径，
  只有 GM `gm school <who> join newschool_*|force_*`）、传统门派身份 2353（拜师任务
  可入）、武学 / 内功层数等 28。物品使用的 11436 处里：武学 / 内功层数、修炼位、buff、
  经脉 6436，传统门派 4271，新门派 / 势力 729。
- 这些门客户端本来就在判（穿戴条件那段注释记着「能收到穿戴上行的都是客户端放行
  的」），服务端此前只拦得住六个属性的那部分；现在按数据拦，堵的是改客户端绕门派 /
  层数限制的口子。取值口径逐类核过：修炼位比的是内修书 / 招式的配置号
  （`ng_em_001` 这类），层数读已学武学 / 内功行的 Level，经脉读经脉行的 Level，都与
  服务端存档同源。
- **战斗面板没有变化**：旧取值面 / 统一取值面各算一遍，目录里 189 本内功各三层、
  28656 件装备各单穿、带条件行的 buff（真表 0 个），面板全部位相同——属性包里带条件
  的行不在这些来源里。
- 函数门在 Blocked 口径下一律不拦。穿戴条件里 5215 件的 200202 其实是函数门 22
  「九阴志第 4 章进行中」，不是活动开关（旧注释写的是 60501 家族）。

**订正**：

1. **身份登录清理**（`origin_check_delete.ini`）把「条件判不了」当成「不满足就删」：
   规则表缺席时会清掉玩家的已领取、已领奖记录。改成判不了不删
   （`TestOriginLoginDeleteUnknown`）。真表只有一组规则（116709＝新门派身份，2 个
   身份），静态可求，线上数据不会触发原来的问题。
2. **叛师链尾**不看玩家此刻在哪个门派：接了指引链、做完前两条后下山（或被 GM 换了
   门派），再做完链尾会被当成叛师——清完成位、删身份。改成只对本门弟子生效
   （`TestSchoolTailNeedsCurrentSchool`）。
3. **周期 0 的可重复任务**（§十）：原来一律按一次性，357 条。现在写了每日上限的
   45 条放开（`TestTaskRepeatZeroPeriod`），没写的 312 条仍按一次性——这条没有官服
   依据，是个取舍：真表里那一类有 210 条带奖励、300 条没有每日上限（「讨人喜欢」
   交一次给江湖声望 50）。
4. 注释与代码对齐：主表脚本列是 `TaskScript`；放弃簇里限时行最先删（`tasklife.go`
   文件头原来没写）；游戏内 `gm` 用法行补 `task` / `school` / `switch`。
5. `neigonguse.go` 被 git 当作非文本文件（里头有两个孤立的 CR），不做行尾归一——
   改它时整文件转成 CRLF 会在 diff 里多出 980 行纯行尾变化，已转回 LF。

**没动、记一笔**：

- 全量模式的求值器（穿戴 / 物品使用 / 学书共用的那一个）首次求值某个条件号时会往
  共享 map 里建树，靠「条件求值都在事件循环上」保证不出数据竞争；事件循环外若有
  路径调到 `PanelOf` 或条件判定会撞上（本机开不了竞态检测，没验）。
- 706 带身份号时服务端不校验「可不可以领」，客户端报什么记什么（只影响通知位图，
  没有奖励）。
- `gm switch open/close` 改的开关不落盘，重启后回到环境变量
  `NINEYIN_ACTIVITY_SWITCHES` 的那套。
- 按计划装载、运行期没人读的主表列：`SubFunction`、`TaskItemList`、`ShareType`、
  `DramaAccept`、`DramaSubmit`。
- 上线那一刻，功能上线前交过的可重复任务都没有轮次记录，会立刻再放出一次。

**审查覆盖面**：求值器三种口径与读法表、统一取值面、条件变更索引与去抖、任务数据
解析、接取 / 完成 / 放弃 / 时限 / 重复、GM 命令、身份条件与四个入口、门派入门 /
叛出 / C2S 973——逐文件读过。**没重读的**：`entergen/tasktimelimit.go` 的行编码
（以官服样本那条用例为准）、`internal/schooldata` 的表解析、角色帧带门派字段的三处、
存档序列化。

**验证**（2026-12-12，审查修复后的代码）：`go build`、`go vet`（只剩既有的 `snailsharemem/windows.go` 一条）、gofmt（81 个改动的 Go 文件）干净。仓内全量 `go test ./cmd/... ./internal/... ./tools/...`：110 个包通过、52 个无测试、0 失败。部署数据根：世界包与 taskdata 包只有既有的数据版本红（机器人套路 / 真表内功书 / `TestGmSkillLearn*` / 离线职业、`TestLoadQuestSourceParity`，改动前就是红的）与对全局帧观察者敏感的 `TestSceneSwitchToTableScene`（单跑过）。未提交、未部署、未真机。

## 十四、任务刷怪：到点刷怪与步骤怪（2026-12-12，fssoloworld/taskspawn.go、npcfeed/taskspawn.go、npcfeed/levelstats.go）

引导链的杀怪步此前全靠占位定时器（`NINEYIN_TASK_STUB`）：1341「营救村民」接上后两步
先后自己记满。这一节把 1341 做成真的——走到指定位置刷怪、杀了才记进度。

### 事件还是 Lua：走事件（数据驱动）

- **官服数据里这件事已经建了模**。服务端 XML 产物 `ini/Scene/<场景>/npc_creator.xml`
  的摆放行带三列：`TaskSubId`（步骤域行号，杀怪步＝猎杀行 ID）、`TaskSubType`（1 杀怪 /
  2 采集 / 3 交互…）、`SubSceneNo`（子场景实例号——新手副本 `born_single_01` 是
  8000–8023，每人一份）。全树 75 个场景 16,546 行（杀怪 11,172 / 采集 4,857 / 交互 366 /
  护送 87）。客户端 share 摆放树里这一列是 0 行——服务端专有列，所以装载不看
  `NINEYIN_DATA_SOURCE`，两条来源下都读产物。静态目录一直把它们闸在外面
  （`join.eligible`：不常驻），这次另行装载。
- **1341 两步的落点都在表里**。522（打手 `NpcBorn003011`，Count 1）只摆了两个区域触发器
  `museborn_ydtx_2`（185.95, 5.46, -113.89，r5）/ `museborn_ydtx_2a`（172, 6.2, -124，r5）
  ——模板是无血条的 CommonNpc；后者正是追踪文案 `hunterinfo_522` 里「打手」超链接
  `findnpc,born_single_01,172,6,-124` 指的位置，怪本身不在摆放表里。518（迟谷
  `bossborn003001`）摆在湖滩 (155.131, 5.749, -100.876)，WakeupRange 40 / ChaseRange 50，
  另带触发器 `museborn_ydtx_3`（171.58, 5.75, -114.39，r10）。
- **官服抓包对得上**（初始账号登陆-完整引导-女，8032）：193.901 s 玩家站到
  (172.11, 6.23, -124.38)——触发器 2a 的圆心；193.994 s #2700 打手 35000154 物化在
  (172.5, 6.2, -123.2)。打手 210.839 s 死；214.046 s #3201 迟谷 35000179 物化在摆点
  (155.13, 5.75, -100.88)，同一拍 #3202 是触发器 `museborn_ydtx_3` 自己的物化帧；
  215.577 s #3217 `m24 37 "npc_foundplayer"` 索敌；228.429 s 死。
- **Lua 那边没有可照的东西**：任务主表的脚本列没有绑 1341，本服 Lua 宿主也没有「进区域」
  回调；用 Lua 写等于把表里已有的摆点再抄一遍进脚本。所以走事件。

### 规则（`taskSpawnPlanOf`）

| 步骤形态 | 判据 | 行为 |
|---|---|---|
| 到点刷怪 | 只摆了非战斗类的行（区域触发器） | 玩家在任一个触发器里（平面距离 ≤ radius，没给按 5 米）**停下**时，按猎杀行现合成 Count 只、围着触发器圆心 3 米刷出（头一只在玩家那一侧）；一轮只刷一次 |
| 步骤怪 | 摆了猎杀行要的那只（`ConfigID`＝猎杀行 `NpcId`，模板是战斗类） | 这一步成为当前步就刷在摆点上；同一步里摆的别的可打行（521 的杀手×8）随目标一起刷，杀了不记进度 |
| 两者都有 | 518：迟谷＋触发器 | 按怪走——拿触发器当闸，玩家不路过那一片就永远不刷 |
| 摆了可打的行、但不是猎杀目标 | 523：目标是 `cantsuccess`，摆的是燃烧的房子 | 不算刷得出，照旧占位（杀了也记不上，判成刷得出会把 1343 卡死） |

- **「到点」认停下、不认路过**（同日审查订正）。「停下」＝距上一次换位置过了 0.4 秒
  （客户端站着约半秒一条停步上报）、这期间挪动不到 0.3 米。要是不管跑停、进圆就刷：
  追踪栏的自动寻路从赵子亟 (194.5, -114.6) 跑向链接目标 (172,6,-124)，直线离触发器 2
  的圆心只有 3.95 米——斜穿它的圆——打手会刷在半道上（离目的地约 16 米），人跑到指定
  位置反而看不到怪。官服抓包里玩家也是站到圆心上十几秒后打手才物化（文案：「如果附近
  没打手，请耐心等待」）。建会话那一下人已经站在触发器里的（重登 / 接取时就在里面 /
  进场）当场刷，不用再停一次。

- 刷得出来的杀怪步不再占位（`npcTaskAutoStepKind` 返回不自动）；刷不出来的（没摆、
  没有猎杀目标、模板合成不出、刷失败）、没进场的、开关关着的、AI 玩家，都照旧占位。
  刷失败只压住它失败的那一步，占位翻到下一步之后照常建会话。
- **只对引导链任务（`IsGuide`）＋放开清单生效**。缺省清单只有 1341（这一条对过官服
  流程）；`NINEYIN_TASK_SPAWN_TASKS=1341,1343` 追加，`guide`＝全部引导链任务。
  `NINEYIN_TASK_SPAWN=off` 整块关停。
- 对象与可见性：与 GM 训练木桩 / 踢馆怪同一条动态对象路（`allocDynamicIdent`、登记
  `dynamic`、`task` 标记、只对本人物化、击杀走 `taskKillProgress`）。**任务怪都是一次性
  对象**（`Once`）且都是怪物族：尸体停留按模板 `DestroyTime1/2`（打手 5 秒 / 带掉落
  30 秒），期满注销。不走摆放怪的重生——那条路（`npcRespawn`）按场景目录重物化，而动态
  对象只对本人物化。
- 对账挂在 `npcTaskLocked` 段尾（任务状态变更的必经处）＋进场（`npcTaskEnterScene`）。
  按「每个在做任务的当前步」重算：该有会话的建起来，步骤过了 / 交了 / 放弃的撤——还活着
  的发 0x0E，尸体不动（留给死亡簇排好的清尸，提前注销会让那次清尸回调作废）。切图
  （`transferPlayer`）作废并发 0x0E，重进场景（`sceneNPCEnter`）与下线（`playerLeave`）
  清会话（怪随 `releasePlayerDummies` 注销）。
- 「停下」与「重刷」看两处：位移上报（`absorbPlayerPosition` → `taskSpawnOnMove`，持
  `taskMu`，没有会话直接返回）与每秒一眼（`taskSpawnTick`，挂在 `timerCheck` 里，时限
  1.5 秒——客户端站着不动时不一定持续上报）。两处都走 `taskSpawnPoll`：计时只在「还没
  看过站位」和「挪出过 0.3 米」两种情况下（重新）起头，没等到时限的那一眼不能把计时
  续回去（一眼一秒、时限一秒半，续上就永远到不了）。
- 任务影像在播不刷（官服 1341 的怪是 474 影像结束后才出现的），影像收尾对账后接着刷
  （人已经在触发器里的，同样要停下）。
- 兜底：刷出来的怪都没了、这一步还没记满（摆的目标比 Count 少、刷失败几只、漏记 /
  被别的通路清掉），30 秒后再刷一轮——步骤怪到点就刷，到点刷怪的要人还在触发器里停下。
  刷一只都没成（要物化时视口簿记已经没了那一类）这一步回到占位，之后不再试。
- 步骤怪参与主动索敌（`npcAggroTick` 多扫一遍本人的任务怪）：迟谷 WakeupRange 40，
  玩家在触发器 2a 离它 28 米，打手一死它就找过来。
- AI 玩家（`pl.bot`）不走这条路：不会走到点上停下、也不打任务怪，杀怪步照旧占位推进。

**帧序订正**（用例抓出来的）：`taskKillProgress` 里「任务帧走战斗汇」的作用域
（`taskFramesVia`）原来只包住段内的推进，段尾对账跑的时候出口已经恢复成直发——下一
步的怪（迟谷）当场物化，0x28 抢在死亡帧与 `task_ok` 前面。改成作用域覆盖整段
`npcTaskLocked`，对账据此把自己排进汇的收尾（同一个汇只排一次，`taskSpawnFlushSink`）。

### 怪的强度：战斗行按 NPC 模板行的等级对齐（`npcfeed/levelstats.go`）

**存量建模缺口，这次是被 1341 撞出来的**：本服 NPC 的战斗数值一直取 FightID 指的
`NpcTemplate` 行原值（§四「Level（战斗行权威）」），而 NPC 模板行自己的 `Level` 与那一行
的等级大多不是一回事——`CloneNpc` 12,706 行里 11,594 行不等。新手副本的打手 / 护院
是 1 级、迟谷 9 级、韩枫 11 级，FightID 都指 280（61 级的尉迟九骏：MaxLife 38056、
Dodge 236、近战基值 1055）。照原值刷出来，新号打不动也打不中，1341 反而从「占位能过」
变成卡死。

**官服按 NPC 行的等级取数**——抓包里这几只的血量是各自等级的标准值，不是 38056：

| 怪 | 模板行等级 | FightID 行 | 官服抓包里的血量 | 战斗表同等级普通行的众数 |
|---|---|---|---|---|
| 打手 `NpcBorn003011` / 护院 `Npcborn003005` | 1 | 280 | 约 51（每发掉 17–18%） | 51 |
| 迟谷 `bossborn003001` | 9 | 280 | 约 126 | 126 |
| 韩枫 `bossborn003002` | 11 | 280 | 198（8 点伤害一发掉 4%） | 198 |

**取法**：把 `NpcTemplate` 表自己当等级标准表——同等级、普通强度（Intensity=3）的行，
等级相关列（血蓝上限、命中 / 闪避 / 暴击、内外防、武器伤害、经验）逐列取众数；众数占到
一半以上、且没与次高打平的等级是锚点。其余等级（行少、或几族怪各占一半——11 级就有
一族 MaxMana=0 的与普通族打平）按上下两个锚点插值，取占比过四分之一的候选值里最接近
的那个。只换数值列，AI / 技能 / 掉落 / 标记不动，`Level` 一并改写（物化帧上的等级跟着
对）。`NINEYIN_NPC_LEVEL_STATS=off` 关掉对齐。

**只接在任务刷怪上**（`taskSpawnLeveled`，刷的那一下才换）：常驻怪、GM 生成的对象、
脚本对象仍按战斗行原值。这是有意的——全量放开等于重调全服怪物强度，而手上的官服样本
只有新手村 1 / 9 / 11 级三点；要放开得先拿中高等级怪物对拍。

### 与官服的差异、没做的

- **官服那一场是剧情演出**：打手物化后约 3.8 秒就跑去湖滩打村民（模板 `EnemyNpcRec`
  那串功能 NPC），玩家追过去；迟谷在打手死后约 3.2 秒出现，玩家已经在它旁边。本服没有
  这段演出——打手刷在触发器旁不主动（`aggressive=false`），等玩家来打；迟谷随即刷在
  湖滩摆点，按 40 米警戒范围自己找过来。
- **触发器对象本身不物化**（官服同拍物化了 `museborn_ydtx_3`）：它的客户端侧逻辑
  （横幅 `Borninfo_1341_12..16`、招架教程）没有依据。
- 链上其余杀怪步没有放开：1343 的 519 护院×3 / 520 韩枫、1346 的 521 崔仁兴＋杀手×8、
  1349 的 534 木桩。数据同构、规则通用，但官服那几场是带 NPC 助手的剧情战（1346 八个
  杀手 WakeupRange 40–50，对齐后每个 875 血），没对过流程之前照旧占位。
- 步骤怪成为当前步即物化，不看视口半径（摆放点可能离玩家上百米）；客户端远处不渲染。
- 影像后的视口重发（`npcTaskMovieRepush`）不含运行时对象：1341 的接取影像在打手刷出
  之前就结束了，碰不到；fork 客户端进影像不清场景对象。
- 怪的难度没有真机验过：对齐后打手 51 血、迟谷 126 血（近战 22+11），新号普攻约 2、
  锁定技约 8——按数值估迟谷要打十几到几十发；它出手多快、新号挨几下，没对过。

### 审查（2026-12-12 同日，用户「审查代码」）

重读改动面之后订正了十处，头一处是真机上一眼就撞得见的：

1. **到点刷怪把路过也算到点**。追踪栏的自动寻路从赵子亟跑向 (172,6,-124) 斜穿触发器 2
   的圆，照「进圆就刷」打手会落在半道上，人跑到指定位置反而看不到怪——正是这次要做的
   东西不成立。改成「在触发器里停下才刷」（`taskSpawnPoll`），另加每秒一眼兜底。
2. **漏记重刷只在对账里放行**，而对账只在任务状态变化时跑：人站着不动、只靠位移上报
   的话永远等不到重刷。重刷的放行挪进轮询（位移上报＋每秒一眼）。
3. 位移钩子不持锁读会话表（`taskMu` 保护的字段）→ 先持锁。
4. **一次性还是重生原来按「摆了几只」算**。细看重生那条路（`npcRespawn`）发现它按
   场景目录重物化、不认拥有者——动态对象走了这条路，别的玩家会看到并打得到只属于本人
   的任务怪。改成任务怪一律一次性，不够杀的由会话到点再刷一轮；`need` 那套判定整个
   去掉。
5. 合成出来的打手没标怪物族（尸体停留不走模板）→ `Monster=true`；不主动索敌不变
   （合成的摆放行没有警戒范围）。
6. 汇的收尾回调直接调 `taskSpawnSync`，绕过了对账的前置判断（那一刻人可能已经不在线 /
   在切图）→ 改回调对账本身。
7. `LoadLevelStats` 换了数据根再来会静默给上一份的（与 `LoadStore`「数据根已锚定」的
   约定不一致）→ 报错。
8. AI 玩家会被「刷得出」占住（它们不会走到点上）→ 不走任务刷怪，照旧占位。
9. `taskSpawnSession.firedAt` 只写不读 → 去掉。
10. **刷失败的会话不分步骤一直压着**（改完上面九处再重读一遍才看出来的）。522 刷失败
    回到占位、占位翻到 518 之后，会话还停在「522 失败」上——迟谷再也不刷，518 也只能
    占位。改成只压住它失败的那一步（`taskSpawnable` / `taskSpawnSync` 都按步骤号与场景比）。

**审查自身的返工**（记一笔）：头版「每秒一眼」没等到时限就把停下的计时续上——一眼一秒、
时限一秒半，续上就永远到不了；用例 `TestTaskSpawnWaitsForStop` 的「静默客户端」一段
抓出来的。计时改成只在「没看过站位」和「挪动过」时起头。

**验证**：`npcfeed` 5 条（任务摆放装载的合成与真档锚点 2 条、等级对齐的合成、真档锚点、
数据根锚定 3 条），世界包 18 条（1341 走到杀完链推 1342、步进撤护驾、影像期间不刷、
路过不刷 / 停下才刷、静默客户端靠每秒一眼（拨表一条、真等时间过一条）、索敌、漏记重刷
（位移上报与每秒一眼两条路）、目标不够杀会话再刷、进 / 切 / 下线、切图、三个开关、
非引导 / 没进场、AI 玩家照旧占位、523 不算刷得出、刷失败回占位且不连累下一步、合成方案
与上限只截护驾）。变异（`go test -overlay`，不动工作区）：把「没等到时限就续计时」改回去，
只有真等时间过的那条红（拨表的那条钉不住它）；把停下的闸去掉（回到进圆就刷），四条红。
全量（396 s）：世界包红的 19 条与干净 HEAD 逐条一致（缺生成物
`testdata\lua\item\propmodify\faculty.lua`），没有新增失败；npcfeed 红的 4 条是源一致性
对拍（share 树比 xml 产物旧），同样在干净 HEAD 上复现；`fsunite` 与其余引用 `npcfeed`
的包通过。未提交、未部署、未真机。

## 十五、出新手副本：固定发放与「放完影像再给任务」的通用件（2026-12-12 定版，fssoloworld/guideexit.go、triggerext.go、taskmovie.go）

用户口径：「在完成引导后，出向导地图到出生地后，会固定发放几个任务：按照玩家选择的
剧本发放一个回家任务，发放进入门派的前置初始任务（车夫）」；实现中途改口径：「这个
能否通过事件来处理，写成一个通用的，后续还有触发播放影像后给任务的」。落点：流程
不写在代码里，全在触发器配置（数据根 `ini/event/trigger_default.xml`，词汇见
triggerext.go 头注）；代码只有通用件与「引导办结」这一个事件的发射点。

### 官服两份抓包：出图那一拍

| | 初出茅庐（完整引导-女，出生地成都） | 再战江湖（跳过引导-男，出生地鸡鸣驿） |
|---|---|---|
| 引导办结 | 830.822 #12537–#12552 引导链尾 1346 完成簇（m543 → 0x12 → m209 [8,1346] → m1 9631 title_1346 → m24 task_complete → 奖励） | 70.388 C2S m972 [5] |
| 收尾影像 | 831.365 #12561 0x10 FinishFreshmanRecStr → #12559 m8 → **#12560 m104 [玩家, 472, 0]** | （没有剧情演出） |
| 影像结束 | 893.655 C2S m806 [472] | |
| 固定发放 | 893.703 #12765 CantBeAttack=0 → #12766 CantMove=0 → #12767 m107 → 任务记录行 → #12778 m209 [9,34096] → #12779 m24 task_accept → #12780 m1 9628 title_34096 → #12782 m209 [9,1648] → #12783 m24 → #12784 m1 9628 title_1648 | 70.428 回家任务 28111 接取簇 → 车夫任务 1647 接取簇 |
| 复活点 | #12785 0x10 RelivePositon="17,915.753,31.192,538.193,6.17,ui_pos_ReliveCJ101702" | 0x10 RelivePositon="4,693.908,24.694,404.35,3.611,ui_pos_ReliveCJ100101" |
| 出图 | 893.750 #12852 0x0C → #12854 0x0B city05 | 0x0C → 0x0B born01 |

两条线同一口径：出图那一拍按**出生地**发「回家任务 → 车夫任务」、落出生地属地复活点、
切进出生地。此前的两处偏差：完整引导线在本服没有出口（1346 交掉后人留在副本里）；
再战江湖线的 `guide_skip` 把抓包样本那一套（鸡鸣驿的 1647、28111）写死，烟雨庄人也发
这一套。

### 发哪两张：按任务目录认，不写死

剧本 → 出生地（`books.ini` 的 BornName → `location.ini` 节）→ 该出生地场景号 →
任务目录里该场景的那两张（`guideFixedOf`，只在本服可自动接取的链根里认，同族多张取
任务号最小的）：

| 剧本 | 出生地 | 场景 | 回家任务 | 车夫任务 |
|---|---|---|---|---|
| book1 / book3 | 千灯镇 | 1 | 24105 近乡情怯 → 24001 鬼魅黑影 | 1646 初入江湖（Transbron04A） |
| book2 / book8 | 烟雨庄 | 3 | 22096 生死一线 → 22001 新的开始 | 1645（Transbron03A） |
| book4 | 成都 | 17 | 34096 近乡情怯 → 34001 茗香清晨 | 1648（Transcity05D） |
| book5 | 鸡鸣驿 | 4 | 28111 近乡情怯 → 28001 颠沛流离 | 1647（Transbron01A） |
| book6 | 洛阳 | 16 | （数据里没有） | （数据里没有） |

- **车夫任务**的判据：引导线（`Line` 9）链根、没有接取 NPC、交付给车夫（`Trans` 族
  NPC）、交付场景＝该出生地。全目录命中 1645 / 1646 / 1647 / 1648 / 51015（恶人谷）。
- **回家任务**的判据：主线（`Line` 1）链根、自动提交、不经过 NPC（交互步点的是出生地
  里的场景事件 NPC）、**后继任务**的交付场景＝该出生地（24105 自己没写交付场景，
  后继 24001 写了千灯镇）。全目录命中 22096 / 24105 / 28111 / 34096。
- **触发器 `task accept` 的换发**（`guideResolveFixed`）：配置里写的任务号若是某一个
  出生地的车夫任务 / 回家任务，就换成本出生地的那一张；本出生地没有同族任务的（洛阳）
  去掉——别把鸡鸣驿的回家任务发给洛阳人；其余任务号原样保留。配置因此可以照抓包样本
  写（`1647,28111` / `28111,1647`），预检与执行同一取法。
- 洛阳只落复活点、切洛阳，两张都不发——数据如此，没有替它挑别的出生地的任务。

### 流程在配置里

通用件三样（代码），其余是配置：

| 词汇 | 含义 |
|---|---|
| 行为 `movie play` `text=影像号` | 放一场流程影像：m8 → m104 [玩家, 影像号, 0]（`taskmovie.go npcTaskMoviePlay`）。一次只放一场——还有影像在播＝预检不过，本次不触发、下次同类事件再试。影像关停（`NINEYIN_TASK_MOVIE=off`）没有演出可等，当场发 `OnMovieEnd` |
| 事件 `player:OnMovieEnd {movie}` | 任何任务影像收尾都发（客户端 m806 / 位移 / 超时；接取影像也发）。条件 `<condition kind="arg" prop="movie" op="=" value="影像号"/>` |
| 行为 `scene goto` `text=birthplace\|场景键` | 传送。排在本次行为链之后做——行为链在 taskMu 里跑，传送（`transferPlayer` 经任务刷怪作废）要再进这把锁：事件循环在跑就投给它（当前这段处理完了再做），没在跑就排在当前这段 taskMu 解锁之后、同一协程上做（`serialize.go postAfterTaskLock`）。场景键同 `gm scene`（别名 / resource / config\|resource） |
| 事件 `player:OnGuideFinish { }` | 新手引导办结：引导链尾交掉约半秒后发（官服 830.822 → 831.365）；上一场影像没收尾就等它收尾再发（`guideexit.go guideEndDue`） |

引导收尾在 `trigger_default.xml` 里是这样两条（再战江湖簇尾加了同一个 `scene goto`）：

```xml
<trigger id="guide_end" source="player:OnGuideFinish" once="false" desc="引导办结：收尾影像 472">
    <behavior kind="movie" op="play" text="472"/>
</trigger>
<trigger id="guide_end_done" source="player:OnMovieEnd" once="false" desc="收尾影像结束：固定发放 + 出图">
    <condition kind="arg" prop="movie" op="=" value="472"/>
    <behavior kind="task" op="accept" text="28111,1647"/>   <!-- 回家 → 车夫；按出生地换发 -->
    <behavior kind="relive" op="set" text="birthplace"/>
    <behavior kind="scene" op="goto" text="birthplace"/>
</trigger>
```

**后续「触发播放影像后给任务」照这个写**：一条触发器在源事件上 `movie play`，另一条
`source="player:OnMovieEnd"` 加 `movie=影像号` 的条件，行为里给任务 / 设复活点 / 传送 /
发奖都行；要连放两场，就在 `OnMovieEnd` 的那条里再写一个 `movie play`。源事件用现有的
（`OnLearnWuXue`、`OnClonePass` …），没有合适的在 `events.go` 登记一行再找发射点。

几条语义：

- **引导链尾**只有一张（`guideChainTail`：是别的引导任务的后继、自己没有后继 → 1346）；
  链根 1340 / 1339 与有后继的中间环都不算。
- **办结位** `roleState.GuideFinished`：建号种子里 1346 本来就是完成位，「1346 已交」分
  不出引导做没做完，所以单独记。人却还在新手副本里（收尾影像没放完就断了线 / 出图没
  成）＝`guideLeaveDue`：就绪收尾（`readyTail`）补发 `OnGuideFinish`。
- **两条触发器都 `once="false"`**：收尾链靠行为自身幂等（任务已在进度中不重发、复活点
  同串、传送落出生点）。缺省的 `once="true"` 会把重登补发挡在台账外——影像没放完就断线
  的话重登再也不出图。
- **引导办结事件在 taskMu 里发**（行为链里的任务接取要这把锁）；没有触发器接就留痕
  「没有触发器接 player:OnGuideFinish」，人留在副本里（没有内嵌回落，与 `guide_skip`
  同口径）。
- **已交过的引导链根不再进场自动接取**（`npcAcceptSceneGuideRoots`）：引导是一次性的，
  重登进副本时在做的链早走过根了。用例注释一直写着「已交过的不再接」，实现里没有这道
  闸——此前重登进副本会把 1340 再接一遍，任务栏多出一张走不掉的；该出图的人也不接。
- **`gm guide <who> end`**：把收尾链当场往下推，每敲一次推进一步——有影像在播就收掉它
  （它照发自己的 `OnMovieEnd`），没有就发 `OnGuideFinish`。收尾影像卡住（客户端不报
  m806）敲一次即收掉；引导没做完也照办。
- AI 玩家不支持跨场景传送，不办结（照旧留在副本里）。

### 帧

- **流程影像** `entergen.TaskMoviePlayFrame(player, movie)`：m104 [玩家, 影像号, 0]，对拍
  #12560 原字节 `1e 04 00 02 68 00 00 00 08 f3 00 00 35 2a 10 00 00 02 d8 01 00 00
  02 00 00 00 00`。与接取影像 m104 [0/0, 影像号, 4] 同消息不同形；非接取影像只有 472
  这一个样本，行为按它走。
- **收尾簇**（世界包用例逐行对拍）：CantBeAttack=0 → CantMove=0 → m107 → 回家任务接取
  簇 → 车夫任务接取簇 → 0x10 RelivePositon → 0x0C，与官服 893.703 → 893.750 同序。
- **复活点串** `rolestate.ReliveOfScene(场景, 场景号)`：首段是出生地的场景号（官服
  鸡鸣驿 4、成都 17）。此前写死 4——烟雨庄人的「回城」会被送进漠河镇场景里的烟雨庄
  坐标。成都取官服实证的 `ReliveCJ101702`（`rolestate.relivePinned`）：原规则「同场景
  节序首个」会选中写岔的 `ReliveCJ101606`（Scene 写成 city05_LuoYang，坐标是洛阳的）；
  没钉的出生地仍取节序首个（鸡鸣驿官服串的首节与之一致）。

### 与官服的差异、没做的

- **不冻结**：官服 1346 完成簇置 CantBeAttack / CantMove=1 并挂 `buf_musejuben_yindao`
  （变身 buff `buf_musejuben_bianshen` 同），影像结束摘掉。本服不冻结、不建模这两个
  buff——与接取影像的口径一致。
- **FinishFreshmanRecStr**（新手进度记录串）官服在收尾影像前更新（#12561），本服只发
  建号初值、不建模逐次更新。
- 官服 893.703 簇里的 GroupID=-1、m386、m250 / m252、buff 摘除、m529 / m521 /
  m513 "end"、m646 / m645、0x13 ×16、m681 / m708 / m405 / m758 / m346 / m254 / m251 /
  m273 / m176 等 UI 与 buff 帧不在本服建模内。
- 接取簇的形状是本服的（目标行 → 已接行 → 标记 → 通知 → m390 → 追踪列直写）。再战
  江湖线配置里两张的次序是车夫 → 回家（官服两份都是回家 → 车夫；初出茅庐线的
  `guide_end_done` 按官服序写）。
- 复活点坐标取 `location.ini` 节表值（官服串与节表有偏差：鸡鸣驿官服 693.908,… 对
  节表 584.97,…）——节表口径先发、真机对拍后校。
- 影像 472 是流程常量：任务表里没有哪一列挂它（1346 无 SubmitMovie，全表无链）。

### 配置的落点（并入资源层前不出图）

这次改的是散文件 `testdata/ini/event/trigger_default.xml`（未跟踪；资源层 `b006.rep`
里还是今天 14:11 解包前的旧版）。并入资源层之前，干净检出没有 `guide_end` /
`guide_end_done`：引导办结后不出图——办结那一刻留痕「没有触发器接
player:OnGuideFinish」，新用例报「触发器 guide_end 未登记」。并入（增量层，只收与
下层不同的文件）：

    go run ./cmd/mpq store pack testdata -prefix b

没做，等定（要不要并进现有层、层号怎么排）。并入前本仓靠散文件跑。

### 验证

- `entergen`：流程影像帧原字节对拍（#12560）。`rolestate`：复活点串三个出生地（鸡鸣驿
  4、成都 17 且取官服实证节、烟雨庄 3）与场景号缺席。
- 世界包新 12 条（`guideexit_test.go`，其中一条是六个剧本的子用例）：判据（各出生地两张、恶人谷只有车夫、洛阳
  两张都没有、链尾只有 1346）；收尾全链（m8 → m104 逐字节 → 影像结束前不出图不发
  任务 → m806 → 收尾簇逐行 → 落点 → 重入簇带回两张任务）；影像关停直接出图；超时
  兜底；位移收尾；等上一场影像收尾再放；重登补发；没办结的号就绪不发；配置缺席；
  `gm guide end`；通用件与引导无关的一条链（`OnLearnWuXue` → 影像 999 → `OnMovieEnd`
  → 给任务 → 传送）与影像号对不上不触发；`movie` / `scene` 的预检；再战江湖六个剧本
  的换发与复活点。
- 改的既有用例：再战江湖对拍（`TestGuideChoiceSkipOfficialOrder`）由鸡鸣驿一套改成
  烟雨庄一套、复活点串首段 3、传送等落地；链根进场接取补「已交过 / 该出图的不再接」。
- 变异（`go test -overlay`，不动工作区）七条全灭：影像收尾不发 `OnMovieEnd`、`task
  accept` 不换发、`scene goto` 不传送、办结事件不等在播影像、影像关停不发事件、
  复活点首段写回 4、已交链根照旧再接。
- `-race`：新用例与引导 / 触发器各组无报告；`TestTaskMovieMovementAndRepush`、
  `TestTaskMovieScheduleSwitches` 两条既有用例在 `-race` 下有报告，栈在用例自己的
  `captureFrames`（无锁）与重发定时器之间，不经过这次改的代码——既有，没动。
- 回归：世界包全量（469.5 s）红的 19 条按族与干净 HEAD 基线一致（`TestPropModify*` 9、
  `TestUseItemBatch*` 9、`TestTaskUseItemProgressViaMsg31` 1，全是缺生成物
  `testdata\lua\item\propmodify\faculty.lua`），没有新增失败；npcfeed 红的 4 条是既有
  源一致性对拍；`fsunite`、`rolestate`、`entergen`、`taskdata`、`config` 通过。
