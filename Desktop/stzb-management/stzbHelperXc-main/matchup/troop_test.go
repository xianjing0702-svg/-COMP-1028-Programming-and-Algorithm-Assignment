package matchup

import "testing"

func TestTroopName(t *testing.T) {
	cases := map[string]string{
		"":    "",
		"0":   "",
		"骑":   "骑",
		"弓":   "弓",
		"步":   "步",
		"11":  "弓",
		"21":  "弓",
		"31":  "弓",
		"12":  "步",
		"22":  "步",
		"32":  "步",
		"172": "步",
		"13":  "骑",
		"23":  "骑",
		"53":  "骑",
		"x":   "",
	}
	for code, want := range cases {
		if got := troopName(code); got != want {
			t.Errorf("troopName(%q) = %q, want %q", code, got, want)
		}
	}
}

func TestParseTeamTroopAlignment(t *testing.T) {
	heroes := [3]int64{100034, 100703, 100030} // 大营甘宁(步) / 中军司马炎(步) / 前锋孙权(弓)
	stars := [3]int64{5, 0, 0}
	// 攻方兵种码 [占位, 大营, 中军, 前锋] = 0,22,32,31
	atk := ParseTeam(heroes, stars, "0,22,32,31,", "", "", "", false)
	if atk.TroopType != "22,32,31" {
		t.Fatalf("attack troop = %q, want 22,32,31", atk.TroopType)
	}
	// 守方兵种码 [前锋, 中军, 大营, 占位] = 31,32,22,0，反转后应与武将顺序对齐
	def := ParseTeam(heroes, stars, "31,32,22,0,", "", "", "", true)
	if def.TroopType != "22,32,31" {
		t.Fatalf("defend troop = %q, want 22,32,31 (甘宁=22 步, 不是前锋的 31 弓)", def.TroopType)
	}
	// 攻守同一支队伍应规整成同一个 ConfigID，便于合并统计。
	if atk.ConfigID != def.ConfigID {
		t.Fatalf("attack/defend ConfigID mismatch: %q vs %q", atk.ConfigID, def.ConfigID)
	}
}

func testTroopServer() *Server {
	return &Server{
		HeroNames: map[int64]string{
			100034: "甘宁",
			100037: "何太后",
			100703: "司马炎",
			130476: "测试将",
		},
		HeroMeta: map[int64]HeroMeta{
			100034: {Country: "吴", Type: "步"},
			100037: {Country: "汉", Type: "弓"}, // 静态初始弓兵，实战已转步兵
			100703: {Country: "晋", Type: "步"},
		},
	}
}

func TestConfigHasTroopUsesBattleTroop(t *testing.T) {
	s := testTroopServer()
	cfg := Config{Heroes: "100034,100037,100703", TroopType: "22,32,12"}
	if !s.configHasTroop(cfg, "步") {
		t.Fatal("expected 步 to match battle troop type 22,32,12")
	}
	if s.configHasTroop(cfg, "弓") {
		t.Fatal("何太后 static type is 弓 but battle troop is 步; 弓 must not match")
	}
	if s.configHasTroop(cfg, "骑") {
		t.Fatal("expected no 骑 in this team")
	}
}

func TestConfigHasTroopFallsBackToMeta(t *testing.T) {
	s := testTroopServer()
	// 老战报可能没有兵种字段，此时才回退静态表。
	cfg := Config{Heroes: "100037", TroopType: ""}
	if !s.configHasTroop(cfg, "弓") {
		t.Fatal("expected fallback to static type when battle troop is missing")
	}
	if s.configHasTroop(cfg, "步") {
		t.Fatal("must not match 步 without battle troop data")
	}
}

func TestHeroDetailsPrefersBattleTroop(t *testing.T) {
	s := testTroopServer()
	cfg := Config{
		Heroes:     "100034,100037,100703",
		HeroStars:  "5,5,5",
		HeroLevels: "42,42,42",
		TroopType:  "22,32,12",
	}
	details := s.heroDetails(cfg)
	if len(details) != 3 {
		t.Fatalf("expected 3 heroes, got %d", len(details))
	}
	if details[1].Type != "步" || details[1].BaseType != "弓" || details[1].Troop != "步" {
		t.Fatalf("何太后 should be 弓→步, got type=%q base=%q troop=%q",
			details[1].Type, details[1].BaseType, details[1].Troop)
	}
	for _, d := range details {
		if d.Type != "步" {
			t.Fatalf("hero %d: battle troop should win, got %q", d.ID, d.Type)
		}
	}
}

func TestHeroDetailsFallsBackWhenBattleTroopMissing(t *testing.T) {
	s := testTroopServer()
	details := s.heroDetails(Config{Heroes: "100037", TroopType: ""})
	if len(details) != 1 {
		t.Fatalf("expected 1 hero, got %d", len(details))
	}
	if details[0].Type != "弓" || details[0].BaseType != "弓" || details[0].Troop != "" {
		t.Fatalf("unexpected fallback: %+v", details[0])
	}
}

func TestHeroDetailsUnknownMetaUsesBattleTroop(t *testing.T) {
	s := testTroopServer()
	details := s.heroDetails(Config{Heroes: "130476", TroopType: "23"})
	if len(details) != 1 {
		t.Fatalf("expected 1 hero, got %d", len(details))
	}
	if details[0].Type != "骑" || details[0].BaseType != "" {
		t.Fatalf("unknown meta should still show battle troop, got %+v", details[0])
	}
}
