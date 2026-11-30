package matchup

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Team is one side of a battle report after normalization.
type Team struct {
	Heroes    [3]int64
	Stars     [3]int64
	TroopType string
	Skills    string
	ConfigID  string
	Starting  int64
	Loss      int64
	LevelSum  int64
	Levels    [3]int64
	Gear      string
	HeroCount int
	HasHeroes bool
	Complete  bool
}

const (
	// 兵力低于这个值视为斯巴达/拆迁队。
	minSpartanTroops int64 = 1000
	// 主力队的兵力门槛：达到这个数才算主力对战。
	minMainForceTroops int64 = 10000
	// 主力队的平均等级门槛（按参战武将数求平均）。
	minMainForceHeroLevel int64 = 35
)

// IsSpartan 斯巴达：兵力低于 1000 的拆迁/铺路队（敌我双方同一口径）。
func (t Team) IsSpartan() bool {
	return t.Starting > 0 && t.Starting < minSpartanTroops
}

// MainForce 玩家主力：参战武将数任意但必须 > 0，平均等级 ≥ 35，总兵力 ≥ 10000。
// 斯巴达（<1000 兵）自然也被排除在外。
func (t Team) MainForce() bool {
	if t.HeroCount == 0 || t.Starting < minMainForceTroops {
		return false
	}
	return t.LevelSum >= minMainForceHeroLevel*int64(t.HeroCount)
}

// ParseTeam normalizes one side. heroIDs/stars come from the dedicated report
// columns (大营/中军/前锋), skillInfo is the raw all_skill_info string and
// heroInfo the raw all_hero_info string carrying troops. gearInfo 是
// attacker_gear_info / defender_gear_info（宝物：id,等级,词条）。
func ParseTeam(heroIDs [3]int64, stars [3]int64, troopType string, skillInfo string, heroInfo string, gearInfo string, defend bool) Team {
	t := Team{Heroes: heroIDs, Stars: stars, TroopType: normalizeTroop(troopType, defend)}
	starting, loss, levelSum, levels, heroCount, ok := parseTroops(heroInfo)
	t.Starting, t.Loss = starting, loss
	t.LevelSum, t.Levels, t.HeroCount = levelSum, levels, heroCount
	t.Skills = normalizeSkills(skillInfo)
	t.Gear = normalizeGear(gearInfo, defend)
	t.HasHeroes = ok && (heroIDs[0] > 0 || heroIDs[1] > 0 || heroIDs[2] > 0)
	t.Complete = ok && heroIDs[0] > 0 && heroIDs[1] > 0 && heroIDs[2] > 0
	t.ConfigID = configID(t.Heroes, t.Stars, t.TroopType, t.Skills)
	return t
}

// normalizeGear 把战报里的 4 个宝物槽位映射成「大营/中军/前锋」三个。
//
// 实测（1300+ 条战报统计）：
//   - 攻方：槽位固定是 [空, 大营, 中军, 前锋]（第 1 槽永远为空）
//   - 守方：槽位固定是 [前锋, 中军, 大营, 空]（最后 1 槽永远为空）
//
// 所以攻方丢第一个槽、守方取前三个再反转，第 i 段才真正对应第 i 个武将。
func normalizeGear(raw string, defend bool) string {
	slots := make([]string, 0, 4)
	for _, entry := range strings.Split(raw, ";") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		parts := strings.Split(entry, ",")
		for len(parts) < 3 {
			parts = append(parts, "0")
		}
		slots = append(slots, strings.Join(parts[:3], ","))
		if len(slots) == 4 {
			break
		}
	}
	for len(slots) < 4 {
		slots = append(slots, "0,0,0")
	}
	picked := []string{slots[1], slots[2], slots[3]}
	if defend {
		picked = []string{slots[2], slots[1], slots[0]}
	}
	return strings.Join(picked, ";")
}

// normalizeTroop 把战报的兵种码规整成「按武将顺序(大营/中军/前锋)」的 3 段串，
// 位置和 Config.Heroes 对齐。
//
// 战报兵种码固定 4 槽，和宝物槽位同一规律（实测 131 条战报：攻方第 1 槽永远是
// 占位 0，守方最后 1 槽永远是占位 0）：
//   - 攻方：[占位, 大营, 中军, 前锋]
//   - 守方：[前锋, 中军, 大营, 占位]
//
// 所以攻方丢第 1 槽、守方取前 3 槽再反转，第 i 段才真正对应第 i 个武将。守方若不
// 反转（旧实现只是把 0 过滤后原样拼接），大营武将会错拿到前锋的兵种码——例如甘宁
// (大营/步兵) 被标成前锋孙权的弓兵。
func normalizeTroop(raw string, defend bool) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ';' || r == '|' })
	slots := make([]string, 0, 4)
	for _, p := range parts {
		slots = append(slots, strings.TrimSpace(p))
		if len(slots) == 4 {
			break
		}
	}
	for len(slots) < 4 {
		slots = append(slots, "0")
	}
	picked := []string{slots[1], slots[2], slots[3]}
	if defend {
		picked = []string{slots[2], slots[1], slots[0]}
	}
	out := make([]string, len(picked))
	for i, p := range picked {
		if p == "0" {
			p = ""
		}
		out[i] = p
	}
	// 去掉尾部空槽，保持和旧实现一致（两武将队不会在中间留空）。
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, ",")
}

