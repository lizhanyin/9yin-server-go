package entergen

// 登录物理档案流（0x10 单属性 ×36）——b-line physicsLoginFrameSpecs
// 定版（外服私服在表后、建视图前逐帧连发；一次性大档不触发属性更新沿
// 上武装的接近/冲锋子系统）。含 InteractStatus=-1（缺发会让 form_tvt
// 判非 -1 弹刺探技能栏）与 IsRun=0。

import (
	"github.com/lizhanyin/9yin-server-go/internal/attrspace"
	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

type physicsFrameSpec struct {
	name  string
	fval  float64
	ival  int64
	isInt bool
}

var physicsFrameSpecs = []physicsFrameSpec{
	{"PhyParryDamRes", 50, 0, false},
	{"MagicParryDamRes", 50, 0, false},
	{"HPHeartSpeed", 0, 5000, true},
	{"MPHeartSpeed", 0, 5000, true},
	{"GRushRange", 5.0, 0, false},
	{"ARushRange", 8.0, 0, false},
	{"WRushRange", 8.0, 0, false},
	{"UnderWaterSpeed", underWaterSpeed, 0, false},
	{"UnderWaterModifySpeed", underWaterModifySpeed, 0, false},
	{"WalkSpeed", walkSpeedLogin, 0, false},
	{"RunSpeed", runSpeed, 0, false},
	{"ActionSpeed", actionSpeed, 0, false},
	{"MoveSpeed", moveSpeed, 0, false},
	{"JumpSpeed", jumpSpeedLogin, 0, false},
	{"Gravity", gravity, 0, false},
	{"DropHeightPub", dropHeightPub, 0, false},
	{"ClimbSpeed", climbSpeed, 0, false},
	{"DriftSpeed", driftSpeed, 0, false},
	{"AdvancedJumpSpeed", advancedJumpSpeed, 0, false},
	{"AdvancedGlideSpeed", advancedGlideSpeed, 0, false},
	{"AdvancedFastfallSpeed", advancedFastfallSpeed, 0, false},
	{"AdvancedFastfallDist", advancedFastfallDist, 0, false},
	{"UnderSandSpeed", underSandSpeed, 0, false},
	{"WaterRushSpeed", waterRushSpeed, 0, false},
	{"WaterRushDist", waterRushDist, 0, false},
	{"DriftJumpSpeed", driftJumpSpeed, 0, false},
	{"SndJumpSpeed", sndJumpSpeed, 0, false},
	{"ThdJumpSpeed", thdJumpSpeed, 0, false},
	{"AirRushSpeed", airRushSpeed, 0, false},
	{"AirRushDist", airRushDist, 0, false},
	{"LandRushSpeed", landRushSpeed, 0, false},
	{"LandRushDist", landRushDist, 0, false},
	{"MaxQingGongPoint", 0, 150, true},
	{"MaxGJQingGongPoint", 0, 150, true},
	{"InteractStatus", 0, -1, true},
	{"IsRun", 0, 0, true},
}

// PhysicsLoginStreamFrames 登录物理档案流（obj/own=玩家身份）。
func PhysicsLoginStreamFrames(objectID, ownerID uint32) ([][]byte, error) {
	frames := make([][]byte, 0, len(physicsFrameSpecs))
	for _, spec := range physicsFrameSpecs {
		entry := clientdata.MustPlayerProperty(spec.name)
		var value PropertyValue
		if spec.isInt {
			value = propertyIntByType(entry.TypeCode, spec.ival)
		} else {
			value = propertyFloatByType(entry.TypeCode, spec.fval)
		}
		frame, err := ObjectPropertyFrame(objectID, ownerID, 0, []IndexedProperty{
			{Index: entry.Index, Name: spec.name, Value: value},
		})
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// DropHeightPubOf 安全下落高度＝基值＋DropHeightAdd。官服属性表没有 DropHeightAdd 这个名（协议
// 里只有 DropHeightPub）：心法的「安全下落高度 +N」、基础动作 ExistBuff 的下落高度修正都由
// 服务端加起来折进 DropHeightPub 下发（官服学凌空踏虚的同一拍 10→14；大号 24）。
func DropHeightPubOf(sn *attrspace.Snapshot) float32 {
	return float32(dropHeightPub + sn.Slot("DropHeightAdd"))
}

// motionAddProps 轻功心法落到的加成位（尾簇里的推送序）。
var motionAddProps = []string{"RunSpeedAdd", "JumpSpeedAdd", "DriftSpeedAdd", "DriftJumpSpeedAdd", "SndJumpSpeedAdd",
	"ThdJumpSpeedAdd", "AirRushSpeedAdd", "AirRushDistAdd", "LandRushSpeedAdd", "LandRushDistAdd", "ClimbSpeedAdd"}

// MotionTailFrames 速度族收尾（官服 A-登陆 #1847..#1853：MoveSpeed → 非零的轻功加成位 →
// DropHeightPub）：登录 / 切图的物理流排在 0x0D 之后，会把 0x0D 带的合速度盖回常量 3.9——这一组
// 跟在战斗属性簇之后发，客户端最后认到的才是面板值。官服只推非零的加成位；骑乘中速度位归坐骑。
func MotionTailFrames(ctx Context) ([][]byte, error) {
	sn := PanelOf(ctx.State, RunningBook(ctx.State)).Snapshot()
	props := []IndexedProperty{}
	if sn.Slot("RunSpeedAdd") != 0 {
		props = append(props, NamedProperty("MoveSpeed", rideProp(ctx, "MoveSpeed",
			Float32Value(float32(sn.X("RunSpeed")+sn.Slot("RunSpeedAdd"))))))
	}
	for _, name := range motionAddProps {
		if v := sn.Slot(name); v != 0 {
			props = append(props, NamedProperty(name, ChangeProperty(name, v)))
		}
	}
	if sn.Slot("DropHeightAdd") != 0 {
		props = append(props, NamedProperty("DropHeightPub", rideProp(ctx, "DropHeightPub", Float32Value(DropHeightPubOf(sn)))))
	}
	frames := make([][]byte, 0, len(props))
	for _, prop := range props {
		frame, err := ObjectPropertyFrame(ctx.Identity.ObjectID, ctx.Identity.OwnerID, 0, []IndexedProperty{prop})
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// propertyIntByType 按表线型承载整值（InteractStatus t4=Int64、
// HeartSpeed t3=Int32、IsRun t3 等各按其表型）。
func propertyIntByType(typeCode int, v int64) PropertyValue {
	switch typeCode {
	case 1:
		return ByteValue(byte(v))
	case 2:
		return WordValue(uint16(v))
	case 4:
		return Int64Value(v)
	default:
		return Int32Value(int32(v))
	}
}

// propertyFloatByType 按表线型承载浮值（速度族 t5 为主）。
func propertyFloatByType(typeCode int, v float64) PropertyValue {
	switch typeCode {
	case 3:
		return Int32Value(int32(v))
	default:
		return Float32Value(float32(v))
	}
}
