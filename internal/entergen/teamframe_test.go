package entergen

// teamframe_test.go 组队帧族单元面（docs\official\组队系统官服抓包定版.md 钉的
// 官服形状）：rec91 行十三列、0x14 卸表 12B、提示键映射、m396 键值对。

import (
	"encoding/binary"
	"slices"
	"strings"
	"testing"
)

// TestTeamRecRowCells 官服建队行形：十三列、c4=1、其余零值。
func TestTeamRecRowCells(t *testing.T) {
	cells := TeamRecRowCells("徐傠囃辭睼")
	if len(cells) != 13 {
		t.Fatalf("十三列: %d", len(cells))
	}
	if cells[0].Text == nil || *cells[0].Text != "徐傠囃辭睼" {
		t.Errorf("c0 队长名: %v", cells[0].Text)
	}
	if got := *cells[4].Byte; got != 1 {
		t.Errorf("c4 TEAMWORK 应 1: %d", got)
	}
	for i, col := range []int{2, 3, 7, 8} {
		if *cells[col].Byte != 0 {
			t.Errorf("c%d 应 0", i)
		}
	}
}

// TestTeamRecUnmountFrame 0x14 sub=0 12 字节官服形（对照抓包帧 #204）。
func TestTeamRecUnmountFrame(t *testing.T) {
	frame := TeamRecUnmountFrame(0x0e04d766, 0x072be4c6)
	want := []byte{0x14, 0x00, 0x66, 0xd7, 0x04, 0x0e, 0xc6, 0xe4, 0x2b, 0x07, 0x5b, 0x00}
	if len(frame) != 12 || string(frame) != string(want) {
		t.Fatalf("卸表帧官服形: % X", frame)
	}
}

// TestTeamPickTips 分配方式 / 品质下限文案键（官服 7323-7326/7364、7338-7342）。
func TestTeamPickTips(t *testing.T) {
	for mode, key := range map[byte]string{0: "7323", 1: "7324", 2: "7325", 3: "7326", 5: "7364"} {
		if got := TeamPickModeTip(mode); got != key {
			t.Errorf("模式 %d 文案: %s want %s", mode, got, key)
		}
	}
	if got := TeamPickModeTip(4); got != "" {
		t.Errorf("模式 4 无专属文案: %s", got)
	}
	for q, key := range map[byte]string{1: "7338", 2: "7339", 3: "7340", 4: "7341", 5: "7342"} {
		if got := TeamPickQualityTip(q); got != key {
			t.Errorf("品质 %d 文案: %s want %s", q, got, key)
		}
	}
}

// TestTeamStatusFramePairs m396 键值对序（1 X/2 Z f32、3/4 int、5 f32、6 串）。
func TestTeamStatusFramePairs(t *testing.T) {
	frame, err := TeamStatusFrame(TeamStatus{Name: "测试侠", X: 327, Z: 759, HP: 100, MP: 80, SP: 42.5, Buffs: "buff_a buff_b"})
	if err != nil {
		t.Fatal(err)
	}
	msg, err := ParseCustomMessage(frame)
	if err != nil {
		t.Fatal(err)
	}
	// Values[0]=396；之后 [2, 名, (1,f32)(2,f32)(3,int)(4,int)(5,f32)(6,str)]。
	if len(msg.Values) != 15 {
		t.Fatalf("m396 应 15 个值: %d", len(msg.Values))
	}
	if msg.Values[1].Int32 != 2 {
		t.Errorf("m396 首参应是 2（更新）: %+v", msg.Values[1])
	}
	if msg.Values[4].Float32 != 327 || msg.Values[6].Float32 != 759 ||
		msg.Values[8].Int32 != 100 || msg.Values[10].Int32 != 80 || msg.Values[12].Float32 != 42.5 {
		t.Errorf("m396 键值对: %+v", msg.Values)
	}
	if msg.Values[14].Text != "buff_a buff_b" {
		t.Errorf("m396 buff 串: %q", msg.Values[14].Text)
	}
}

