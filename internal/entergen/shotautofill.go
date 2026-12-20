package entergen

import (
	"fmt"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// shotWeaponAutoFillMessage S2C 683 [683, 0|1]：自动填充暗器的开关（lua custom_handler
// on_auto_equip_shotweapon → game_config_info.auto_equip_shotweapon，设置页「自动填充暗器」
// 勾选框读它）。官服登录段位：m705 的前几帧（更改快捷键 #79→#83 / 大号登陆 #134→#232 /
// 入门2 #4860→#4871）。客户端勾选后发的 C2S 272 官服零应答（完整引导-女 #1174 / all7073 #2564），
// 开关下一次登录才下发。
const shotWeaponAutoFillMessage int32 = 683

// CustomizingAutoFill 个性配置串（107/705 字段表，值 = 配置值 + 1）的 [33] auto_equip_shotweapon
// 与 272 是同一个开关：大号登陆登录段 683 推 1、它的 107 串 [33] = 2；完整引导-女 #1174 的 272
// 之后紧接的 #1175 上传，与上一份只差这一格（1→2）。越界 / 截断＝没开。
func CustomizingAutoFill(config rolestate.BinaryString) bool {
	return len(config) > 33 && config[33] >= 2
}

// ShotWeaponAutoFillOn 自动填充暗器开关的现值：开关字段（C2S 272 落的）与个性配置串 [33]
// 任一为开就是开。两处是同一个开关的两处落点，客户端总是 272 → 107 成对发；只认字段的
// 话，字段加上之前就勾过框的老存档（串里已带 1）要重勾一次才生效。
func ShotWeaponAutoFillOn(state rolestate.RoleState) bool {
	return state.AutoEquipShotWeapon || CustomizingAutoFill(state.Customizing)
}

// ShotWeaponAutoFillFrame S2C 683：登录段排在 705 前发（sequence.go），切图随 705 同位补发；
// 没档但开关开着的也发。
func ShotWeaponAutoFillFrame(state rolestate.RoleState) ([]byte, error) {
	flag := int32(0)
	if ShotWeaponAutoFillOn(state) {
		flag = 1
	}
	frame, err := CustomMessageFrame(shotWeaponAutoFillMessage, CustomInt(flag))
	if err != nil {
		return nil, fmt.Errorf("encode shot weapon auto fill push: %w", err)
	}
	return frame, nil
}
