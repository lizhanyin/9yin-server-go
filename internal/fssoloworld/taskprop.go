package fssoloworld

// taskprop.go 任务脚本步的场景物件（2026-12-19）：猎杀行的目标不是真怪、写的是 cantsuccess
//（猎杀表全表只有 1343 的 523「灭火」一行这么写）——这一步靠在场景物件旁边用一件物品办成。
// 此前这种步骤一律算「刷不出」：整步占位推进（领完水桶 1.5 秒就翻到下一步），燃烧的房子
// 从没物化过，水桶用了也是零应答——用户真机「第二阶段的灭火任务无法进行，没有燃烧的房屋」。
//
// 官服（完整引导-女，tmp/spawn59635/off_girl_all.txt）：
//
//	办成        368.704 C2S m31 [125,3,1]（满水桶 useitem_museborn_2；功能包 1503＝读条
//	            1000ms、动作 interact020b，走通用使用链）→ #6485 m25 → 行上锁 → State
//	            stand → interact020b → 读完 State="" → 行解锁 → #6500 m1 [2,
//	            "museborn_succdelfire"]（「恭喜您成功扑灭房子上的一处火焰！」）→ 0x13 记录格
//	            ×3 → #6505 m1 [2,"Borninfo_1343_31"]（「敌人头目韩枫在村口出现，杀死他！」）
//	            → #6506 m371 [voice_pofang_help] → 下一行 flags → NPC 标记 → m24 task_ok
//	            → m18 [3042]（上一步发水桶的 NPC；没有 m8）→ #6525 / #6526 0x0E 撤触发器与
//	            房子 → 402.06 韩枫 bossborn003002 建档。水桶不扣（全包没有这一行的 0x19）。
//	物化帧      #6407：摆点 (104.0,16.1,-126.5)、朝向 1.84、缩放 0.75、CantBeAttack=1、
//	            CollideRadius=0.375，BufferInfo1="2B3,…,0,0,0"＝火焰 buff buf_clone003_huoyan2
//	            （静态号 691）；触发器 museborn_ydtx_8a（摆点 (103.2,16.1,-121.9)；追踪文案
//	            hunterinfo_523「在熊熊燃烧的火焰附近使用背包中的满水桶浇灭房顶上的火」的
//	            链接点 (103,12,-121) 就在它圆心）。
//	拒          没抓到样本。文案表里有官服这一族提示（systeminfo.idres museborn_*）。办不成
//	            （这一步没在做 / 物件不在场上 / 人不在触发器里）只回一条，与办成那条同形
//	            （m1 [2, 键]）、不读条不扣件：museborn_nofireinrange「您附近没有熊熊燃烧的
//	            火焰，请靠近火焰使用水桶！」。官服脚本按「附近有没有烧着的房子」判（抓包里的
//	            用法不带任务步骤）：火灭了再用、水桶到手早了都是这一句。museborn_wrongplace
//	            「只有在暮色初章场景才能使用！」是别的场景用的，这里分不出、也不用。
//
// 物件什么时候在场上（用户 2026-12-20 口径「没做完就下线，任务作废、需重新接；但房子的燃烧
// 状态在未完成任务时应该一直在」）：不跟当前步走——任务轮得到它（前置闸放行）且没交就烧着，
// 接了在做、作废待重置、还没接都算；这一轮 523 记满（火灭了）就撤，之后切图 / 重登不再出。
// 官服是 523 成为当前步才物化（#6407）、记满那一拍撤（#6525 / #6526）——本服把它提前到
//「轮得到就在场」，记满撤的那一拍与官服同序（先撤房子、后刷韩枫）。物件挂在玩家身上
//（Player.taskProps），对账点同任务刷怪（taskspawn.go taskSpawnSync 开头）；刷怪会话不管
// 它，这一步成为当前步时才拿它的触发器圆判「人在不在火旁」。
//
// 物化帧：本服 NPC 走 0x28 建档（npcfeed），官服那一条压缩批里的碰撞体 / 不可攻击 / 火焰
// buff / 缩放紧跟在建档之后用一帧 0x2D 补（RotatePara 不动——0x28 里它的动态形曾让 NPC
// 全不显示，见 frame.go）。触发器那一行（灭火圈 museborn_ydtx_8a）本身也物化：跟在房子后头
// 进场、与房子同批撤（官服 #6407 / #6525；taskmarks.go）。
// 下线：灭火这一步在做而物件在场＝这一场开过打，照 taskreset.go 作废（任务要在接取 NPC
// 重接）；物件本身随运行时对象清、重登对账再刷出来（任务没交，照旧烧着）。刷不出来（分不到
// 对象号）留痕、下一次对账再试；这一步在水桶那头办不成，回占位推进。

