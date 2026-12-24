package entergen

// activityframes.go 活动玩法族帧：运镖单限窗 m385/m386、NPC 对白 m43、遁入永夜
// 状态 m659。全部走 0x1E 数值路由 TVarList（varlist.go CustomMessageFrame），
// 首值=消息号、其后按 [tag 值]… 编码；对象身份一律 object 型（obj u32 |
// own u32<<32 的 8 字节 LE，CustomObject）。官服依据见各构造注释（新号记
// 录4＝运镖；遁入永夜按同一份抓包的时刻引）。

import (
	"time"
)

// SingleLimitOpenFrame m385 on_open_single_limit_form：[kind, 组号, 键, 值]。
// kind 1 = 倒计时（值 = 截止时刻 FILETIME 毫秒，调用方传 CustomInt64）；kind 2 = 计数（调用方传 CustomInt）。
// 组号是客户端表单分组，运镖是 9。官服样例（新号记录4 包 13068.148）：
// m385 [1,9,'ui_escort_timelimit',13442511882790] / [2,9,'escort_count1',10]。
func SingleLimitOpenFrame(kind, group int32, key string, value CustomValue) ([]byte, error) {
	return CustomMessageFrame(385, CustomInt(kind), CustomInt(group), CustomString(key), value)
}

// SingleLimitCloseFrame m386 on_close_single_limit_form：[kind, 组号, 键]。官服样例 [1,9,'ui_escort_timelimit']。
func SingleLimitCloseFrame(kind, group int32, key string) ([]byte, error) {
	return CustomMessageFrame(386, CustomInt(kind), CustomInt(group), CustomString(key))
}

// NpcSayFrame m43 on_npc_talk 二值形：[对象, 文案键]（官服 43 帧）。
func NpcSayFrame(objectID, ownerID uint32, key string) ([]byte, error) {
	return CustomMessageFrame(43, CustomObject(objectID, ownerID), CustomString(key))
}

// NpcTalkFrame m43 六值形：[对象, 文案键, 8, 模式, 模板名(窄串), 自定名(宽串)]（官服 78 帧，第三个值恒 8，模式只见 0 与 2）。
func NpcTalkFrame(objectID, ownerID uint32, key string, mode int32, configID, name string) ([]byte, error) {
	return CustomMessageFrame(43,
		CustomObject(objectID, ownerID), CustomString(key), CustomInt(8), CustomInt(mode),
		CustomString(configID), CustomWideString(name))
}

// FleeInNightStateFrame m659 on_flee_in_night_msg 九值：[0, 剩余分钟, 0,0,0,0,0, 1, 0]（官服 12174.528：[0,20,0,0,0,0,0,1,0]）。
func FleeInNightStateFrame(remain int32) ([]byte, error) {
	return CustomMessageFrame(659, CustomInt(0), CustomInt(remain),
		CustomInt(0), CustomInt(0), CustomInt(0), CustomInt(0), CustomInt(0),
		CustomInt(1), CustomInt(0))
}

// FleeInNightPingFrame m659 单值：[1]（官服 12189.786）。
func FleeInNightPingFrame() ([]byte, error) {
	return CustomMessageFrame(659, CustomInt(1))
}

// TimeLimitRowTextFrame 倒计时行 0x11（全局域 target=2、行 0），标题列是文案键串：官服
// 遁入永夜 12140 的 [limit_time_fin_001, sys_limit_time_fin_001, 300, 截止 FILETIME 毫秒, 1, 空串, 1, -1]。
// CloneTimeLimitRowFrame 同形，只是标题列是数字键（副本 / 踢馆那一族）。撤行同用
// CloneTimeLimitRowDelFrame。
func TimeLimitRowTextFrame(section, title string, seconds, tag int, deadline time.Time) ([]byte, error) {
	cells := CloneTimeLimitRowCells(section, 0, seconds, tag, deadline)
	cells[1] = RecordString(title)
	cells[6] = RecordByte(1) // 第 7 列官服＝1（byte 列；CloneTimeLimitRowCells 那格是 RecordInt，按线型写出的是 0）
	return RecordAddCellsTargetFrame(2, 0, 0, recordCloneTimeLimit, cells)
}
