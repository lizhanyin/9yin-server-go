package fssoloworld

// luasaymovie_test.go Lua 面的两处接线（活动玩法设计书 §6.3；官服 新号记录4 §3.2 / §2.5）：
// nx_speech → m43 二值形 [对象, 文案键]（看得见它的人收）；nx_beigin_movie 的 mode 7 / 1 →
// 副本菜单播的两种形（luaDefer 推到 Lua 调用之外、在任务锁里起 playSceneMovie）。

import (
	"fmt"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/script"
)

func TestLuaSpeechAndSceneMovie(t *testing.T) {
	f := withEscort(t)
	s := f.s
	w := &combatWorld{s: s}
	spawn, err := escortSpawnFromTemplate("x", nil, 0, 430, 0.8, 631)
	if err != nil {
		t.Fatal(err)
	}
	if spawn, err = s.spawnSceneObject(f.pl, spawn); err != nil {
		t.Fatal(err)
	}
	boss := s.fighterFor(companionScene, spawn)
	objText := fmt.Sprintf("%X/%X", spawn.ObjectID, spawn.OwnerID)
	f.take()

	// nx_speech：二值形，给看得见它的人。
	if !w.NpcSay(npcHandle(boss), "talk_special_244053") {
		t.Fatal("喊话该成功")
	}
	actOrder(t, f.take(), "m43("+objText+",talk_special_244053)")
	if w.NpcSay(npcHandle(boss), "") || w.NpcSay(script.Handle{Kind: script.KindNPC, ID: 1 << 40}, "x") {
		t.Fatal("空文案 / 不在場的 NPC 不该发")
	}

	// nx_beigin_movie(self, npc, 号, 7)：不冻结形。
	if !w.BeginMovie(playerHandle(f.pl), npcHandle(boss), sceneMovieMenu, 7) {
		t.Fatal("mode 7 该受理")
	}
	waitTaskMovie(t, f.pl)
	actOrder(t, f.take(), "m8()", "m104(0/0,10260,7)")
	s.handleMovieMsg(f.pl, customMsg(806, customInt(sceneMovieMenu)), 806)
	f.take()

	// nx_beigin_movie(self, npc, 号, 1)：冻结形，带玩家对象。
	if !w.BeginMovie(playerHandle(f.pl), npcHandle(boss), sceneMovieWall, 1) {
		t.Fatal("mode 1 该受理")
	}
	waitTaskMovie(t, f.pl)
	id := f.pl.wireIdent()
	actOrder(t, f.take(), "p205=1", "p203=1", "m8()",
		fmt.Sprintf("m104(0/0,10261,1,%X/%X)", id.objectID, id.ownerID))
	// 省略 mode（或别的值）仍是流程影像 m104 [0/0, 号, 4]（taskmovie 自己的用例管那条路）。
	s.handleMovieMsg(f.pl, customMsg(806, customInt(sceneMovieWall)), 806)
	if !w.BeginMovie(playerHandle(f.pl), npcHandle(boss), 472, 0) {
		t.Fatal("省略 mode 该按流程影像受理")
	}
	waitTaskMovie(t, f.pl)
	actOrder(t, f.take(), "m8()", "m104(0/0,472,4)")
}

// waitTaskMovie 等 luaDefer 推迟的那一次调用把影像起起来。
func waitTaskMovie(t *testing.T, pl *Player) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); pl.taskMovie == nil; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("影像没起")
		}
	}
}