import (
	"fmt"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// taskPropStep 一个脚本步：键＝猎杀行号（Step.Index）。官服只有 1343 的 523 一个样本。
type taskPropStep struct {
	task int    // 这一步所在的任务
	prop string // 场景物件（摆放行配置号）
	// buff / buffStatic 物件身上的 buff：buff_new 的 ConfigID，与官服物化帧里的静态号
	//（buff 目录缺席 / 查不到时用它）。
	buff       string
	buffStatic uint32
	item       string // 办成这一步的物品
	done       string // 办成时的横幅 m1 [2, 键]
	deny       string // 办不成时的横幅 m1 [2, 键]（附近没有烧着的火）
}

var taskPropSteps = map[int]taskPropStep{
	523: {
		task:       1343,
		prop:       "Npcborn003101",        // 燃烧的房子（attacknpc_creator.xml，desc="燃烧的房子"）
		buff:       "buf_clone003_huoyan2", // 火焰：官服 BufferInfo1="2B3,<房子>,<own>,0,0,0"
		buffStatic: 0x2B3,
		item:       "useitem_museborn_2", // 水桶(满)：上一步 575 的步骤奖励
		done:       "museborn_succdelfire",
		deny:       "museborn_nofireinrange",
	},
}

// taskPropStepOfItem 用这件物品办成的脚本步：猎杀行号与表项（一件物品只对应一步；没有
// 返回 false）。
func taskPropStepOfItem(configID string) (int, taskPropStep, bool) {
	for index, script := range taskPropSteps {
		if strings.EqualFold(script.item, configID) {
			return index, script, true
		}
	}
	return 0, taskPropStep{}, false
}

// taskPropStepOf 任务里猎杀行号为 index 的那一步：步骤表里的序号与步骤数据。
func taskPropStepOf(task taskdata.Task, index int) (k int, step taskdata.Step, ok bool) {
	for k, step = range task.Steps {
		if step.Index == index {
			return k, step, true
		}
	}
	return 0, taskdata.Step{}, false
}

// taskPropRow 物件在 scene 摆放表里的那一行（没有返回 false）。
func (s *Server) taskPropRow(scene string, index int, script taskPropStep) (npcfeed.Spawn, bool) {
	for _, ts := range s.sceneNPCCatalog(scene).taskSpawnsFor(index) {
		if ts.StepType == npcfeed.TaskSubTypeHunter && strings.EqualFold(ts.ConfigID, script.prop) {
			return ts.Spawn, true
		}
	}
	return npcfeed.Spawn{}, false
}

// taskPropBaseCollide 物件的碰撞体底数（米）：官服燃烧的房子缩放 0.75、CollideRadius 0.375。
const taskPropBaseCollide = 0.5

// taskSpawnProp 刷怪方案里脚本步的那一件：物件那一行的摆放与 buff 静态号（对象号未定）。
// 方案只拿它认「这是脚本步」；物件本身由 taskPropSync 挂在玩家身上，不随会话刷。
type taskSpawnProp struct {
	spawn npcfeed.Spawn
	buff  uint32
}

// taskPropBuffStatic 物件身上 buff 的静态号：buff 目录里有这一号就取表的，目录缺席 / 查不到
// 用官服帧里的号。
func (s *Server) taskPropBuffStatic(script taskPropStep) uint32 {
	if catalog := s.buffCatalogOf(); catalog != nil {
		if static, ok := catalog.Static(script.buff); ok && static.StaticData > 0 {
			return uint32(static.StaticData)
		}
	}
	return script.buffStatic
}

// ---- 在场对账 ----

// taskPropWanted 物件这一刻该不该在场上（调用方持 taskMu）：任务没交、轮得到它就在；接着
// 做的这一轮这一步记满了（火灭了）就不在。
func (s *Server) taskPropWanted(pl *Player, index int, script taskPropStep) bool {
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		return false
	}
	task, inCatalog := catalog.TaskByID(script.task)
	k, step, hasStep := taskPropStepOf(task, index)
	if !inCatalog || !hasStep || !task.IsGuide || !taskSpawnWants(task) || pl.taskCompletedContains(uint32(script.task)) {
		return false
	}
	track := pl.roleState.TaskTrackOf(uint32(script.task))
	if track == nil {
		return s.npcTaskAcceptable(pl, catalog, task) // 作废待重置 / 还没接：轮得到它就烧着
	}
	return k >= len(track.Cur) || track.Cur[k] < npcTaskStepMax(step)
}

// taskPropOnField 物件在不在玩家的场上。
func (s *Server) taskPropOnField(pl *Player, index int) bool {
	id := pl.taskProps[index]
	if id == 0 {
		return false
	}
	_, ok := s.dynamic.spawnOf(playerScene(pl), id)
	return ok
}

