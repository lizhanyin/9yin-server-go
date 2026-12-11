package taskdata

// gate_test.go 接取门槛列的解析：AcceptLimit / AcceptReputationLimit / NeedVip
// 与链式前序（行形态取自真表：「拜入师门」41 →「门派内功」1151、「驱除滋扰」
// 82050、引导链 1340 → 1347）。

import (
	"reflect"
	"testing"
)

func TestParseTextList(t *testing.T) {
	for value, want := range map[string][]string{
		"659;738;1410":   {"659", "738", "1410"},
		" 15539 ; 25665": {"15539", "25665"},
		"1,2":            {"1", "2"},
		";":              nil,
		"":               nil,
	} {
		if got := parseTextList(value); !reflect.DeepEqual(got, want) {
			t.Errorf("parseTextList(%q) = %v, want %v", value, got, want)
		}
	}
}

func TestParseReputeLimits(t *testing.T) {
	got := parseReputeLimits("repute_jianghu|60418383; repute_x|0 ;bad|abc;noname;7")
	want := []ReputeLimit{{Name: "repute_jianghu", Count: 60418383}, {Name: "repute_x", Count: 0}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseReputeLimits = %+v, want %+v", got, want)
	}
	if got := parseReputeLimits(""); got != nil {
		t.Fatalf("空列 = %+v, want nil", got)
	}
}

func TestBuildCatalogGateColumns(t *testing.T) {
	catalog, err := buildCatalog("", []map[string]string{
		{"ID": "41", "TitleId": "title_41", "Title": "拜入师门", "PreTaskLimit": "51", "AutoAcceptID": "1151",
			"AcceptLimit": "659;738;1410;20033", "AcceptReputationLimit": "repute_jianghu|383;repute_x|0"},
		{"ID": "1151", "TitleId": "title_1151", "Title": "门派内功"},
		{"ID": "45538", "TitleId": "title_45538", "Title": "拜入师门", "AutoAcceptID": "1151"},
		{"ID": "82050", "TitleId": "title_82050", "Title": "驱除滋扰", "AcceptLimit": "15539;25665", "NeedVip": "1"},
		{"ID": "1340", "TitleId": "title_1340", "Title": "武林高手", "AutoAcceptID": "1347"},
		{"ID": "1347", "TitleId": "title_1347", "Title": "武学之道", "PreTaskLimit": "1340"},
	}, nil, nil, stepTables{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id      int
		pre     []int
		accept  []string
		reputes []ReputeLimit
		from    []int
		vip     bool
		root    bool
		driven  bool
		gated   bool
	}{
		{id: 41, pre: []int{51}, accept: []string{"659", "738", "1410", "20033"},
			reputes: []ReputeLimit{{Name: "repute_jianghu", Count: 383}, {Name: "repute_x", Count: 0}}, gated: true},
		{id: 1151, driven: true, from: []int{41, 45538}, gated: true},
		{id: 82050, accept: []string{"15539", "25665"}, vip: true, root: true, gated: true},
		{id: 1340, root: true},
		{id: 1347, pre: []int{1340}, driven: true, from: []int{1340}, gated: true},
	} {
		got, ok := catalog.TaskByID(tc.id)
		if !ok || !reflect.DeepEqual(got.PreTasks, tc.pre) || !reflect.DeepEqual(got.AcceptLimits, tc.accept) ||
			!reflect.DeepEqual(got.ReputeLimits, tc.reputes) || !reflect.DeepEqual(got.ChainFrom, tc.from) ||
			got.NeedVip != tc.vip || got.ChainRoot != tc.root || got.ChainDriven != tc.driven || got.Gated() != tc.gated {
			t.Fatalf("task %d = pre %v accept %v repute %+v chainFrom %v vip %v root %v driven %v gated %v, want pre %v accept %v repute %+v from %v vip %v root %v driven %v gated %v",
				tc.id, got.PreTasks, got.AcceptLimits, got.ReputeLimits, got.ChainFrom, got.NeedVip, got.ChainRoot, got.ChainDriven, got.Gated(),
				tc.pre, tc.accept, tc.reputes, tc.from, tc.vip, tc.root, tc.driven, tc.gated)
		}
	}
	// 1151 是 41 / 45538 两条路线的共同链式目标；41 自己写前置 51——两者都不算
	// 链根。没写前置也不是链式目标的 1340、45538、82050 是链根。
	if roots := catalog.ChainRootsFor(false); len(roots) != 3 || roots[0].ID != 1340 || roots[1].ID != 45538 || roots[2].ID != 82050 {
		t.Fatalf("链根 = %+v, want [1340 45538 82050]", roots)
	}
	if ids := catalog.AcceptLimitIDs(); !reflect.DeepEqual(ids, []string{"1410", "15539", "20033", "25665", "659", "738"}) {
		t.Fatalf("AcceptLimitIDs = %v", ids)
	}
	var none *Catalog
	if ids := none.AcceptLimitIDs(); ids != nil {
		t.Fatalf("nil 目录的 AcceptLimitIDs = %v, want nil", ids)
	}
}
