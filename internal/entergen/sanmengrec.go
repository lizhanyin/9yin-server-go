package entergen

// sanmengrec.go 三盟兑换记录 sanmeng_exchange_rec（三列 i32 [序号, 已换次数, 类型]；官服与本机同是
// 211 号表）。官服兑换时先 0x11 加一行全 0、再 0x13 逐格改 c0/c1/c2，同一件再换只改 c1（新号记录6
// §4.5）——fssoloworld/mall.go 照这个发；登录 / 重入整表重放时一行带全格。表空不出帧。

import (
	"fmt"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// RecordSanmengExchange 记录表下标。
var RecordSanmengExchange = uint16(clientdata.MustRecordIndexByName("sanmeng_exchange_rec"))

// SanmengExchangeZeroRowFrame 加一行全 0（玩家域）——官服同形，格值随后用 SanmengExchangeGrid 补。
func SanmengExchangeZeroRowFrame(player Identity, row uint16) ([]byte, error) {
	return sanmengExchangeRowFrame(player, row, rolestate.SanmengExchange{})
}

// SanmengExchangeGrid 一格：0 序号 / 1 已换次数 / 2 类型。
func SanmengExchangeGrid(column int, value int32) RecordGridCell {
	return GridInt(column, uint32(value))
}

func sanmengExchangeRowFrame(player Identity, row uint16, e rolestate.SanmengExchange) ([]byte, error) {
	return RecordAddRowTargetFrame(0, player.ObjectID, player.OwnerID, RecordSanmengExchange, row,
		[]RecordCell{RecordInt(uint32(e.No)), RecordInt(uint32(e.Count)), RecordInt(uint32(e.Type))})
}

// sanmengRows 挂载计划的行推（登录 / 切图重入整表）。
func sanmengRows(ctx Context, record uint16) ([][]byte, error) {
	if record != RecordSanmengExchange {
		return nil, fmt.Errorf("sanmeng generator bound to record %d, want %d", record, RecordSanmengExchange)
	}
	out := make([][]byte, 0, len(ctx.State.Sanmeng))
	for row, e := range ctx.State.Sanmeng {
		frame, err := sanmengExchangeRowFrame(ctx.Identity, uint16(row), e)
		if err != nil {
			return nil, err
		}
		out = append(out, frame)
	}
	return out, nil
}
