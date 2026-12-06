package gate

import (
	"slices"
	"testing"

	"github.com/RIKIKU/RadioArchive/internal/store/db"
)

func n32(v int32) *int32 { return &v }

// R130: a fireground channel number the shown name lacks is added: "FGD
// <n>" for a name of just "Fireground", " <n>" after any other.
func TestShownName(t *testing.T) {
	for _, c := range []struct {
		id          int32
		name, label string
		fireground  *int32
		want        string
	}{
		{7001, "Made-up dispatch", "MU D", nil, "Made-up dispatch"},
		{7002, "", "MU D", nil, "MU D"},
		{7003, "", "", nil, "7003"},
		{7004, "Fireground", "CH 540", n32(540), "FGD 540"},
		{7005, "FIREGROUND", "", n32(540), "FGD 540"},
		{7006, "fireground", "", n32(7), "FGD 7"},
		{7007, " Fireground ", "", n32(540), "FGD 540"},
		{7008, "Strike Team", "", n32(540), "Strike Team 540"},
		{7009, "Fireground 540", "", n32(540), "Fireground 540"},
		{7010, "FG540 Made-up", "", n32(540), "FG540 Made-up"},
		{7011, "Fireground 5400", "", n32(540), "Fireground 5400 540"},
		{7012, "Fireground 1540", "", n32(540), "Fireground 1540 540"},
		{7013, "Fireground North", "", n32(540), "Fireground North 540"},
		{7014, "", "CH 540", n32(540), "CH 540"},
		{7015, "", "FIREGROUND", n32(540), "FGD 540"},
		{7016, "", "", n32(540), "7016 540"},
		{540, "", "", n32(540), "540"},
	} {
		if got := ShownName(c.id, c.name, c.label, c.fireground); got != c.want {
			t.Errorf("ShownName(%d, %q, %q, %v) = %q, want %q", c.id, c.name, c.label, c.fireground, got, c.want)
		}
	}
}

// R130: the catalogue, its search and its fireground lookup show the name
// listeners see, and "Fireground", the number and the shown name all find
// it.
func TestCatalogueFiregroundNames(t *testing.T) {
	row := func(id int32, name string, fireground *int32) db.GateCatalogueRow {
		return db.GateCatalogueRow{SystemID: 1, SystemLabel: "EX", TalkgroupID: id, Label: "", Name: name,
			Tag: s("made-up"), TagSortOrder: new(int32), FiregroundChannel: fireground, Groups: []byte(`[]`)}
	}
	c, err := catalogueOf(1, []db.GateCatalogueRow{
		row(7001, "Fireground", n32(540)),
		row(7002, "Strike Team", n32(541)),
		row(7003, "Fireground 77", n32(77)),
		row(7004, "Made-up dispatch", nil),
	}, "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, x := range c.Talkgroups {
		names = append(names, x.Name)
	}
	if want := []string{"FGD 540", "Strike Team 541", "Fireground 77", "Made-up dispatch"}; !slices.Equal(names, want) {
		t.Errorf("names %q, want %q", names, want)
	}
	if got, err := c.Fireground("540"); err != nil || got.Name != "FGD 540" {
		t.Errorf("fireground 540 = %+v %v", got, err)
	}
	ids := func(ts []CatalogueTalkgroup) []int32 {
		var out []int32
		for _, x := range ts {
			out = append(out, x.ID)
		}
		return out
	}
	for q, want := range map[string][]int32{
		"Fireground":     {7001, 7002, 7003},
		"fireground 540": {7001},
		"FGD 540":        {7001},
		"fgd":            {7001},
		"540":            {7001},
		"541":            {7002},
		"strike":         {7002},
		"77":             {7003},
		"dispatch":       {7004},
	} {
		if got := ids(c.Search(q)); !slices.Equal(got, want) {
			t.Errorf("search %q = %v, want %v", q, got, want)
		}
	}
	// A quiet one is kept by an exact "fireground <n>" or its shown name.
	for q, want := range map[string]bool{"fgd 540": true, "fireground 540": true, "fireground": false, "540": false} {
		if got := ExactMatch(c.Talkgroups[0], q); got != want {
			t.Errorf("ExactMatch(7001, %q) = %v, want %v", q, got, want)
		}
	}
}