// troopName 把战报里的兵种编码转成「骑/弓/步」。
//
// 战报的 attack_hero_type / defend_hero_type 是数字编码，个位数是兵种大类：
// 1=弓、2=步、3=骑（实测 22/32/12 都是步，11/21/31 是弓，23/13/53 是骑）。
// 十位及以上的部分表示兵种等级/转换档位，所以只看个位数。
// 也兼容上游已经转成中文的 "骑/弓/步"。
func troopName(code string) string {
	code = strings.TrimSpace(code)
	switch code {
	case "骑", "弓", "步":
		return code
	case "":
		return ""
	}
	n, err := strconv.Atoi(code)
	if err != nil || n <= 0 {
		return ""
	}
	switch n % 10 {
	case 1:
		return "弓"
	case 2:
		return "步"
	case 3:
		return "骑"
	}
	return ""
}

// troopNames 按 Config.TroopType 的顺序转成兵种名，位置和 Config.Heroes 对齐。
func troopNames(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = troopName(p)
	}
	return out
}

// sideSkills 把 all_skill_info 拆成单边并重新编号为 1~3。
//
// 组号和武将顺序的关系（实测）：
//   - 攻方：1/2/3 组 = 大营/中军/前锋，正序；
//   - 守方：4/5/6 组 = 前锋/中军/大营，**倒序**（和宝物槽位一个规律）。
//
// 所以守方要 reverse，否则战法会整体错位到别的武将头上。
func sideSkills(raw string, from, to int, reverse bool) string {
	type section struct {
		index int
		body  string
	}
	items := make([]section, 0, to-from+1)
	for _, group := range strings.Split(raw, ";") {
		group = strings.TrimSpace(group)
		if group == "" {
			continue
		}
		parts := strings.Split(group, ",")
		if len(parts) < 2 {
			continue
		}
		index, err := strconv.Atoi(strings.TrimSpace(parts[0]))
		if err != nil || index < from || index > to {
			continue
		}
		items = append(items, section{index: index, body: strings.Join(parts[1:], ",")})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].index < items[j].index })
	if reverse {
		for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
			items[i], items[j] = items[j], items[i]
		}
	}
	sections := make([]string, 0, len(items))
	for i, item := range items {
		sections = append(sections, strconv.Itoa(i+1)+","+item.body)
	}
	return strings.Join(sections, ";")
}

// normalizeSkills keeps hero groups 1..3 in order and writes them as
// "skill:level,skill:level|..." so two builds with the same skills but a
// different assignment stay distinguishable.
func normalizeSkills(raw string) string {
	groups := map[int][]string{}
	for _, group := range strings.Split(raw, ";") {
		group = strings.TrimSpace(group)
		if group == "" {
			continue
		}
		parts := strings.Split(group, ",")
		if len(parts) < 2 {
			continue
		}
		index, err := strconv.Atoi(strings.TrimSpace(parts[0]))
		if err != nil || index < 1 || index > 3 {
			continue
		}
		items := make([]string, 0, 3)
		for i := 1; i < len(parts); i += 2 {
			skill := strings.TrimSpace(parts[i])
			if skill == "" || skill == "0" {
				continue
			}
			level := "0"
			if i+1 < len(parts) {
				level = strings.TrimSpace(parts[i+1])
			}
			items = append(items, skill+":"+level)
		}
		groups[index] = items
	}
	if len(groups) == 0 {
		return ""
	}
	keys := make([]int, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, strings.Join(groups[k], ","))
	}
	return strings.Join(parts, "|")
}

// parseTroops parses the per-hero battle record:
// heroID,level,starting,remaining,wounded;...
// 返回总兵力、永久损失（阵亡，伤兵不计）、等级合计、三将等级、参战武将数。
func parseTroops(raw string) (starting int64, loss int64, levelSum int64, levels [3]int64, heroCount int, ok bool) {
	entries := 0
	var remaining, wounded int64
	for _, entry := range strings.Split(raw, ";") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		entries++
		parts := strings.Split(entry, ",")
		if len(parts) < 5 {
			return 0, 0, 0, [3]int64{}, 0, false
		}
		nums := make([]int64, 4)
		for i := 0; i < 4; i++ {
			v, err := strconv.ParseInt(strings.TrimSpace(parts[i+1]), 10, 64)
			if err != nil || v < 0 {
				return 0, 0, 0, [3]int64{}, 0, false
			}
			nums[i] = v
		}
		if nums[2]+nums[3] > nums[1] {
			return 0, 0, 0, [3]int64{}, 0, false
		}
		heroID, err := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
		if err != nil || heroID < 0 {
			return 0, 0, 0, [3]int64{}, 0, false
		}
		if heroID > 0 && nums[1] > 0 {
			if heroCount < 3 {
				levels[heroCount] = nums[0]
			}
			heroCount++
			levelSum += nums[0]
		}
		starting += nums[1]
		remaining += nums[2]
		wounded += nums[3]
	}
	if entries == 0 {
		return 0, 0, 0, [3]int64{}, 0, false
	}
	loss = starting - remaining - wounded
	if loss < 0 {
		loss = 0
	}
	return starting, loss, levelSum, levels, heroCount, true
}

func configID(heroes [3]int64, stars [3]int64, troop string, skills string) string {
	key := fmt.Sprintf("%d.%d.%d|%d.%d.%d|%s|%s",
		heroes[0], heroes[1], heroes[2], stars[0], stars[1], stars[2], troop, skills)
	sum := sha1.Sum([]byte(key))
	return hex.EncodeToString(sum[:])[:16]
}
