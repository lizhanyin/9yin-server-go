package entergen

// 玩家档案 0x28 帧生成器（b-line player_profile_0x28.go 移植；2026-12-23 按官服
// 初始账号登陆-完整引导-女 #487 收窄——只留本人物化帧里也有的三项恒定值，加存档里
// 有才发的几项。原版带的外服常量与每技能 17 列的技能行去掉了：名字 / 照片 / 脸 /
// 发型 / 等级以 0x0D 为准，不再二次撞值；官服 #487 也没有技能行）。
//
// 布局：[0]=0x28 [1]=mode(0x46 明文) [2:6]=len-1 [6:10]=体长
// [10:]=[obj][own][13×f32 变换块 52B][u16 字段数][字段×N]
// 字段=[idx u16][值按 0x09 表列型]。

import (
	"encoding/binary"
	"math"
)

// AvatarFrame 生成玩家档案 0x28 mode=0x46 明文帧：三项恒定值（官服 #487 同值）+ 存档里
// 有的才发的 HelpStepID / Book / 上一个门派与离开方式 / 回城点 / ShortcutKey /
// CurNeiGong。literal47=true 改走 0x47 全字面量包装。
func AvatarFrame(ctx Context, literal47 bool) ([]byte, int) {
	state := ctx.State
	pos := state.Position // x,y,z,orient
	body := make([]byte, 0, 160)
	body = binary.LittleEndian.AppendUint32(body, ctx.Identity.ObjectID)
	body = binary.LittleEndian.AppendUint32(body, ctx.Identity.OwnerID)
	for _, f := range []float32{float32(pos[0]), float32(pos[1]), float32(pos[2]), float32(pos[3]),
		0, 0, 0, 0, 0, 0, 0, 0} {
		body = binary.LittleEndian.AppendUint32(body, math.Float32bits(f))
	}
	body = binary.LittleEndian.AppendUint32(body, 1)
	body = binary.LittleEndian.AppendUint16(body, 0) // 字段数占位 @60

	count := 0
	put := func(name string, value PropertyValue) {
		body = appendProperty(body, NamedProperty(name, value))
		count++
	}
	text := func(name, value string) { // 存档串，空＝不发
		if value != "" {
			put(name, StringValue(value))
		}
	}
	put("GroupID", Int32Value(-1))
	put("VisualPlayers", WordValue(80))
	put("FestivalVersionID", StringValue("20150212BaiDaNian"))
	text("HelpStepID", state.HelpStepID)
	text("Book", state.Book) // 建号剧本键（官服 #487 Book=book4）
	// 上一个门派与离开方式取存档（fssoloworld school.go）；没离开过门派不发。
	if state.School.LastSchool != "" {
		text("LastSchool", state.School.LastSchool)
		put("LeaveSchoolType", Int32Value(state.School.LeaveSchoolType))
	}
	text("RelivePositon", state.RelivePositon)
	text("ShortcutKey", ctx.Keybind)     // 存档键位原串（官方 f#042 尾字段）
	text("CurNeiGong", state.CurNeiGong) // 装备内功身份（idx655）
	binary.LittleEndian.PutUint16(body[60:], uint16(count))

	if literal47 {
		return WrapAs47Literal(0x28, body), count
	}
	return WrapAs46Plain(0x28, body), count
}

func clampU8(v int) int {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}