// taskPropSync 脚本步物件的对账（taskSpawnSync 开头；调用方持 taskMu、在事件循环上）：不该
// 在场的发 0x0E 注销，该在场的刷在摆点上。排在步骤怪之前——523 记满那一拍先撤房子、后刷
// 韩枫（官服 #6525 / #6526 → #6551）。任务影像在播不刷（官服的怪是影像结束后才刷的；影像
// 收尾会对账），已经在场的不动。
func (s *Server) taskPropSync(pl *Player, scene string) {
	if pl.taskProps == nil {
		pl.taskProps = map[int]uint32{}
	}
	entered := scene != "" && s.npcEntered(pl)
	for index, script := range taskPropSteps {
		want, on := s.taskPropWanted(pl, index, script), s.taskPropOnField(pl, index)
		switch {
		case !want && on:
			s.releaseDynamic(pl.taskProps[index], true)
			delete(pl.taskProps, index)
			s.taskPropMarkRelease(pl, index) // 灭火圈与房子同批撤（官服 #6525 / #6526；taskmarks.go）
		case want && !on && entered && pl.taskMovie == nil:
			s.taskPropSpawn(pl, index, script)
		}
	}
}

// taskPropSpawn 物件进场：刷在摆点上（一次性动态对象，只对本人物化），紧跟一帧 0x2D 带官服
// 物化帧里的碰撞体 / 不可攻击 / buff / 缩放。刷不出来留痕，下一次对账再试。
func (s *Server) taskPropSpawn(pl *Player, index int, script taskPropStep) {
	scene := playerScene(pl)
	spawn, ok := s.taskPropRow(scene, index, script)
	if !ok {
		return
	}
	spawn.Once = true
	// 摆放行出自怪物档（Monster 置位、带警戒 / 追击范围）：物件不打人不挨打，这些一律摘掉。
	spawn.Monster, spawn.Aggressive, spawn.Wake, spawn.Chase, spawn.Refresh = false, false, 0, 0, 0
	id, err := s.taskSpawnOne(pl, spawn)
	if err != nil {
		s.trace("task spawn: 任务 %d 步骤 %d 生成物件 %s 失败 client=%d: %v", script.task, index, spawn.ConfigID, pl.Conn1, err)
		return
	}
	pl.taskProps[index] = id
	spawn, _ = s.dynamic.spawnOf(scene, id) // 对象号 / 拥有者号已定
	frame, err := entergen.ServerAllPropFrame([]entergen.AllPropEntry{{
		ObjectID: spawn.ObjectID, OwnerID: spawn.OwnerID, Props: taskPropSpawnProps(s.taskPropBuffStatic(script), spawn),
	}})
	switch {
	case err != nil:
		s.trace("task spawn: 物件 %s 的属性帧编码失败 client=%d: %v", spawn.ConfigID, pl.Conn1, err)
	case frame != nil:
		s.sendToClient(pl, frame)
	}
	if pl.taskPropMarks == nil {
		pl.taskPropMarks = map[int][]uint32{}
	}
	// 灭火圈（触发器那一行本身）跟在房子后头进场（官服 #6407 同批：房子在前）。
	pl.taskPropMarks[index] = s.taskMarksSpawn(pl, index, scene, s.taskPropMarkRows(scene, index, script))
	s.trace("task spawn: 任务 %d 步骤 %d 物件 %s 进场 client=%d", script.task, index, spawn.ConfigID, pl.Conn1)
}

// taskPropSpawnProps 物件进场后补的属性（官服 #6407 那一条里的几项，序同官服）：碰撞体、
// 不可攻击、buff 槽串、等级、缩放。spawn 是登记后的那一份（对象号已定）。
func taskPropSpawnProps(buff uint32, spawn npcfeed.Spawn) []entergen.IndexedProperty {
	scale := spawn.Scale
	extent := scale[0]
	for _, v := range scale[1:] {
		if v > extent {
			extent = v
		}
	}
	if extent <= 0 {
		extent = 1
	}
	return []entergen.IndexedProperty{
		entergen.NamedProperty("CollideRadius", entergen.Float32Value(taskPropBaseCollide*extent)),
		entergen.NamedProperty("CantBeAttack", entergen.ByteValue(1)),
		entergen.NamedProperty("BufferInfo1", entergen.StringValue(fmt.Sprintf("%X,%X,%X,0,0,0",
			buff, spawn.ObjectID, spawn.OwnerID))),
		entergen.NamedProperty("Level", entergen.ByteValue(1)),
		entergen.NamedProperty("Scale", entergen.StringValue(fmt.Sprintf("%.3f,%.3f,%.3f", scale[0], scale[1], scale[2]))),
	}
}

// ---- 物品使用 ----

