package fssoloworld

// botshadow.go 离线机器人＝合成的离线化身（docs/combat/在线机器人与离线机器人设计书.md
// §五）：背后没有真人、没有存档，其余与真人下线后的化身一样——复用 offlineavatar.go
// 的选活落位（shadowArmJob）与打工循环（shadowTick）。投放器按配置增减（botfarm.go）。
//
// 守卫（设计书 §5.2）：永不存档（offlineSaveShadow 一处闸）、不占真人化身的上限
// （offlineActivate / offlineEvict 只数真人化身）、名字与连接键都不与真人串。
//
// 绑票照常给卖身钱，加每日上限防刷（§5.3）：合成化身没有真人兜底，敞开就是无限刷钱口。

import (
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/scenedata"
)

// botShadowSynthBase 离线机器人合成连接键段：离线邮件 / 真人化身的 0x7E、AI 玩家的
// 0x7F（botlogin.go）之外。
const botShadowSynthBase uint32 = 0x7D00_0000

var botAbductDailyMax = rule.Int("Bot", "FarmAbductDailyMax", "Value", 3, "每个绑票人每天最多卖掉几个离线机器人（合成化身没有真人兜底，防刷钱）")

// botAbductDay 一个绑票人当日的成交计数。
type botAbductDay struct {
	day string
	n   int
}

// botFarmJobs 这张图可开的离线打工数（0＝投不了离线机器人）。
func (s *Server) botFarmJobs(resource string) int {
	c := s.offlineCatalogOf()
	if c == nil {
		return 0
	}
	id, ok := c.SceneIDOf(resource)
	if !ok {
		return 0
	}
	return len(c.ReadyJobsForScene(id))
}

// botShadowSpawn 往图 sc 投一只离线机器人：人设（有人物数据取数据，没有随机——botpersona.go）
// → 建号档 → 直接构造 PlShadow 化身（不走 store 查档）→ shadowArmJob 选活落位 → 站位散布 →
// 登记观看者、建档。调用方在事件循环上。
func (s *Server) botShadowSpawn(sc scenedata.Scene) (*Player, error) {
	catalog := s.offlineCatalogOf()
	if catalog == nil {
		return nil, errors.New("没有离线目录")
	}
	sceneID, ok := catalog.SceneIDOf(sc.Resource)
	if !ok || len(catalog.ReadyJobsForScene(sceneID)) == 0 {
		return nil, fmt.Errorf("%s 没有可开的打工", sc.Resource)
	}
	persona, err := s.botPersonaFor(sc.Resource)
	if err != nil {
		return nil, err
	}
	state, err := rolestate.BuildRoleState(rolestate.DefaultBook, persona.sex, "", rand.Int63n(1000))
	if err != nil {
		return nil, fmt.Errorf("建档失败: %w", err)
	}
	state.CurHP, state.CurMP = 0, 0
	state.GameStep, state.GuideFinished = 5, true
	s.botPersonaApply(&persona, &state) // 卡 / 武器（档案里带着，化身建档帧与真人化身同一条外观链）
	personaSchool(&state.School, persona.school)
	state.Scene, state.Resource = sc.Config, sc.Resource
	state.Offline = &rolestate.OfflineState{}
	s.farm.seq++
	shadow := &Player{
		Conn1:         botShadowSynthBase + uint32(s.farm.seq),
		Account:       fmt.Sprintf("#bot%08x", s.farm.seq),
		Name:          s.botShadowName(persona.name),
		State:         PlShadow,
		roleState:     state,
		haveRoleState: true,
	}
	if !s.shadowArmJob(shadow) {
		return nil, fmt.Errorf("%s 选活失败", sc.Resource)
	}
	now := time.Now()
	state.Offline.Active = true
	if state.Offline.PointAt == 0 {
		state.Offline.PointAt = now.Unix()
	}
	sh := shadow.offlineSh
	sh.synthetic, sh.home = true, sc.Resource
	// 站位散布：真人化身各自带着存档里的站位，合成的一批会全挤在 0 号位——按投放序号
	// 轮转，起走时刻抖开。
	sh.idx = int(s.farm.seq % int64(len(sh.stations)))
	st := sh.stations[sh.idx]
	state.Position = [4]float64{float64(st.X), float64(st.Y), float64(st.Z), float64(st.Orient)}
	sh.nextAt = now.Add(time.Duration(rand.Intn(8000)) * time.Millisecond)
	if s.offline.shadows == nil {
		s.offline.shadows = map[string]*Player{}
	}
	s.offline.shadows[shadow.Name] = shadow
	s.shadowCollectWatchers(shadow)
	s.shadowBroadcastBuild(shadow) // 逐只的登场流水不打：投放器一拍汇总一行（botFarmLog）
	return shadow, nil
}

