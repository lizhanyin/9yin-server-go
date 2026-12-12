package script

// join_test.go nx_join_school(player, 门派代码)：经 TaskHost.JoinSchool 落到宿主（官服
// lua/task/task_baishi.lua 的 Task_After_Complete 就是这么调的）；没有这个能力面的
// 世界按失败返回、留痕一次。

import (
	"slices"
	"testing"
)

// schoolHost 带 TaskHost 的假世界：只记 nx_join_school 的调用，其余任务流都不做。
type schoolHost struct {
	fakeWorld
	joined []joinCall
}

type joinCall struct {
	self   Handle
	school string
}

func (h *schoolHost) AcceptTask(Handle, int) bool             { return false }
func (h *schoolHost) AutoSubmitTask(Handle, int) bool         { return false }
func (h *schoolHost) TestAcceptTask(Handle, int) bool         { return false }
func (h *schoolHost) IsDoingTask(Handle, int) bool            { return false }
func (h *schoolHost) CompletedTaskTimes(Handle, int) int      { return 0 }
func (h *schoolHost) RefreshTaskFlag(Handle) bool             { return false }
func (h *schoolHost) TestRecordFlag(Handle, string, int) bool { return false }
func (h *schoolHost) SetRecordFlag(Handle, string, int) bool  { return false }
func (h *schoolHost) TriggerTask(Handle, int) bool            { return false }
func (h *schoolHost) JoinSchool(self Handle, school string) bool {
	h.joined = append(h.joined, joinCall{self, school})
	return true
}

func TestJoinSchool(t *testing.T) {
	const script = `
		function join(player, school) return nx_join_school(player, school) end
	`
	world := &schoolHost{fakeWorld: fakeWorld{objects: map[Handle]*fakeObject{}}}
	vm := newTestVM(t, world, map[string]string{"task/join.lua": script})
	player := world.add(KindPlayer, nil)
	for _, school := range []string{" school_shaolin ", "school_wudang"} {
		out, ok, err := vm.Call("task/join", "join", Ref(player), String(school))
		if err != nil || !ok || len(out) != 1 || !out[0].Flag {
			t.Fatalf("nx_join_school(player, %q) = %+v, %t, %v", school, out, ok, err)
		}
	}
	want := []joinCall{{player, "school_shaolin"}, {player, "school_wudang"}}
	if !slices.Equal(world.joined, want) {
		t.Fatalf("宿主收到 = %+v, want %+v（代码前后空白修掉）", world.joined, want)
	}
	// 没有这个能力面的世界：按失败返回、留痕一次，脚本不中断。
	bare := &fakeWorld{objects: map[Handle]*fakeObject{}}
	bareVM := newTestVM(t, bare, map[string]string{"task/join.lua": script})
	out, ok, err := bareVM.Call("task/join", "join", Ref(bare.add(KindPlayer, nil)), String("school_shaolin"))
	if err != nil || !ok || len(out) != 1 || out[0].Flag {
		t.Fatalf("能力缺席应按失败返回：%+v, %t, %v", out, ok, err)
	}
	if !bareVM.once["absent:TaskHost:nx_join_school"] {
		t.Fatal("能力缺席应留痕一次")
	}
}
