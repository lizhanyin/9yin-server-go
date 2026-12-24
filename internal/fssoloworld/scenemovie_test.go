package fssoloworld

// scenemovie_test.go 场景影像两形（活动玩法设计书 §6.2；官服 新号记录4 §3.2
// clone062）：mode 7 不冻结（m104 [0/0, 号, 7]，选菜单 4001 那步）、mode 1 冻结
//（CantBeAttack=1 → CantMove=1 → m104 [0/0, 号, 1, 玩家]，城墙那两步）；C2S
// m806 与超时兜底两条收尾路都把冻结解掉；在途不叠播、不接的模式不起在途态。
// 帧字节沿用 taskmovie_test.go 的官服对拍面（接取形 m104 的字节序同款）。

import (
	"bytes"
	"testing"
	"time"
)

// 场景影像的两个官服影像号（clone062 借恶人谷新手场景的剧情脚本）。
const (
	sceneMovieMenu = 10260 // 选菜单 4001 的不冻结影像
	sceneMovieWall = 10261 // 城墙那步的冻结影像
)

// wantHexList 逐帧比对（不一致时连帧号一起报）。
func wantHexList(t *testing.T, got [][]byte, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("帧数 = %d, want %d:\n got %x\nwant %v", len(got), len(want), got, want)
	}
	for i, w := range want {
		if !bytes.Equal(got[i], taskHex(t, w)) {
			t.Fatalf("帧 %d 不符:\n got  %x\nwant %s", i, got[i], w)
		}
	}
}

// TestSceneMovieUnfrozenForm mode 7：只发 m8 + m104 [0/0, 10260, 7]，不冻结
// （没有 CantMove / CantBeAttack 帧）；在途态登记影像号；在途不叠播；模式不
// 接（mode 0）报错且不起在途态。
func TestSceneMovieUnfrozenForm(t *testing.T) {
	s := newNpcTestServer(t)
	pl := newTaskTestPlayer(t, 41)
	taskTestNoTimers(t)
	frames := captureFrames(t)
	var err error
	s.npcTaskLocked(pl, func() { err = s.playSceneMovie(pl, sceneMovieMenu, 7) })
	if err != nil {
		t.Fatalf("playSceneMovie(mode 7)：%v", err)
	}
	wantHexList(t, waitFrames(t, frames, 2), []string{
		"1e01000208000000", // m8
		"1e0400026800000008000000000000000002142800000207000000", // m104 [0/0, 10260, 7]
	})
	if !s.npcTaskMoviePlaying(pl) {
		t.Fatal("场景影像也该登记在途态")
	}
	// 在途不叠播。
	*frames = nil
	s.npcTaskLocked(pl, func() { err = s.playSceneMovie(pl, sceneMovieMenu, 7) })
	if err == nil || len(*frames) != 0 {
		t.Fatalf("影像在途不该叠播: err=%v frames=%x", err, *frames)
	}
	// 不接的模式：报错、不发帧、不起在途态。
	s.npcTaskLocked(pl, func() { s.npcTaskMovieEnd(pl, "测试") })
	*frames = nil
	s.npcTaskLocked(pl, func() { err = s.playSceneMovie(pl, sceneMovieMenu, 0) })
	if err == nil || len(*frames) != 0 || s.npcTaskMoviePlaying(pl) {
		t.Fatalf("mode 0 不该受理: err=%v frames=%x playing=%v", err, *frames, s.npcTaskMoviePlaying(pl))
	}
}

// TestSceneMovieFrozenForm mode 1：CantBeAttack=1 → CantMove=1 → m8 → m104
// [0/0, 10261, 1, 玩家]（官服 §3.2 城墙那步的字节序）；C2S m806 [10261] 收尾
// 解冻（CantBeAttack=0 → CantMove=0 → m107），在途态清。
func TestSceneMovieFrozenForm(t *testing.T) {
	s := newNpcTestServer(t)
	pl := newTaskTestPlayer(t, 42)
	taskTestNoTimers(t)
	frames := captureFrames(t)
	var err error
	s.npcTaskLocked(pl, func() { err = s.playSceneMovie(pl, sceneMovieWall, 1) })
	if err != nil {
		t.Fatalf("playSceneMovie(mode 1)：%v", err)
	}
	wantHexList(t, waitFrames(t, frames, 4), []string{
		"1000f30000352a1000000100cd0001", // CantBeAttack=1
		"1000f30000352a1000000100cb0001", // CantMove=1
		"1e01000208000000",               // m8
		"1e050002680000000800000000000000000215280000020100000008f30000352a100000", // m104 [0/0, 10261, 1, 玩家]
	})
	// C2S m806：收尾解冻。
	*frames = nil
	s.handleMovieMsg(pl, customMsg(806, customInt(sceneMovieWall)), 806)
	wantHexList(t, waitFrames(t, frames, 3), []string{
		"1000f30000352a1000000100cd0000", // CantBeAttack=0
		"1000f30000352a1000000100cb0000", // CantMove=0
		"1e0100026b000000",               // m107
	})
	if s.npcTaskMoviePlaying(pl) {
		t.Fatal("结束上报后影像应不在途")
	}
	// 没在途的结束上报：静默。
	*frames = nil
	s.handleMovieMsg(pl, customMsg(806, customInt(sceneMovieWall)), 806)
	if len(*frames) != 0 {
		t.Fatalf("无在途影像不应回帧: %x", *frames)
	}
}

// TestSceneMovieTimeoutUnfreezes 客户端一直不上报结束：超时兜底自动收尾，冻
// 结两帧同样被解掉（标志复位 + m107），在途态清除。
func TestSceneMovieTimeoutUnfreezes(t *testing.T) {
	s := newNpcTestServer(t)
	taskTestNoTimers(t)
	restore := npcTaskMovieTimeout
	npcTaskMovieTimeout = 30 * time.Millisecond
	t.Cleanup(func() { npcTaskMovieTimeout = restore })
	pl := newTaskTestPlayer(t, 43)
	var err error
	s.npcTaskLocked(pl, func() { err = s.playSceneMovie(pl, sceneMovieWall, 1) })
	if err != nil {
		t.Fatalf("playSceneMovie(mode 1)：%v", err)
	}
	frames := captureFrames(t)
	deadline := time.Now().Add(3 * time.Second)
	for s.npcTaskMoviePlaying(pl) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if s.npcTaskMoviePlaying(pl) {
		t.Fatal("场景影像超时后应自动收尾")
	}
	wantHexList(t, *frames, []string{
		"1000f30000352a1000000100cd0000", // CantBeAttack=0
		"1000f30000352a1000000100cb0000", // CantMove=0
		"1e0100026b000000",               // m107
	})
}
