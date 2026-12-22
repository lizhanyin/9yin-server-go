package fssoloworld

// npcgone.go 剧情摘人：场景剧本（m198，1344 学轻功后的「赵子亟轻功指导」）一开始，把同位的
// NPC 从玩家眼前摘掉。
//
// 官服对这几只 NPC（赵子亟五份同位拷贝 funnpcborn003033 / 037 / 040 / 044 / 045，「完整引导-女」
// 对象号 35000197、35000057、35000066、3500006B、35000070）全程只有建档帧：接 1344 时五份
// 一起建（406.1 秒 #7368–7374）、576 记满约两秒后只重发 003033（447.2 秒 #8007）、接 1597 /
// 1345 后约 1.5 秒五份一起重发（625.9 秒 #10633–10641、633.0 秒 #10811–10819）。没有注销帧、
// 属性帧、多对象属性帧，没有 m209 11/12（客户端按配置号藏 / 放 NPC 的消息），也没有
// Task_Hide_Rec 的行——原位是客户端剧本自己摘掉的（用户 2026-12-22 真机：官服触发跳房后
// 原位没有）。
//
// 本服客户端收到同一条 m198 原位还在，所以由服务端显式摘：发 0x0E、视口簿记里划掉、记进
// Player.npcGone（视口对账不再把它加回来），官服重发建档帧的那些时点再回来——576 记满两秒
// 后 003033（taskgather.go）、之后每接一张任务把还摘着的加回来（taskrecord.go 接取簇）。
// 重发一律先删后加：客户端对它还持有的对象重发建档帧会叠一份（2026-11-28 真机「接任务后
// 原位出现多个 NPC」，taskmovie.go npcTaskMovieRepush；2026-12-22 真机「捡完书下来，两个」）。

