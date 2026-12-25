package entergen

// chahillrec.go 龙门客栈（虚无之境）的六张记录表：每种模式一张成绩表（ChaHillHistoryRec /
// History1Rec / History2Rec，三列 [层 u16, 星 u8, 用时秒 u16]）与一张星数奖表（ChaHillStarPrizeRec /
// StarPrize1Rec / StarPrize2Rec，两列 [门槛星数 u16, 已发 u8]）。官服进虚无之境时在记录行族里
// 推（新号记录7 75.374：固定模式十层全三星、六档全已发，周期模式九档全未发）。下标＝模式
// （0 固定 / 1 周期 / 2 无限）。表空不出帧——新号的登录金样不变。

import (
	"fmt"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 龙门客栈六张表的官方下标（下标＝模式：0 固定 / 1 周期 / 2 无限）。
var (
	recordChaHillHistory   = [3]uint16{chaHillRecord("ChaHillHistoryRec"), chaHillRecord("ChaHillHistory1Rec"), chaHillRecord("ChaHillHistory2Rec")}
	recordChaHillStarPrize = [3]uint16{chaHillRecord("ChaHillStarPrizeRec"), chaHillRecord("ChaHillStarPrize1Rec"), chaHillRecord("ChaHillStarPrize2Rec")}
)

func chaHillRecord(name string) uint16 {
	return uint16(clientdata.MustRecordIndexByName(name))
}

// ChaHillHistoryRecord 成绩表的下标（按模式）。
func ChaHillHistoryRecord(mode int) uint16 { return recordChaHillHistory[mode] }

// ChaHillStarPrizeRecord 星数奖表的下标（按模式）。
func ChaHillStarPrizeRecord(mode int) uint16 { return recordChaHillStarPrize[mode] }

// ChaHillHistoryRowFrame 成绩表加一行 0x11（玩家域）。
func ChaHillHistoryRowFrame(player Identity, mode int, row uint16, f rolestate.ChaHillFloor) ([]byte, error) {
	return RecordAddRowTargetFrame(0, player.ObjectID, player.OwnerID, recordChaHillHistory[mode], row,
		[]RecordCell{RecordInt(uint32(f.Level)), RecordByte(uint32(f.Stars)), RecordInt(uint32(f.Seconds))})
}

// ChaHillStarPrizeRowFrame 星数奖表加一行 0x11（玩家域）。
func ChaHillStarPrizeRowFrame(player Identity, mode int, row uint16, star rolestate.ChaHillStar) ([]byte, error) {
	return RecordAddRowTargetFrame(0, player.ObjectID, player.OwnerID, recordChaHillStarPrize[mode], row,
		[]RecordCell{RecordInt(uint32(star.Stars)), RecordByte(chaHillFlag(star.Claimed))})
}

// chaHillFlag 官服的字节列（b:0 / b:1）。
func chaHillFlag(on bool) uint32 {
	if on {
		return 1
	}
	return 0
}

// chaHillRows 挂载计划的行推：按记录下标认出是六张表里的哪一张，整表重放（表空零帧）。
func chaHillRows(ctx Context, record uint16) ([][]byte, error) {
	for mode := range recordChaHillHistory {
		var frames [][]byte
		var err error
		switch record {
		case recordChaHillHistory[mode]:
			frames, err = chaHillHistoryFrames(ctx, mode)
		case recordChaHillStarPrize[mode]:
			frames, err = chaHillStarFrames(ctx, mode)
		default:
			continue
		}
		return frames, err
	}
	return nil, fmt.Errorf("chahill generator bound to record %d, want one of the six ChaHill tables", record)
}

// chaHillHistoryFrames 一种模式的成绩表（行号＝下标）。
func chaHillHistoryFrames(ctx Context, mode int) ([][]byte, error) {
	var floors []rolestate.ChaHillFloor
	if mode < len(ctx.State.ChaHillHistory) {
		floors = ctx.State.ChaHillHistory[mode]
	}
	out := make([][]byte, 0, len(floors))
	for row, f := range floors {
		frame, err := ChaHillHistoryRowFrame(ctx.Identity, mode, uint16(row), f)
		if err != nil {
			return nil, err
		}
		out = append(out, frame)
	}
	return out, nil
}

// chaHillStarFrames 一种模式的星数奖表（行号＝下标）。
func chaHillStarFrames(ctx Context, mode int) ([][]byte, error) {
	var stars []rolestate.ChaHillStar
	if mode < len(ctx.State.ChaHillStars) {
		stars = ctx.State.ChaHillStars[mode]
	}
	out := make([][]byte, 0, len(stars))
	for row, star := range stars {
		frame, err := ChaHillStarPrizeRowFrame(ctx.Identity, mode, uint16(row), star)
		if err != nil {
			return nil, err
		}
		out = append(out, frame)
	}
	return out, nil
}