// taskPropUse 一次脚本步物品使用的受理产物：办成哪一个任务的哪一步（script＝那一步的
// 表项，落定时发它的办成横幅）。
type taskPropUse struct {
	taskID uint32
	step   int
	script taskPropStep
}

// taskPropUseLocked 这件物品此刻办不办得成猎杀行 stepIndex 的脚本步：已接任务的当前步就是
// 这一步、物件在场上、人站在这一步的触发器里才办得成。调用方持 taskMu。
func (s *Server) taskPropUseLocked(pl *Player, stepIndex int) (taskID uint32, step taskdata.Step, ok bool) {
	if pl.bot != nil || len(pl.roleState.TaskTracks) == 0 {
		return 0, taskdata.Step{}, false
	}
	catalog := s.npcTaskCatalogOf()
	for _, id := range taskTrackIDs(pl) {
		task, track, cur, current := npcTaskCurrent(catalog, pl, id)
		if !current || cur.Subtype != taskdata.StepHunter || cur.Index != stepIndex || npcTaskStepDone(track, cur) {
			continue
		}
		if !s.taskPropOnField(pl, stepIndex) {
			return 0, taskdata.Step{}, false
		}
		plan, _ := s.taskSpawnPlanOf(playerScene(pl), task, cur)
		return id, cur, taskSpawnTriggerAt(plan.triggers, pl.roleState.Position) >= 0
	}
	return 0, taskdata.Step{}, false
}

// planTaskPropUse 脚本步物品的使用预检：办得成立刻成立（读条 / 效果帧都由通用使用链出，
// 落定在 taskPropUseFrames）；办不成带着提示键拒收（不读条不扣件）。不是脚本步的物品返回
// false、交给别的效果面。
func (s *Server) planTaskPropUse(pl *Player, configID string) (itemUsePlan, bool) {
	index, script, ok := taskPropStepOfItem(configID)
	if !ok || !taskHookReady(pl) {
		return itemUsePlan{}, false
	}
	pl.taskMu.Lock()
	taskID, step, usable := s.taskPropUseLocked(pl, index)
	pl.taskMu.Unlock()
	if !usable {
		return itemUsePlan{deny: script.deny, denyCenter: true}, false
	}
	return itemUsePlan{prop: &taskPropUse{taskID: taskID, step: step.Index, script: script}}, true
}

// taskPropUseFrames 脚本步物品落定的帧（带读条的在读条结束段、瞬时的在效果段）：横幅 →
// 记进度（一步完成簇：记录格 → 步骤提示 → NPC 标记 → task_ok → m18 [上一步的 NPC]）→ 段尾
// 对账撤掉物件、刷下一步的怪。读条期间这一步已经过了 / 物件没了 / 人离开了触发器 → 作废
// （什么都不发，读条收尾三帧照发）。不扣件。
func (s *Server) taskPropUseFrames(pl *Player, use *taskPropUse) [][]byte {
	pl.taskMu.Lock()
	taskID, step, ok := s.taskPropUseLocked(pl, use.step)
	pl.taskMu.Unlock()
	if !ok || taskID != use.taskID {
		s.trace("item use: %s 落定时任务 %d 步骤 %d 已办不成，本次使用作废 client=%d",
			use.script.item, use.taskID, use.step, pl.Conn1)
		return nil
	}
	var home entergen.Identity
	if task, found := s.npcTaskCatalogOf().TaskByID(int(taskID)); found {
		home = s.npcTaskPropHome(pl, task, step.Index)
	}
	return s.collectFrames(pl, func() {
		s.trace("item use: %s 办成任务 %d 步骤 %d（%s）client=%d", use.script.item, taskID, step.Index, step.TrackInfo, pl.Conn1)
		if frame, err := entergen.TaskBorninfoFrame(use.script.done); err != nil {
			s.trace("item use: 横幅 %s 帧编码失败: %v", use.script.done, err)
		} else {
			s.sendToClient(pl, frame)
		}
		s.npcTaskLocked(pl, func() { s.npcTaskStepDone(pl, taskID, npcTaskStepTail{npc: home}) })
	})
}

// npcTaskPropHome 脚本步记满时 m18 [NPC,""] 的对象：官服 523 是 funnpcborn003042——本任务
// 往前第一个目标 NPC 在场上的交互 / 剧情节（上一步 575 发水桶的那个）。没有＝零值（不发 m18）。
func (s *Server) npcTaskPropHome(pl *Player, task taskdata.Task, step int) entergen.Identity {
	for i := len(task.Steps) - 1; i >= 0; i-- {
		if task.Steps[i].Index != step {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			if npcTaskStepAtNpc(task.Steps[j], task.Steps[j].Key) {
				return npcTaskSpawnIdentity(s.npcTaskSpawnOf(pl, task.Steps[j].Key))
			}
		}
		return entergen.Identity{}
	}
	return entergen.Identity{}
}
