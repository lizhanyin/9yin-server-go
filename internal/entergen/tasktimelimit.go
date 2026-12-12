package entergen

// tasktimelimit.go 任务时限表 TaskTimeLimitRec 的行帧（客户端 task_define.lua
// task_time_limit_*：任务号 / 类型 / 子号 / 子型 / 起始时刻 / 结束时刻；列型
// int32×4＋int64×2）与倒计时窗的开窗消息。规则在 fssoloworld taskrepeat.go。
//
// 客户端窗体 form_task_time_limit.lua 绑定这张表：行一变就按［任务号, 类型, 结束时刻］
// 重列，一行没了就关窗；倒计时＝结束时刻 − 服务器时间，服务器时间是登录 m52 / 开窗
// m143 给的 unix 秒，窗内每秒自己走。

import (
	"cmp"
	"slices"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

var recordTaskTimeLimit = clientdata.MustRecordIndexByName("TaskTimeLimitRec")

// TaskTimeLimitTypeTask 时限行的类型位：1＝时间限制（客户端文本 ui_shijianxianzhi）；2 缘地
// 保护、3 超值奖励是别的系统用的。
const TaskTimeLimitTypeTask = 1

// serverCustomTimeLimitShow S2C 143 time_limit_show［服务器时间（unix 秒）］：弹出任务时限
// 倒计时窗。引擎 handler 表见 docs/verified/s2c-custommsg-handler-table-*.tsv。
const serverCustomTimeLimitShow int32 = 143

// TaskTimeLimitEntry 一条在做任务的时限（起止 unix 秒）。
type TaskTimeLimitEntry struct {
	TaskID uint32
	Begin  int64 // 接取时刻
	End    int64 // 到期时刻
}

// TaskTimeLimitEntries 存档里记了到期时刻的在做任务，按接取时刻升序（同刻按任务号）
// ——运行期新接的行追加在表尾，登录重放用同一个序，行号才对得上。
func TaskTimeLimitEntries(st *rolestate.RoleState) []TaskTimeLimitEntry {
	var out []TaskTimeLimitEntry
	for _, track := range st.TaskTracks {
		if track.Deadline > 0 {
			out = append(out, TaskTimeLimitEntry{TaskID: track.TaskID, Begin: track.Time, End: track.Deadline})
		}
	}
	slices.SortFunc(out, func(a, b TaskTimeLimitEntry) int {
		if a.Begin != b.Begin {
			return cmp.Compare(a.Begin, b.Begin)
		}
		return cmp.Compare(a.TaskID, b.TaskID)
	})
	return out
}

// TaskTimeLimitRowFrame TaskTimeLimitRec 加一行：［任务号, 类型, 0, 0, 起始, 结束］。
func TaskTimeLimitRowFrame(objectID, ownerID uint32, row uint16, entry TaskTimeLimitEntry) ([]byte, error) {
	return RecordAddRowFrame(objectID, ownerID, recordTaskTimeLimit, row, []RecordCell{
		RecordInt(entry.TaskID), RecordInt(TaskTimeLimitTypeTask), RecordInt(0), RecordInt(0),
		RecordInt64(entry.Begin), RecordInt64(entry.End)})
}

// TaskTimeLimitDeleteFrame 删 TaskTimeLimitRec 的第 row 行。
func TaskTimeLimitDeleteFrame(objectID, ownerID uint32, row uint16) []byte {
	return RecordDelRowFrame(objectID, ownerID, recordTaskTimeLimit, row)
}

// TaskTimeLimitShowFrame m143 time_limit_show［服务器时间］。
func TaskTimeLimitShowFrame(now int64) ([]byte, error) {
	return CustomMessageFrame(serverCustomTimeLimitShow, CustomInt64(now))
}

// TaskFailedNoticeFrame 时限到期收尾的提示：m1 [2, "ui_renwushibai"]（居中个人提示
// 「任务失败」；客户端字表里没有专门的「任务超时」）。
func TaskFailedNoticeFrame() ([]byte, error) {
	return CustomMessageFrame(1, CustomInt(2), CustomString("ui_renwushibai"))
}

// taskTimeLimitRows 登录重放：TaskTimeLimitRec 每个限时任务一行（序见
// TaskTimeLimitEntries）。登录就绪簇的 m52 一到，客户端照这些行开倒计时窗。
func taskTimeLimitRows(ctx Context, recordIndex uint16) ([][]byte, error) {
	entries := TaskTimeLimitEntries(&ctx.State)
	frames := make([][]byte, 0, len(entries))
	for i, entry := range entries {
		frame, err := TaskTimeLimitRowFrame(ctx.Identity.ObjectID, ctx.Identity.OwnerID, uint16(i), entry)
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}
