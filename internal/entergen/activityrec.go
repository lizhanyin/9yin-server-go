package entergen

// activityrec.go ActivityCompliteRec 活动完成次数（官方记录表 209，两列 int32 [活动号, 次数]；
// 官服登录整推 `[3,1] [6,5] [5,2]`，刺探交付写活动 5 那一行——
// docs/official/新号记录6与7刺探天气战三盟战果团购龙门客栈抓包定版.md §2.4）。

import (
	"fmt"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// RecordActivityComplite 官方记录表下标。
var RecordActivityComplite = uint16(clientdata.MustRecordIndexByName("ActivityCompliteRec"))

// ActivityCompliteRowsFrames 整表行推（登录 / 切图重入；行号＝首次完成的先后）。
func ActivityCompliteRowsFrames(player Identity, done []rolestate.ActivityCount) ([][]byte, error) {
	out := make([][]byte, 0, len(done))
	for row, item := range done {
		frame, err := RecordAddRowTargetFrame(0, player.ObjectID, player.OwnerID, RecordActivityComplite, uint16(row),
			[]RecordCell{RecordInt(uint32(item.ID)), RecordInt(uint32(item.Count))})
		if err != nil {
			return nil, err
		}
		out = append(out, frame)
	}
	return out, nil
}

// ActivityCompliteAddFrame 加一行（新活动首次完成）。
func ActivityCompliteAddFrame(player Identity, row uint16, id, count int32) ([]byte, error) {
	return RecordAddRowTargetFrame(0, player.ObjectID, player.OwnerID, RecordActivityComplite, row,
		[]RecordCell{RecordInt(uint32(id)), RecordInt(uint32(count))})
}

// ActivityCompliteCountGrid 次数格（第 2 列）。
func ActivityCompliteCountGrid(count int32) RecordGridCell { return GridInt(1, uint32(count)) }

// activityCompliteRows 挂载计划的行推（登录 / 切图重入整表）。
func activityCompliteRows(ctx Context, recordIndex uint16) ([][]byte, error) {
	if recordIndex != RecordActivityComplite {
		return nil, fmt.Errorf("activity generator bound to record %d, want %d", recordIndex, RecordActivityComplite)
	}
	return ActivityCompliteRowsFrames(ctx.Identity, ctx.State.ActivityDone)
}

// RecordInteractTrace 官方记录表下标（「江湖助力」追踪）。
var RecordInteractTrace = uint16(clientdata.MustRecordIndexByName("InteractTraceRec"))

// InteractTraceRow InteractTraceRec 的一行：[玩法号, 状态, 参数串, 尾值]（官服刺探行
// [0,0,'6,81022;6,school_jinyiwei;6,0/10;',0]，满额后 [0,1,'6,81028;',1]）。
type InteractTraceRow struct {
	Row               uint16
	Play, State, Tail int32
	Text              string
}

// InteractTraceRowsFrames 追踪表整表行推（登录 / 切图重入）：按行号整行加，与运行期逐格写的行号相同。
func InteractTraceRowsFrames(player Identity, rows []InteractTraceRow) ([][]byte, error) {
	out := make([][]byte, 0, len(rows))
	for _, r := range rows {
		frame, err := RecordAddRowTargetFrame(0, player.ObjectID, player.OwnerID, RecordInteractTrace, r.Row,
			[]RecordCell{RecordInt(uint32(r.Play)), RecordInt(uint32(r.State)), RecordString(r.Text), RecordInt(uint32(r.Tail))})
		if err != nil {
			return nil, err
		}
		out = append(out, frame)
	}
	return out, nil
}

// interactTraceRows 挂载计划的行推：只重放 world 传进来的在途行。
func interactTraceRows(ctx Context, recordIndex uint16) ([][]byte, error) {
	if recordIndex != RecordInteractTrace {
		return nil, fmt.Errorf("interact trace generator bound to record %d, want %d", recordIndex, RecordInteractTrace)
	}
	return InteractTraceRowsFrames(ctx.Identity, ctx.InteractTrace)
}