// botShadowName 不撞名的离线机器人名（哪些名不能用见 botNameTaken）：base（人物数据带的名字）
// 空着或已被占就先重摇，摇不出来再加序号。
func (s *Server) botShadowName(base string) string {
	name := strings.TrimSpace(base)
	if name == "" || s.botNameTaken(name) {
		name = botRandomName()
		for roll := 0; roll < 20 && s.botNameTaken(name); roll++ {
			name = botRandomName()
		}
	}
	for base, n := name, 2; s.botNameTaken(name); n++ {
		name = base + fmt.Sprint(n)
	}
	return name
}

// botShadowCount 在场的离线机器人总数。
func (s *Server) botShadowCount() int {
	n := 0
	for _, v := range s.botShadowLive() {
		n += v
	}
	return n
}

// botShadowLive 离线机器人在各图的在场数。
func (s *Server) botShadowLive() map[string]int {
	out := map[string]int{}
	for _, shadow := range s.offline.shadows {
		if shadow.offlineSh != nil && shadow.offlineSh.synthetic {
			out[shadow.offlineSh.home]++
		}
	}
	return out
}

// botShadowTick 离线机器人对账（botFarmTick 尾调）：不足分批补（与在线机器人共用这一拍
// 的生成额度 budget）、超出先撤。返回用剩的额度。撤员只扫一遍化身表（上限放到一万只后，
// 逐图各扫一遍就是「图数 × 化身数」）。
func (s *Server) botShadowTick(want map[string]int, budget int) int {
	live := s.botShadowLive()
	over := map[string]int{} // resource → 这张图要撤几个
	for res, n := range live {
		if extra := n - want[res]; extra > 0 {
			over[res] = extra
		}
	}
	var doomed []*Player
	for _, shadow := range s.offline.shadows {
		sh := shadow.offlineSh
		if sh == nil || !sh.synthetic || over[sh.home] <= 0 {
			continue
		}
		over[sh.home]--
		doomed = append(doomed, shadow)
	}
	for _, shadow := range doomed {
		s.offlineRetire(shadow)
		s.farm.born.goneOff++
	}
	for _, sc := range botFarmSceneList {
		for live[sc.Resource] < want[sc.Resource] && budget > 0 {
			if _, err := s.botShadowSpawn(sc); err != nil {
				if s.farm.failed == nil {
					s.farm.failed = map[string]bool{}
				}
				if !s.farm.failed[sc.Resource] {
					s.farm.failed[sc.Resource] = true
					s.trace("robot: %s 离线机器人生成失败，不再重试（gm robot start 重试）: %v", sc.Resource, err)
				}
				break
			}
			live[sc.Resource]++
			s.farm.born.offline++
			budget--
		}
	}
	return budget
}

// botShadowClear 离线机器人全部下场（关开关 / 关服）。offlineRetire 自己摘表项。
func (s *Server) botShadowClear() {
	for _, shadow := range s.shadowSnapshot() {
		if sh := shadow.offlineSh; sh != nil && sh.synthetic {
			s.offlineRetire(shadow)
			s.farm.born.goneOff++
		}
	}
}

// botAbductCapped 绑票人今天卖掉的合成化身到了上限没有；没到就记一次（成交前调）。
// shortcut: 计数在内存、world 重启清零，要跨重启就落 rolestate。
func (s *Server) botAbductCapped(pl *Player, now time.Time) bool {
	if s.farm.abduct == nil {
		s.farm.abduct = map[string]*botAbductDay{}
	}
	key := pl.Account
	if key == "" {
		key = pl.Name
	}
	day := now.Format("2006-01-02")
	if rec := s.farm.abduct[key]; rec != nil {
		if rec.day != day {
			rec.day, rec.n = day, 0
		}
		if rec.n >= botAbductDailyMax {
			return true
		}
	}
	if s.farm.abduct[key] == nil {
		s.farm.abduct[key] = &botAbductDay{day: day}
	}
	s.farm.abduct[key].n++
	return false
}
