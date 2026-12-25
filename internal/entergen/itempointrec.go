package entergen

// itempointrec.go 保管箱 ItemPointRec（官方 71，两列 [物品号 串, 数量 i32]）。官服战币入包时
// 加行 ['item_lzy_smzb_dh001',20]、兑换时 0x13 改第 2 列（新号记录6 §4.4 / §4.5）。行号＝首次
// 转存的先后；表空不出帧（fssoloworld/itempoint.go）。

import (
	"fmt"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// RecordItemPoint 官方记录表下标。
var RecordItemPoint = uint16(clientdata.MustRecordIndexByName("ItemPointRec"))

// ItemPointRowFrame 加一行 0x11（玩家域）。
func ItemPointRowFrame(player Identity, row uint16, point rolestate.ItemPoint) ([]byte, error) {
	return RecordAddRowTargetFrame(0, player.ObjectID, player.OwnerID, RecordItemPoint, row,
		[]RecordCell{RecordString(point.ID), RecordInt(uint32(point.Count))})
}

// ItemPointCountGrid 数量格（第 2 列）。
func ItemPointCountGrid(count int32) RecordGridCell { return GridInt(1, uint32(count)) }

// itemPointRows 挂载计划的行推（登录 / 切图重入整表）。
func itemPointRows(ctx Context, record uint16) ([][]byte, error) {
	if record != RecordItemPoint {
		return nil, fmt.Errorf("item point generator bound to record %d, want %d", record, RecordItemPoint)
	}
	out := make([][]byte, 0, len(ctx.State.ItemPoints))
	for row, point := range ctx.State.ItemPoints {
		frame, err := ItemPointRowFrame(ctx.Identity, uint16(row), point)
		if err != nil {
			return nil, err
		}
		out = append(out, frame)
	}
	return out, nil
}