import (
	"slices"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

// npcGoneListed 配置号在名单里（不分大小写）。
func npcGoneListed(configIDs []string, configID string) bool {
	for _, id := range configIDs {
		if strings.EqualFold(strings.TrimSpace(id), configID) {
			return true
		}
	}
	return false
}

// npcGoneTake 把玩家眼前配置号命中的 NPC 摘掉：只摘视口簿记里有的。返回注销帧（调用方排进
// 自己的下发）与摘掉的对象号。调用方持 taskMu。
func (s *Server) npcGoneTake(pl *Player, configIDs []string) ([][]byte, []uint32) {
	if len(configIDs) == 0 {
		return nil, nil
	}
	pl.npcMu.Lock()
	scene, visible := pl.npcScene, pl.npcVisible
	pl.npcMu.Unlock()
	if scene == "" || visible == nil {
		return nil, nil
	}
	catalog := s.sceneNPCCatalog(scene)
	var take []npcfeed.Spawn
	for _, spawn := range catalog.spawns {
		if visible[spawn.ObjectID] && npcGoneListed(configIDs, spawn.ConfigID) {
			take = append(take, spawn)
		}
	}
	if len(take) == 0 {
		return nil, nil
	}
	frames := make([][]byte, 0, len(take))
	ids := make([]uint32, 0, len(take))
	pl.npcMu.Lock()
	for _, spawn := range take {
		frames = append(frames, entergen.SceneRemoveObjectFrame(spawn.ObjectID, catalog.ownerOf(spawn.ObjectID)))
		ids = append(ids, spawn.ObjectID)
		delete(pl.npcVisible, spawn.ObjectID)
		delete(pl.taskMarks, spawn.ObjectID) // 加回来时任务标记重发
		if pl.npcGone == nil {
			pl.npcGone = make(map[uint32]bool)
		}
		pl.npcGone[spawn.ObjectID] = true
	}
	pl.npcMu.Unlock()
	s.trace("npc task: 剧情摘人 %d 只 client=%d", len(take), pl.Conn1)
	return frames, ids
}

// npcGoneClearSelectFrames 摘掉的正是玩家选中的那只时清选中：LastObject / AutoSelectObject 置空两帧
// （官服 #7701–7702——那之前客户端自己发了 m431 [空对象]，服务端照回；本服的对话在选中帧之前就
// 收了，客户端不发这一条，选中就一直挂在被摘掉的 NPC 上）。调用方持 taskMu。
func (s *Server) npcGoneClearSelectFrames(pl *Player, taken []uint32) [][]byte {
	pl.combat.mu.Lock()
	selected := uint32(pl.combat.selected) // 低位＝对象号（handleNPCSelectTarget 的记法）
	pl.combat.mu.Unlock()
	if selected == 0 || !slices.Contains(taken, selected) {
		return nil
	}
	ident := pl.wireIdent().orFixed()
	var frames [][]byte
	for _, name := range []string{"LastObject", "AutoSelectObject"} {
		frame, err := entergen.ObjectPropertyFrame(ident.objectID, ident.ownerID, 0, []entergen.IndexedProperty{
			entergen.NamedProperty(name, entergen.ObjectValue(0, 0)),
		})
		if err != nil {
			s.trace("npc task: 剧情摘人清选中：%s 帧编码失败 client=%d: %v", name, pl.Conn1, err)
			return nil
		}
		frames = append(frames, frame)
	}
	pl.combat.mu.Lock()
	pl.combat.selected = 0
	pl.combat.mu.Unlock()
	return frames
}

// npcGoneRespawnFrames 把摘掉的 NPC 重新物化，返回「先删后加」的帧（0x0E ＋ 建档帧），调用方
// 排进自己的下发。configIDs 非 nil＝指名的配置号（摘没摘过都重发——官服 576 记满后重发
// 003033 的建档帧是这一种）；nil＝只重发还摘着的。不在视口里的只去掉「摘掉」标记，由视口
// 对账加回。调用方持 taskMu。
func (s *Server) npcGoneRespawnFrames(pl *Player, configIDs []string) [][]byte {
	pl.npcMu.Lock()
	scene, visible, gone := pl.npcScene, pl.npcVisible, pl.npcGone
	pl.npcMu.Unlock()
	if scene == "" || visible == nil || configIDs == nil && len(gone) == 0 {
		return nil
	}
	catalog := s.sceneNPCCatalog(scene)
	all := configIDs == nil
	named := map[uint32]bool{} // 指名配置号的全部摆放（含不在视口里的）
	for _, spawn := range catalog.spawns {
		if !all && npcGoneListed(configIDs, spawn.ConfigID) {
			named[spawn.ObjectID] = true
		}
	}
	var spawns []npcfeed.Spawn
	for _, spawn := range s.sceneNPCSpawns(catalog.dir, pl.roleState.Position) {
		if all && !gone[spawn.ObjectID] || !all && !named[spawn.ObjectID] {
			continue // 不指名只发摘着的；指名的摘没摘过都发
		}
		spawns = append(spawns, spawn)
	}
	frames := make([][]byte, 0, len(spawns)*2)
	for _, spawn := range spawns {
		frames = append(frames, entergen.SceneRemoveObjectFrame(spawn.ObjectID, catalog.ownerOf(spawn.ObjectID)))
	}
	created, err := npcfeed.Frames(spawns, npcForm())
	if err != nil {
		s.trace("npc task: 摘掉的 NPC 加回时建档帧编码失败 client=%d: %v", pl.Conn1, err)
		return nil
	}
	frames = append(frames, created...)
	pl.npcMu.Lock()
	for _, spawn := range spawns {
		pl.npcVisible[spawn.ObjectID] = true // 任务标记缓存摘的时候就清了（npcGoneTake），紧随的刷新会补发
	}
	for id := range pl.npcGone {
		if all || named[id] {
			delete(pl.npcGone, id)
		}
	}
	pl.npcMu.Unlock()
	if len(spawns) > 0 {
		s.trace("npc task: 摘掉的 NPC 加回 %d 只 client=%d", len(spawns), pl.Conn1)
	}
	return frames
}

// rematerializeNPC 把玩家当前视口里一只 NPC 先删后加地重发一遍（对象号不变；官服 576 记满
// 约两秒后重发 003033 的建档帧）。不在视口里的不发。定时器协程上跑，自己拿 taskMu。
func (s *Server) rematerializeNPC(pl *Player, scene, configID string) {
	if !taskHookReady(pl) {
		return
	}
	s.npcTaskLocked(pl, func() {
		pl.npcMu.Lock()
		cur := pl.npcScene
		pl.npcMu.Unlock()
		if cur != scene {
			return
		}
		frames := s.npcGoneRespawnFrames(pl, []string{configID})
		if len(frames) == 0 {
			return
		}
		s.sendFrames(pl, frames)
		out := s.taskFrameSink(pl)
		s.npcTaskMarkFrames(pl, out)
		s.sendTaskFrames(pl, out)
	})
}