// TestTeamStatusChanges 更新帧只带变了的组、每组一帧：坐标 [1,X,2,Z] 一条、[3,HP%] 一条、
// [6,buff 串] 一条，没变的组不发。
func TestTeamStatusChanges(t *testing.T) {
	prev := TeamStatus{Name: "甲", X: 1, Z: 2, HP: 100, MP: 90, SP: 3.5, Buffs: "a"}
	if got := TeamStatusChanges(prev, prev); len(got) != 0 {
		t.Errorf("没变不应有组: %+v", got)
	}
	cur := prev
	cur.X, cur.Z, cur.HP, cur.Buffs = 4, 5, 97, ""
	frames, err := TeamStatusChangeFrames("甲", TeamStatusChanges(prev, cur))
	if err != nil || len(frames) != 3 {
		t.Fatalf("应三条（坐标 / 血 / buff 串）: %d %v", len(frames), err)
	}
	for i, check := range []func(*CustomInbound) string{
		func(m *CustomInbound) string {
			if len(m.Values) != 7 || m.Values[1].Int32 != 2 || m.Values[2].Text != "甲" || m.Values[3].Int32 != 1 ||
				m.Values[4].Float32 != 4 || m.Values[5].Int32 != 2 || m.Values[6].Float32 != 5 {
				return "坐标组应 [2,名,1,X,2,Z]"
			}
			return ""
		},
		func(m *CustomInbound) string {
			if len(m.Values) != 5 || m.Values[3].Int32 != 3 || m.Values[4].Int32 != 97 {
				return "血组应 [2,名,3,HP%]"
			}
			return ""
		},
		func(m *CustomInbound) string {
			if len(m.Values) != 5 || m.Values[3].Int32 != 6 || m.Values[4].Text != "" {
				return "buff 组应 [2,名,6,串]"
			}
			return ""
		},
	} {
		msg, err := ParseCustomMessage(frames[i])
		if err != nil {
			t.Fatal(err)
		}
		if problem := check(&msg); problem != "" {
			t.Errorf("第 %d 条: %s（%+v）", i, problem, msg.Values)
		}
	}
}

// TestTeamListAndJoinFrames m395 名单一帧带全员（官服双开包成队 16 个值）、m396 [1,…] 加入
// 形；属性块里 TeamType 帧的位置（团队态插在 PickQuality 与 MemberCount 之间，<0 不带）。
func TestTeamListAndJoinFrames(t *testing.T) {
	list, err := TeamListFrame(TeamStatus{Name: "羿楚楚"}, TeamStatus{Name: "徐傠囃辭睼"})
	if err != nil {
		t.Fatal(err)
	}
	msg, err := ParseCustomMessage(list)
	if err != nil || len(msg.Values) != 16 || msg.Values[1].Int32 != 0 ||
		msg.Values[2].Text != "羿楚楚" || msg.Values[9].Text != "徐傠囃辭睼" {
		t.Fatalf("m395 成队形＝395、0、每人 7 个值: %d %+v %v", len(msg.Values), msg.Values, err)
	}
	join, err := TeamMemberJoinFrame(TeamStatus{Name: "乙", X: 821.4293, HP: 100})
	if err != nil {
		t.Fatal(err)
	}
	msg, err = ParseCustomMessage(join)
	if err != nil || len(msg.Values) != 15 || msg.Values[1].Int32 != 1 || msg.Values[2].Text != "乙" ||
		msg.Values[3].Int32 != 1 || msg.Values[4].Float32 != 821.4293 || msg.Values[8].Int32 != 100 {
		t.Fatalf("m396 加入形＝396、1、名、键值对: %d %+v %v", len(msg.Values), msg.Values, err)
	}
	for _, c := range []struct {
		teamType int32
		want     []uint16
	}{{1, []uint16{352, 353, 354, 355, 358, 359, 360}}, {0, []uint16{352, 353, 354, 355, 358, 359, 360}}, {-1, []uint16{352, 353, 354, 355, 359, 360}}} {
		frames, err := TeamPropsFrames(1, 2, TeamProps{TeamID: 9153, MemberCount: 2, UniqueID: "X", TeamType: c.teamType})
		if err != nil {
			t.Fatal(err)
		}
		var got []uint16
		for _, frame := range frames {
			got = append(got, binary.LittleEndian.Uint16(frame[12:14]))
			if idx := got[len(got)-1]; idx == 358 && int32(frame[14]) != c.teamType {
				t.Errorf("TeamType 帧＝%d, want %d", frame[14], c.teamType)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("属性块序（TeamType %d）= %v, want %v", c.teamType, got, c.want)
		}
	}
}

// TestNewTeamUniqueID 32 位十六进制且两次不同。
func TestNewTeamUniqueID(t *testing.T) {
	a, b := NewTeamUniqueID(), NewTeamUniqueID()
	if len(a) != 32 || len(b) != 32 || a == b {
		t.Fatalf("UniqueID: %q / %q", a, b)
	}
	if strings.ToUpper(a) != a {
		t.Errorf("应大写: %q", a)
	}
}
